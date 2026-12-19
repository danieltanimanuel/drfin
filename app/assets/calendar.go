package assets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/calendar/v3"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"
)

// Bond reminders are written to one shared Google calendar. This token can edit events; the
// schedule import keeps its own read-only tokens.
const (
	clientSecretFile   = "resources/drfin-secret.json"
	bondCalendarFile   = "resources/bond-calendar-id.txt"
	bondCalendarToken  = "tokens/bond-calendar.json"
	bondEventKey       = "drfin"
	bondEventValue     = "bond"
	authorizeBondUsage = "go run . -authorize-bond-calendar"
)

// ErrCalendar messages are safe to show to the user.
var ErrCalendar = errors.New("calendar not synced")

type CalendarSyncResult struct {
	Created int `json:"created"`
	Updated int `json:"updated"`
	Removed int `json:"removed"`
}

func bondOAuthConfig() (*oauth2.Config, error) {
	b, err := os.ReadFile(clientSecretFile)
	if err != nil {
		return nil, fmt.Errorf("read client secret: %w", err)
	}
	return google.ConfigFromJSON(b, calendar.CalendarEventsScope)
}

// AuthorizeBondCalendar runs the interactive OAuth flow and stores the token. CLI only (see main.go).
func AuthorizeBondCalendar() error {
	config, err := bondOAuthConfig()
	if err != nil {
		return err
	}
	authURL := config.AuthCodeURL("", oauth2.AccessTypeOffline, oauth2.ApprovalForce)
	fmt.Printf("Sign in with a Google account that can edit the shared calendar and open:\n%v\n", authURL)
	var code string
	fmt.Print("Enter the authorization code: ")
	if _, err := fmt.Scan(&code); err != nil {
		return err
	}
	tok, err := config.Exchange(context.Background(), code)
	if err != nil {
		return fmt.Errorf("unable to retrieve token: %w", err)
	}
	b, err := json.Marshal(tok)
	if err != nil {
		return err
	}
	if err := os.MkdirAll("tokens", 0700); err != nil {
		return err
	}
	if err := os.WriteFile(bondCalendarToken, b, 0600); err != nil {
		return err
	}
	fmt.Printf("Saved token to %s\n", bondCalendarToken)
	return nil
}

// bondCalendar returns a client and the id of the shared calendar. It never prompts.
func bondCalendar(ctx context.Context) (*calendar.Service, string, error) {
	raw, err := os.ReadFile(bondCalendarFile)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, "", err
	}
	id := strings.TrimSpace(strings.TrimPrefix(string(raw), "\xef\xbb\xbf")) // Notepad may add a BOM
	if id == "" {
		return nil, "", fmt.Errorf("%w: save the calendar id in %s", ErrCalendar, bondCalendarFile)
	}
	b, err := os.ReadFile(bondCalendarToken)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, "", fmt.Errorf("%w: not authorized yet, run: %s", ErrCalendar, authorizeBondUsage)
	}
	if err != nil {
		return nil, "", err
	}
	tok := &oauth2.Token{}
	if err := json.Unmarshal(b, tok); err != nil {
		return nil, "", fmt.Errorf("could not parse %s: %w", bondCalendarToken, err)
	}
	config, err := bondOAuthConfig()
	if err != nil {
		return nil, "", err
	}
	srv, err := calendar.NewService(ctx, option.WithHTTPClient(config.Client(ctx, tok)))
	return srv, id, err
}

// calendarError logs a Google failure and returns a message for the user.
func calendarError(err error) error {
	log.Printf("Bond calendar: %v", err)
	var tokenErr *oauth2.RetrieveError
	if errors.As(err, &tokenErr) {
		return fmt.Errorf("%w: Google access expired, run: %s", ErrCalendar, authorizeBondUsage)
	}
	var apiErr *googleapi.Error
	if errors.As(err, &apiErr) && (apiErr.Code == http.StatusForbidden || apiErr.Code == http.StatusNotFound) {
		return fmt.Errorf("%w: Google refused access; check that the authorized account can edit the calendar", ErrCalendar)
	}
	return fmt.Errorf("%w: Google Calendar could not be updated; see app.log", ErrCalendar)
}

func bondEvent(id string, day time.Time, summary, description string) *calendar.Event {
	return &calendar.Event{
		Id:           id,
		Summary:      summary,
		Description:  description,
		Start:        &calendar.EventDateTime{Date: day.Format(dateLayout)},
		End:          &calendar.EventDateTime{Date: day.AddDate(0, 0, 1).Format(dateLayout)},
		Status:       "confirmed",
		Transparency: "transparent", // "free": never blocks time
		// No notification: not the calendar's default one either.
		Reminders:          &calendar.EventReminders{ForceSendFields: []string{"UseDefault"}},
		ExtendedProperties: &calendar.EventExtendedProperties{Private: map[string]string{bondEventKey: bondEventValue}},
	}
}

// bondEvents builds the wanted events. An id is fixed per bond and date, so a new sync finds the
// same event again. Event ids allow only 0-9 and a-v. Amounts are left out: the calendar is shared.
func bondEvents(schedule BondSchedule) ([]*calendar.Event, error) {
	var events []*calendar.Event
	for _, c := range schedule.Coupons {
		pay, err := time.Parse(dateLayout, c.PayDate)
		if err != nil {
			return nil, err
		}
		summary := "Check coupon: " + c.Name
		if c.Status == CouponReceived {
			summary = "✓ Coupon received: " + c.Name
		}
		events = append(events, bondEvent(
			fmt.Sprintf("drfinc%dd%s", c.AssetID, strings.ReplaceAll(c.Date, "-", "")), pay, summary,
			"Coupon date "+c.Date+". The bank can pay a few working days later around holidays. Check it in drfin, Assets page."))
	}
	for _, m := range schedule.Maturities {
		date, err := time.Parse(dateLayout, m.Date)
		if err != nil {
			return nil, err
		}
		for _, r := range []struct {
			days    int
			summary string
			text    string
		}{
			{90, m.Name + " matures in 90 days", "Decide what to do with the money: reinvest, spend, or put it toward a goal."},
			{30, m.Name + " matures in 30 days", "Confirm the account that receives the principal and the last coupon."},
			{0, m.Name + " matures", "Check that the principal and the last coupon arrived, then record the sale in drfin."},
		} {
			day := date.AddDate(0, 0, -r.days)
			if r.days == 0 {
				day = workingDay(day)
			}
			events = append(events, bondEvent(
				fmt.Sprintf("drfinm%dd%sd%d", m.AssetID, strings.ReplaceAll(m.Date, "-", ""), r.days),
				day, r.summary, "Maturity date "+m.Date+". "+r.text))
		}
	}
	return events, nil
}

// SyncBondCalendar makes the bond events of all owners in the shared calendar match the schedule.
// It only touches events drfin created, and never removes one that is in the past.
func (s *Service) SyncBondCalendar(ctx context.Context) (CalendarSyncResult, error) {
	var res CalendarSyncResult
	s.calendarMu.Lock() // the button and the daily task must not overlap
	defer s.calendarMu.Unlock()

	srv, calendarID, err := bondCalendar(ctx)
	if err != nil {
		return res, err
	}
	schedule, err := s.BondSchedule(ctx, nil)
	if err != nil {
		return res, err
	}
	events, err := bondEvents(schedule)
	if err != nil {
		return res, err
	}

	existing := map[string]*calendar.Event{}
	err = srv.Events.List(calendarID).PrivateExtendedProperty(bondEventKey+"="+bondEventValue).MaxResults(2500).
		Pages(ctx, func(page *calendar.Events) error {
			for _, e := range page.Items {
				existing[e.Id] = e
			}
			return nil
		})
	if err != nil {
		return res, calendarError(err)
	}

	now := today().Format(dateLayout)
	for _, e := range events {
		old := existing[e.Id]
		delete(existing, e.Id)
		if old == nil {
			if e.Start.Date < now {
				continue // no reminder for a day that has passed
			}
			_, err := srv.Events.Insert(calendarID, e).Context(ctx).Do()
			var apiErr *googleapi.Error
			if errors.As(err, &apiErr) && apiErr.Code == http.StatusConflict {
				_, err = srv.Events.Update(calendarID, e.Id, e).Context(ctx).Do() // deleted before: restore it
			}
			if err != nil {
				return res, calendarError(err)
			}
			res.Created++
			continue
		}
		if old.Summary == e.Summary && old.Description == e.Description && old.Start != nil && old.Start.Date == e.Start.Date {
			continue
		}
		if _, err := srv.Events.Update(calendarID, e.Id, e).Context(ctx).Do(); err != nil {
			return res, calendarError(err)
		}
		res.Updated++
	}

	// What is left no longer matches a bond: sold, or its terms were changed.
	for id, e := range existing {
		if e.Start == nil || e.Start.Date < now {
			continue
		}
		if err := srv.Events.Delete(calendarID, id).Context(ctx).Do(); err != nil {
			return res, calendarError(err)
		}
		res.Removed++
	}
	return res, nil
}

func (h *Handler) SyncBondCalendar(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()

	res, err := h.service.SyncBondCalendar(ctx)
	if errors.Is(err, ErrCalendar) {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, res)
}
