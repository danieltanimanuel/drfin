package schedule

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"drfin/app/categoryrules"
	"drfin/app/owners"
)

type Service struct {
	repo   *Repository
	owners *owners.Repository
}

func NewService(repo *Repository, ownerRepo *owners.Repository) *Service {
	return &Service{repo: repo, owners: ownerRepo}
}

// syncWindow is the period re-read from Google on every sync.
func syncWindow(now time.Time) (time.Time, time.Time) {
	return now.AddDate(0, -13, 0), now.AddDate(0, 3, 0)
}

// Sync imports the given owners' calendars, or every owner when ownerIDs is
// empty. Owners are independent: one failure does not stop the rest.
func (s *Service) Sync(ctx context.Context, ownerIDs []int) ([]OwnerSyncResult, error) {
	list, err := s.owners.List()
	if err != nil {
		return nil, err
	}
	if len(ownerIDs) > 0 {
		want := map[int]bool{}
		for _, id := range ownerIDs {
			want[id] = true
		}
		var picked []owners.Owner
		for _, o := range list {
			if want[o.ID] {
				picked = append(picked, o)
				delete(want, o.ID)
			}
		}
		if len(want) > 0 {
			return nil, fmt.Errorf("unknown owner id")
		}
		list = picked
	}

	all, err := s.repo.Sources(ctx)
	if err != nil {
		return nil, err
	}
	byOwner := map[int][]CalendarSource{}
	fetcher := map[string]int{} // household calendar -> lowest owner id that chose it
	for _, src := range all {
		byOwner[src.OwnerID] = append(byOwner[src.OwnerID], src)
		if src.Role == RoleHousehold {
			if id, ok := fetcher[src.CalendarID]; !ok || src.OwnerID < id {
				fetcher[src.CalendarID] = src.OwnerID
			}
		}
	}

	from, to := syncWindow(time.Now())
	var results []OwnerSyncResult
	for _, o := range list {
		res := OwnerSyncResult{OwnerID: o.ID, Name: o.DisplayName(), OK: true}
		sources := byOwner[o.ID]
		if len(sources) == 0 {
			sources = []CalendarSource{{OwnerID: o.ID, CalendarID: primaryID, Name: "Primary", Role: RolePersonal}}
		}
		var events []Event
		calendarIDs := []string{}
		srv, err := calendarService(ctx, o.ID)
		for _, src := range sources {
			if err != nil {
				break
			}
			// A household calendar both owners chose is stored once.
			if src.Role == RoleHousehold && fetcher[src.CalendarID] != o.ID {
				continue
			}
			var evs []Event
			evs, err = fetchEvents(ctx, srv, o.ID, src, from, to)
			events = append(events, evs...)
			calendarIDs = append(calendarIDs, src.CalendarID)
		}
		if err == nil {
			err = s.repo.ReplaceWindow(ctx, o.ID, from, to, calendarIDs, events)
		}
		if serr := s.repo.SetSyncState(ctx, o.ID, err); serr != nil && err == nil {
			err = serr
		}
		if err != nil {
			res.OK, res.Error = false, err.Error()
		} else {
			res.Imported = len(events)
		}
		results = append(results, res)
	}
	if err := s.ApplyRules(ctx); err != nil {
		return results, fmt.Errorf("events imported, but applying activity rules failed: %w", err)
	}
	return results, nil
}

// ApplyRules recomputes every event's activity category from the rules.
// Categories are only ever set by rules, so this is safe to run any time.
func (s *Service) ApplyRules(ctx context.Context) error {
	rules, err := s.repo.Rules(ctx)
	if err != nil {
		return err
	}
	texts, err := s.repo.eventTexts(ctx)
	if err != nil {
		return err
	}
	changes := map[int64]int{}
	for _, t := range texts {
		cat := matchRule(rules, t.Summary+" "+t.Location)
		cur := 0
		if t.CategoryID.Valid {
			cur = int(t.CategoryID.Int64)
		}
		if cat != cur {
			changes[t.ID] = cat
		}
	}
	return s.repo.setCategories(ctx, changes)
}

// matchRule returns the category id of the best keyword rule (higher priority,
// then longer keyword), or 0.
func matchRule(rules []Rule, text string) int {
	value := " " + categoryrules.Normalize(text) + " "
	best := -1
	for i, r := range rules {
		kw := categoryrules.Normalize(r.Keyword)
		if kw == "" || !strings.Contains(value, kw) {
			continue
		}
		if best < 0 || r.Priority > rules[best].Priority ||
			(r.Priority == rules[best].Priority && len(kw) > len(categoryrules.Normalize(rules[best].Keyword))) {
			best = i
		}
	}
	if best < 0 {
		return 0
	}
	return rules[best].CategoryID
}

func (s *Service) Categories(ctx context.Context) ([]Category, error) { return s.repo.Categories(ctx) }
func (s *Service) Rules(ctx context.Context) ([]Rule, error)          { return s.repo.Rules(ctx) }

func (s *Service) CreateRule(ctx context.Context, keyword string, categoryID, priority int) error {
	keyword = strings.TrimSpace(keyword)
	if categoryrules.Normalize(keyword) == "" {
		return fmt.Errorf("keyword is required")
	}
	if categoryID <= 0 {
		return fmt.Errorf("category is required")
	}
	if err := s.repo.CreateRule(ctx, keyword, categoryID, priority); err != nil {
		return err
	}
	return s.ApplyRules(ctx)
}

func (s *Service) DeleteRule(ctx context.Context, id int) error {
	if err := s.repo.DeleteRule(ctx, id); err != nil {
		return err
	}
	return s.ApplyRules(ctx)
}

// ----------------------
// Calendar choice
// ----------------------

type CalendarChoice struct {
	ID         string
	Name       string
	Primary    bool
	AccessRole string
	Role       string // "" = not imported
	Missing    bool   // stored, but no longer in the account's calendar list
}

type OwnerCalendars struct {
	OwnerID   int
	Name      string
	Error     string
	Calendars []CalendarChoice
}

// CalendarChoices lists each owner's Google calendars with the stored role.
// An owner with nothing stored shows the primary calendar as personal.
func (s *Service) CalendarChoices(ctx context.Context) ([]OwnerCalendars, error) {
	list, err := s.owners.List()
	if err != nil {
		return nil, err
	}
	all, err := s.repo.Sources(ctx)
	if err != nil {
		return nil, err
	}
	var out []OwnerCalendars
	for _, o := range list {
		oc := OwnerCalendars{OwnerID: o.ID, Name: o.DisplayName()}
		stored := map[string]CalendarSource{}
		for _, src := range all {
			if src.OwnerID == o.ID {
				stored[src.CalendarID] = src
			}
		}
		cals, err := listCalendars(ctx, o.ID)
		if err != nil {
			oc.Error = err.Error()
		}
		seen := map[string]bool{}
		for _, c := range cals {
			ch := CalendarChoice{ID: c.ID, Name: c.Name, Primary: c.Primary, AccessRole: c.AccessRole}
			if src, ok := stored[c.ID]; ok {
				ch.Role = src.Role
			} else if len(stored) == 0 && c.Primary {
				ch.Role = RolePersonal
			}
			seen[c.ID] = true
			oc.Calendars = append(oc.Calendars, ch)
		}
		for _, src := range all {
			if src.OwnerID == o.ID && !seen[src.CalendarID] {
				oc.Calendars = append(oc.Calendars, CalendarChoice{ID: src.CalendarID, Name: src.Name,
					Primary: src.CalendarID == primaryID, Role: src.Role, Missing: err == nil})
			}
		}
		out = append(out, oc)
	}
	return out, nil
}

// SaveSources stores the owner's calendar choice. The next sync imports the
// chosen calendars and removes events of the others.
func (s *Service) SaveSources(ctx context.Context, ownerID int, sources []CalendarSource) error {
	if _, err := s.owners.GetByID(ownerID); err != nil {
		return fmt.Errorf("unknown owner id")
	}
	seen := map[string]bool{}
	var keep []CalendarSource
	for _, src := range sources {
		src.CalendarID = strings.TrimSpace(src.CalendarID)
		src.Name = strings.TrimSpace(src.Name)
		switch {
		case src.Role == "":
			continue
		case src.CalendarID == "":
			return fmt.Errorf("calendar id is required")
		case src.Role != RolePersonal && src.Role != RoleHousehold:
			return fmt.Errorf("invalid role %q", src.Role)
		case src.Role == RoleHousehold && src.CalendarID == primaryID:
			return fmt.Errorf("the primary calendar cannot be shared")
		case seen[src.CalendarID]:
			return fmt.Errorf("calendar %q listed twice", src.Name)
		}
		seen[src.CalendarID] = true
		keep = append(keep, src)
	}
	return s.repo.ReplaceSources(ctx, ownerID, keep)
}

// ----------------------
// Views
// ----------------------

func dayStart(t time.Time) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, loc)
}

func hm(t time.Time) string { return t.In(loc).Format("15:04") }

type ownerInfo struct {
	owner  owners.Owner
	events []Event // sorted by start
}

// loadOwners returns each owner's personal events and the household events.
// The same occurrence (iCalUID + start) in several calendars of one owner is
// kept once; a household event that is also on someone's own calendar is
// dropped from the household list.
func (s *Service) loadOwners(ctx context.Context, from, to time.Time) ([]ownerInfo, []Event, error) {
	list, err := s.owners.List()
	if err != nil {
		return nil, nil, err
	}
	events, err := s.repo.ListEvents(ctx, from, to)
	if err != nil {
		return nil, nil, err
	}
	infos := make([]ownerInfo, len(list))
	idx := map[int]int{}
	for i, o := range list {
		infos[i].owner = o
		idx[o.ID] = i
	}
	occurrence := func(e Event) string {
		if e.ICalUID == "" {
			return fmt.Sprintf("id:%d", e.ID)
		}
		return e.ICalUID + "@" + e.Start.UTC().Format(time.RFC3339)
	}
	personal := map[string]bool{}
	seen := map[string]bool{}
	for _, e := range events {
		i, ok := idx[e.OwnerID]
		if !ok || e.Household {
			continue
		}
		personal[occurrence(e)] = true
		key := fmt.Sprintf("%d:", e.OwnerID) + occurrence(e)
		if seen[key] {
			continue
		}
		seen[key] = true
		infos[i].events = append(infos[i].events, e)
	}
	var household []Event
	for _, e := range events {
		if !e.Household || personal[occurrence(e)] || seen["h:"+occurrence(e)] {
			continue
		}
		seen["h:"+occurrence(e)] = true
		household = append(household, e)
	}
	return infos, household, nil
}

// householdTogether reports whether at least two owners are invited to a
// household event.
func householdTogether(e Event, infos []ownerInfo) bool {
	n := 0
	for _, in := range infos {
		if ownerInvited(e, in.owner) {
			n++
		}
	}
	return n >= 2
}

func ownerInvited(e Event, o owners.Owner) bool {
	email := strings.ToLower(strings.TrimSpace(o.Email))
	if email == "" {
		return false
	}
	for _, a := range e.Attendees {
		if a == email {
			return true
		}
	}
	return false
}

// sharedKeys marks, per owner, the events also on another owner's calendar.
func sharedKeys(infos []ownerInfo) []map[int64]bool {
	uids := make([]map[string]bool, len(infos))
	for i, in := range infos {
		uids[i] = map[string]bool{}
		for _, e := range in.events {
			if e.ICalUID != "" {
				uids[i][e.ICalUID] = true
			}
		}
	}
	out := make([]map[int64]bool, len(infos))
	for i, in := range infos {
		out[i] = map[int64]bool{}
		for j, other := range infos {
			if i == j {
				continue
			}
			email := strings.ToLower(strings.TrimSpace(other.owner.Email))
			for _, e := range in.events {
				if sharedWith(e, email, uids[j]) {
					out[i][e.ID] = true
				}
			}
		}
	}
	return out
}

type UpcomingItem struct {
	Time     string
	Summary  string
	Category string
	AllDay   bool
	Clash    bool // double-booked with one of the same owner's events
	BothBusy bool // overlaps a different event of another owner
	Together bool
}

type UpcomingOwner struct {
	Name   string
	Shared bool // the household lane
	Items  []UpcomingItem
}

type UpcomingDay struct {
	Label  string
	Owners []UpcomingOwner
}

type SyncInfo struct {
	Name     string
	LastSync string
	Error    string
}

type UpcomingView struct {
	Days []UpcomingDay
	Sync []SyncInfo
}

// Upcoming is today and the next 6 days, every owner side by side.
func (s *Service) Upcoming(ctx context.Context, now time.Time) (UpcomingView, error) {
	from := dayStart(now)
	to := from.AddDate(0, 0, 7)
	infos, household, err := s.loadOwners(ctx, from, to)
	if err != nil {
		return UpcomingView{}, err
	}
	shared := sharedKeys(infos)

	clash := map[int64]bool{}
	bothBusy := map[int64]bool{}
	for i := range infos {
		for _, p := range ownOverlaps(infos[i].events) {
			clash[p.A.ID], clash[p.B.ID] = true, true
		}
		for j := i + 1; j < len(infos); j++ {
			for _, p := range crossOverlaps(infos[i].events, infos[j].events) {
				bothBusy[p.A.ID], bothBusy[p.B.ID] = true, true
			}
		}
	}

	var view UpcomingView
	for d := from; d.Before(to); d = d.AddDate(0, 0, 1) {
		day := UpcomingDay{Label: d.Format("Mon 2 Jan")}
		next := d.AddDate(0, 0, 1)
		items := func(evs []Event, flags func(Event, *UpcomingItem)) []UpcomingItem {
			var out []UpcomingItem
			for _, e := range evs {
				if !e.End.After(d) || !e.Start.Before(next) {
					continue
				}
				item := UpcomingItem{Summary: titleOf(e), Category: e.Category, AllDay: e.AllDay}
				if !e.AllDay {
					iv, _ := clip(e.Start, e.End, d, next)
					item.Time = hm(iv.Start) + "–" + hm(iv.End)
				}
				flags(e, &item)
				out = append(out, item)
			}
			return out
		}
		for i, in := range infos {
			day.Owners = append(day.Owners, UpcomingOwner{Name: in.owner.DisplayName(),
				Items: items(in.events, func(e Event, it *UpcomingItem) {
					it.Clash, it.BothBusy, it.Together = clash[e.ID], bothBusy[e.ID], shared[i][e.ID]
				})})
		}
		if len(household) > 0 {
			day.Owners = append(day.Owners, UpcomingOwner{Name: "Shared", Shared: true,
				Items: items(household, func(e Event, it *UpcomingItem) { it.Together = householdTogether(e, infos) })})
		}
		view.Days = append(view.Days, day)
	}

	states, err := s.repo.SyncStates(ctx)
	if err != nil {
		return UpcomingView{}, err
	}
	byOwner := map[int]SyncState{}
	for _, st := range states {
		byOwner[st.OwnerID] = st
	}
	for _, in := range infos {
		info := SyncInfo{Name: in.owner.DisplayName(), LastSync: "never"}
		if st, ok := byOwner[in.owner.ID]; ok {
			if st.LastSyncedAt != nil {
				info.LastSync = st.LastSyncedAt.In(loc).Format("2 Jan 15:04")
			}
			info.Error = st.LastError
		}
		view.Sync = append(view.Sync, info)
	}
	return view, nil
}

type CategoryHours struct {
	Name  string
	Hours float64
	Pct   float64 // of the owner's largest category, for the bar width
}

type OwnerSummary struct {
	Name          string
	Events        int
	AllDay        int
	BusyHours     float64
	DeltaHours    float64 // vs previous period
	TogetherHours float64
	DoubleBooked  int
	BothBusyHours float64
	BusiestDay    string
	BusiestHours  float64
	Categories    []CategoryHours
}

type PairView struct {
	Day     string
	Time    string
	Minutes int
	AOwner  string
	A       string
	BOwner  string
	B       string
}

type TogetherView struct {
	Day     string
	Time    string
	Summary string
	Hours   float64
	start   time.Time
}

type FreeDay struct {
	Day   string
	Slots []string
}

type PeriodView struct {
	Period      string // week | month
	Label       string
	Date        string // anchor, YYYY-MM-DD
	PrevDate    string
	NextDate    string
	IsWeek      bool
	Summaries   []OwnerSummary
	DoubleBook  []PairView
	BothBusy    []PairView
	Together    []TogetherView
	Free        []FreeDay
	OwnerScoped bool

	HasHousehold    bool // household calendars are in use in this data window
	HouseholdEvents int
	HouseholdHours  float64
	HouseholdCats   []CategoryHours
}

// periodBounds returns [from, to) for the week (Monday first) or month containing anchor.
func periodBounds(period string, anchor time.Time) (time.Time, time.Time) {
	d := dayStart(anchor)
	if period == "month" {
		from := time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, loc)
		return from, from.AddDate(0, 1, 0)
	}
	offset := (int(d.Weekday()) + 6) % 7
	from := d.AddDate(0, 0, -offset)
	return from, from.AddDate(0, 0, 7)
}

func pairView(p Pair, names map[int]string) PairView {
	return PairView{
		Day:     p.Start.In(loc).Format("Mon 2 Jan"),
		Time:    hm(p.Start) + "–" + hm(p.End),
		Minutes: int(p.End.Sub(p.Start).Minutes()),
		AOwner:  names[p.A.OwnerID], A: titleOf(p.A),
		BOwner: names[p.B.OwnerID], B: titleOf(p.B),
	}
}

// categoryHours sorts by hours and sets the bar width relative to the largest.
func categoryHours(cats map[string]float64) []CategoryHours {
	var out []CategoryHours
	var top float64
	for name, h := range cats {
		out = append(out, CategoryHours{Name: name, Hours: h})
		if h > top {
			top = h
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Hours > out[b].Hours })
	for k := range out {
		if top > 0 {
			out[k].Pct = out[k].Hours / top * 100
		}
	}
	return out
}

func titleOf(e Event) string {
	if e.Summary == "" {
		return "(no title)"
	}
	return e.Summary
}

// Period builds the week or month summary. ownerID (optional) narrows the
// per-owner summary and double bookings; both-busy, together and free time
// always use every owner.
func (s *Service) Period(ctx context.Context, period string, anchor time.Time, ownerID *int, now time.Time) (PeriodView, error) {
	if period != "month" {
		period = "week"
	}
	from, to := periodBounds(period, anchor)
	prevFrom, _ := periodBounds(period, from.AddDate(0, 0, -1))
	infos, household, err := s.loadOwners(ctx, prevFrom, to)
	if err != nil {
		return PeriodView{}, err
	}
	names := map[int]string{}
	for _, in := range infos {
		names[in.owner.ID] = in.owner.DisplayName()
	}

	view := PeriodView{Period: period, IsWeek: period == "week", Date: from.Format("2006-01-02"),
		PrevDate: prevFrom.Format("2006-01-02"), NextDate: to.Format("2006-01-02"), OwnerScoped: ownerID != nil}
	if view.IsWeek {
		view.Label = from.Format("2 Jan") + " – " + to.AddDate(0, 0, -1).Format("2 Jan 2006")
	} else {
		view.Label = from.Format("January 2006")
	}

	inPeriod := func(e Event) bool { return e.End.After(from) && e.Start.Before(to) }
	busyIn := func(evs []Event, a, b time.Time) []interval {
		var out []interval
		for _, e := range evs {
			if timedBusy(e) {
				if iv, ok := clip(e.Start, e.End, a, b); ok {
					out = append(out, iv)
				}
			}
		}
		return out
	}

	shared := sharedKeys(infos)
	var bothBusy []Pair
	for i := range infos {
		for j := i + 1; j < len(infos); j++ {
			for _, p := range crossOverlaps(infos[i].events, infos[j].events) {
				if p.End.After(from) && p.Start.Before(to) {
					bothBusy = append(bothBusy, p)
				}
			}
		}
	}

	for i, in := range infos {
		if ownerID != nil && in.owner.ID != *ownerID {
			continue
		}
		sum := OwnerSummary{Name: in.owner.DisplayName()}
		var together []interval
		cats := map[string]float64{}
		for _, e := range in.events {
			if !inPeriod(e) {
				continue
			}
			if e.AllDay {
				sum.AllDay++
				continue
			}
			sum.Events++
			if !timedBusy(e) {
				continue
			}
			iv, _ := clip(e.Start, e.End, from, to)
			name := e.Category
			if name == "" {
				name = "Uncategorized"
			}
			cats[name] += iv.End.Sub(iv.Start).Hours()
			if shared[i][e.ID] {
				together = append(together, iv)
			}
		}
		for _, e := range household {
			if !timedBusy(e) || !ownerInvited(e, in.owner) || !householdTogether(e, infos) {
				continue
			}
			if iv, ok := clip(e.Start, e.End, from, to); ok {
				together = append(together, iv)
			}
		}
		sum.BusyHours = hours(busyIn(in.events, from, to))
		sum.DeltaHours = sum.BusyHours - hours(busyIn(in.events, prevFrom, from))
		sum.TogetherHours = hours(together)
		for _, p := range ownOverlaps(in.events) {
			if p.End.After(from) && p.Start.Before(to) {
				sum.DoubleBooked++
				view.DoubleBook = append(view.DoubleBook, pairView(p, names))
			}
		}
		var both []interval
		for _, p := range bothBusy {
			if p.A.OwnerID == in.owner.ID || p.B.OwnerID == in.owner.ID {
				if iv, ok := clip(p.Start, p.End, from, to); ok {
					both = append(both, iv)
				}
			}
		}
		sum.BothBusyHours = hours(both)
		for d := from; d.Before(to); d = d.AddDate(0, 0, 1) {
			if h := hours(busyIn(in.events, d, d.AddDate(0, 0, 1))); h > sum.BusiestHours {
				sum.BusiestHours, sum.BusiestDay = h, d.Format("Mon 2 Jan")
			}
		}
		sum.Categories = categoryHours(cats)
		view.Summaries = append(view.Summaries, sum)
	}

	view.HasHousehold = len(household) > 0
	hcats := map[string]float64{}
	for _, e := range household {
		if !inPeriod(e) {
			continue
		}
		view.HouseholdEvents++
		if !timedBusy(e) {
			continue
		}
		iv, _ := clip(e.Start, e.End, from, to)
		name := e.Category
		if name == "" {
			name = "Uncategorized"
		}
		hcats[name] += iv.End.Sub(iv.Start).Hours()
	}
	view.HouseholdHours = hours(busyIn(household, from, to))
	view.HouseholdCats = categoryHours(hcats)

	for _, p := range bothBusy {
		view.BothBusy = append(view.BothBusy, pairView(p, names))
	}

	// Together: one row per shared event (deduplicated across owners by iCalUID).
	// Household events are already deduplicated against personal ones.
	seen := map[string]bool{}
	rows := make([]ownerInfo, len(infos), len(infos)+1)
	copy(rows, infos)
	rows = append(rows, ownerInfo{events: household})
	for i, in := range rows {
		for _, e := range in.events {
			isTogether := i < len(infos) && shared[i][e.ID]
			if i == len(infos) {
				isTogether = householdTogether(e, infos)
			}
			if !isTogether || !inPeriod(e) {
				continue
			}
			key := e.ICalUID
			if key == "" {
				key = fmt.Sprintf("id:%d", e.ID)
			}
			key += e.Start.String()
			if seen[key] {
				continue
			}
			seen[key] = true
			tv := TogetherView{Day: e.Start.In(loc).Format("Mon 2 Jan"), Summary: titleOf(e), start: e.Start}
			if e.AllDay {
				tv.Time = "all day"
			} else {
				iv, _ := clip(e.Start, e.End, from, to)
				tv.Time = hm(e.Start) + "–" + hm(e.End)
				tv.Hours = iv.End.Sub(iv.Start).Hours()
			}
			view.Together = append(view.Together, tv)
		}
	}
	sort.SliceStable(view.Together, func(a, b int) bool { return view.Together[a].start.Before(view.Together[b].start) })

	if view.IsWeek {
		var busy []interval
		for _, in := range infos {
			busy = append(busy, busyIn(in.events, from, to)...)
		}
		busy = append(busy, busyIn(household, from, to)...)
		freeFrom := from
		if today := dayStart(now); today.After(freeFrom) {
			freeFrom = today
		}
		byDay := map[string]int{}
		for _, slot := range freeSlots(busy, freeFrom, to, time.Hour) {
			if !slot.End.After(now) {
				continue
			}
			if slot.Start.Before(now) {
				slot.Start = now
				if slot.End.Sub(slot.Start) < time.Hour {
					continue
				}
			}
			label := slot.Start.In(loc).Format("Mon 2 Jan")
			k, ok := byDay[label]
			if !ok {
				view.Free = append(view.Free, FreeDay{Day: label})
				k = len(view.Free) - 1
				byDay[label] = k
			}
			view.Free[k].Slots = append(view.Free[k].Slots, hm(slot.Start)+"–"+hm(slot.End))
		}
	}
	return view, nil
}
