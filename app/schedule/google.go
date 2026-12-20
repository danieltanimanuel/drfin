package schedule

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/calendar/v3"
	"google.golang.org/api/option"
)

const (
	tokenDir         = "tokens"
	clientSecretFile = "resources/drfin-secret.json"
)

// tokenFile is separate from the Gmail token (tokens/<id>.json), so calendar
// access can be granted or revoked without touching Gmail sync.
func tokenFile(ownerID int) string {
	return filepath.Join(tokenDir, fmt.Sprintf("%d-calendar.json", ownerID))
}

func loadOAuthConfig() (*oauth2.Config, error) {
	b, err := os.ReadFile(clientSecretFile)
	if err != nil {
		return nil, fmt.Errorf("read client secret: %w", err)
	}
	return google.ConfigFromJSON(b, calendar.CalendarReadonlyScope)
}

// AuthorizeOwner runs the interactive OAuth flow for one owner's calendar and
// stores the token. CLI only (see main.go).
func AuthorizeOwner(ownerID int) error {
	config, err := loadOAuthConfig()
	if err != nil {
		return err
	}
	authURL := config.AuthCodeURL("", oauth2.AccessTypeOffline, oauth2.ApprovalForce)
	fmt.Printf("Sign in with the Google account of owner %d (calendar, read-only) and open:\n%v\n", ownerID, authURL)
	var code string
	fmt.Print("Enter the authorization code: ")
	if _, err := fmt.Scan(&code); err != nil {
		return err
	}
	tok, err := config.Exchange(context.Background(), code)
	if err != nil {
		return fmt.Errorf("unable to retrieve token: %w", err)
	}
	if err := os.MkdirAll(tokenDir, 0700); err != nil {
		return err
	}
	b, err := json.Marshal(tok)
	if err != nil {
		return err
	}
	if err := os.WriteFile(tokenFile(ownerID), b, 0600); err != nil {
		return err
	}
	fmt.Printf("Saved token to %s\n", tokenFile(ownerID))
	return nil
}

// calendarService builds a client from the owner's stored token. It never prompts.
func calendarService(ctx context.Context, ownerID int) (*calendar.Service, error) {
	config, err := loadOAuthConfig()
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(tokenFile(ownerID))
	if err != nil {
		return nil, fmt.Errorf("owner %d calendar is not authorized (run: go run . -authorize-calendar %d): %w", ownerID, ownerID, err)
	}
	tok := &oauth2.Token{}
	if err := json.Unmarshal(b, tok); err != nil {
		return nil, err
	}
	return calendar.NewService(ctx, option.WithHTTPClient(config.Client(ctx, tok)))
}

// GoogleCalendar is one entry of an account's calendar list.
type GoogleCalendar struct {
	ID         string // primaryID for the primary calendar
	Name       string
	Primary    bool
	AccessRole string // owner, writer, reader, freeBusyReader
}

// listCalendars returns every calendar the owner's account can see.
func listCalendars(ctx context.Context, ownerID int) ([]GoogleCalendar, error) {
	srv, err := calendarService(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	var out []GoogleCalendar
	err = srv.CalendarList.List().Pages(ctx, func(page *calendar.CalendarList) error {
		for _, c := range page.Items {
			gc := GoogleCalendar{ID: c.Id, Name: c.SummaryOverride, Primary: c.Primary, AccessRole: c.AccessRole}
			if gc.Name == "" {
				gc.Name = c.Summary
			}
			if c.Primary {
				gc.ID = primaryID
			}
			out = append(out, gc)
		}
		return nil
	})
	return out, err
}

// fetchEvents reads one calendar for [from, to), recurring events expanded.
func fetchEvents(ctx context.Context, srv *calendar.Service, ownerID int, src CalendarSource, from, to time.Time) ([]Event, error) {
	var out []Event
	call := srv.Events.List(src.CalendarID).
		SingleEvents(true).
		TimeMin(from.Format(time.RFC3339)).
		TimeMax(to.Format(time.RFC3339)).
		MaxResults(2500)
	err := call.Pages(ctx, func(page *calendar.Events) error {
		for _, it := range page.Items {
			e, ok, err := toEvent(it)
			if err != nil {
				return fmt.Errorf("event %s: %w", it.Id, err)
			}
			if ok {
				e.OwnerID = ownerID
				e.CalendarID = src.CalendarID
				e.Household = src.Role == RoleHousehold
				out = append(out, e)
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("calendar %q: %w", src.Name, err)
	}
	return out, nil
}

// toEvent converts a Google event; ok=false for events that are not activities
// (cancelled, declined, working-location markers).
func toEvent(it *calendar.Event) (Event, bool, error) {
	if it.Status == "cancelled" || it.Start == nil || it.End == nil || it.EventType == "workingLocation" {
		return Event{}, false, nil
	}
	for _, a := range it.Attendees {
		if a.Self && a.ResponseStatus == "declined" {
			return Event{}, false, nil
		}
	}
	e := Event{
		GoogleEventID: it.Id,
		ICalUID:       it.ICalUID,
		Summary:       it.Summary,
		Location:      it.Location,
		Busy:          it.Transparency != "transparent",
	}
	var err error
	if it.Start.DateTime != "" {
		if e.Start, err = time.Parse(time.RFC3339, it.Start.DateTime); err != nil {
			return Event{}, false, err
		}
		if e.End, err = time.Parse(time.RFC3339, it.End.DateTime); err != nil {
			return Event{}, false, err
		}
	} else {
		e.AllDay = true
		if e.Start, err = time.ParseInLocation("2006-01-02", it.Start.Date, loc); err != nil {
			return Event{}, false, err
		}
		if e.End, err = time.ParseInLocation("2006-01-02", it.End.Date, loc); err != nil {
			return Event{}, false, err
		}
	}
	seen := map[string]bool{}
	add := func(email string) {
		email = strings.ToLower(strings.TrimSpace(email))
		if email != "" && !seen[email] {
			seen[email] = true
			e.Attendees = append(e.Attendees, email)
		}
	}
	if it.Organizer != nil {
		add(it.Organizer.Email)
	}
	for _, a := range it.Attendees {
		if a.ResponseStatus != "declined" {
			add(a.Email)
		}
	}
	return e, true, nil
}
