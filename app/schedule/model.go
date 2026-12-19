package schedule

import "time"

// loc is the wall clock used for days, weeks and free-time windows (WIB, no DST).
var loc = time.FixedZone("WIB", 7*60*60)

// Event is one imported calendar event. All-day events start at local midnight
// and end at the next local midnight after their last day.
type Event struct {
	ID            int64
	OwnerID       int // for a household event: the owner whose account fetched it
	CalendarID    string
	CalendarName  string
	Household     bool
	GoogleEventID string
	ICalUID       string
	Summary       string
	Location      string
	Start, End    time.Time
	AllDay        bool
	Busy          bool
	Attendees     []string // lowercase emails, organizer included
	Category      string   // activity category name, "" when no rule matched
}

// Calendar roles. A calendar without a stored role is not imported.
const (
	RolePersonal  = "personal"  // counts as the owner's own time
	RoleHousehold = "household" // shared lane: imported once, blocks free time only
)

// primaryID is the Google alias for an account's primary calendar. It is
// stored as is, so it is never confused with another owner's calendar.
const primaryID = "primary"

// CalendarSource is a calendar an owner chose to import.
type CalendarSource struct {
	OwnerID    int
	CalendarID string `json:"calendar_id"`
	Name       string `json:"name"`
	Role       string `json:"role"`
}

type Category struct {
	ID   int
	Name string
}

type Rule struct {
	ID         int
	Keyword    string
	CategoryID int
	Category   string
	Priority   int
}

type SyncState struct {
	OwnerID      int
	LastSyncedAt *time.Time
	LastError    string
}

type OwnerSyncResult struct {
	OwnerID  int    `json:"owner_id"`
	Name     string `json:"name"`
	OK       bool   `json:"ok"`
	Imported int    `json:"imported"`
	Error    string `json:"error,omitempty"`
}
