package schedule

import (
	"sort"
	"time"
)

// Only timed, busy events take part in overlaps, busy hours and free time.
func timedBusy(e Event) bool { return !e.AllDay && e.Busy && e.End.After(e.Start) }

type interval struct{ Start, End time.Time }

func clip(s, e, from, to time.Time) (interval, bool) {
	if s.Before(from) {
		s = from
	}
	if e.After(to) {
		e = to
	}
	return interval{s, e}, e.After(s)
}

// merge sorts and joins overlapping or touching intervals.
func merge(ivs []interval) []interval {
	if len(ivs) == 0 {
		return nil
	}
	sorted := append([]interval(nil), ivs...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Start.Before(sorted[j].Start) })
	out := []interval{sorted[0]}
	for _, iv := range sorted[1:] {
		last := &out[len(out)-1]
		if !iv.Start.After(last.End) {
			if iv.End.After(last.End) {
				last.End = iv.End
			}
			continue
		}
		out = append(out, iv)
	}
	return out
}

func hours(ivs []interval) float64 {
	var d time.Duration
	for _, iv := range merge(ivs) {
		d += iv.End.Sub(iv.Start)
	}
	return d.Hours()
}

// Pair is two events whose times overlap; Start/End is the shared part.
type Pair struct {
	A, B       Event
	Start, End time.Time
}

func overlapPair(a, b Event) (Pair, bool) {
	if !timedBusy(a) || !timedBusy(b) {
		return Pair{}, false
	}
	if a.ICalUID != "" && a.ICalUID == b.ICalUID {
		return Pair{}, false // the same meeting, not a clash
	}
	iv, ok := clip(a.Start, a.End, b.Start, b.End)
	if !ok {
		return Pair{}, false
	}
	return Pair{A: a, B: b, Start: iv.Start, End: iv.End}, true
}

// ownOverlaps finds double bookings within one owner's events.
func ownOverlaps(evs []Event) []Pair {
	var out []Pair
	for i := range evs {
		for j := i + 1; j < len(evs); j++ {
			if p, ok := overlapPair(evs[i], evs[j]); ok {
				out = append(out, p)
			}
		}
	}
	return out
}

// crossOverlaps finds times both owners are busy with different events.
func crossOverlaps(a, b []Event) []Pair {
	var out []Pair
	for _, x := range a {
		for _, y := range b {
			if p, ok := overlapPair(x, y); ok {
				out = append(out, p)
			}
		}
	}
	return out
}

// sharedWith reports whether event e (of one owner) is also an event of the
// other owner: same iCalUID on their calendar, or their email among the attendees.
func sharedWith(e Event, otherEmail string, otherUIDs map[string]bool) bool {
	if e.ICalUID != "" && otherUIDs[e.ICalUID] {
		return true
	}
	if otherEmail == "" {
		return false
	}
	for _, a := range e.Attendees {
		if a == otherEmail {
			return true
		}
	}
	return false
}

// freeSlots returns gaps of at least min inside the daily windows of [from, to)
// where no busy interval of anyone falls. Windows are local wall clock.
func freeSlots(busy []interval, from, to time.Time, min time.Duration) []interval {
	merged := merge(busy)
	var out []interval
	for day := from; day.Before(to); day = day.AddDate(0, 0, 1) {
		ws, we := freeWindow(day)
		cursor := ws
		for _, b := range merged {
			if !b.End.After(cursor) || !b.Start.Before(we) {
				continue
			}
			if b.Start.Sub(cursor) >= min {
				out = append(out, interval{cursor, b.Start})
			}
			if b.End.After(cursor) {
				cursor = b.End
			}
		}
		if we.Sub(cursor) >= min {
			out = append(out, interval{cursor, we})
		}
	}
	return out
}

// freeWindow is when shared free time is looked for: weekday evenings,
// weekend daytime.
func freeWindow(day time.Time) (time.Time, time.Time) {
	y, m, d := day.In(loc).Date()
	at := func(h int) time.Time { return time.Date(y, m, d, h, 0, 0, 0, loc) }
	switch day.In(loc).Weekday() {
	case time.Saturday, time.Sunday:
		return at(8), at(22)
	default:
		return at(18), at(22)
	}
}
