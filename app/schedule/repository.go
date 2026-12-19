package schedule

import (
	"context"
	"database/sql"
	"time"

	"github.com/lib/pq"
)

type Repository struct{ db *sql.DB }

func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

// ReplaceWindow makes the owner's stored events equal to what was fetched:
// events of calendars not in calendarIDs are deleted (any date); for the
// fetched calendars, events in [from, to) Google no longer returns are deleted
// and the rest are upserted.
func (r *Repository) ReplaceWindow(ctx context.Context, ownerID int, from, to time.Time, calendarIDs []string, events []Event) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`DELETE FROM calendar_events WHERE owner_id = $1 AND NOT (calendar_id = ANY($2))`,
		ownerID, pq.Array(calendarIDs)); err != nil {
		return err
	}

	keys := make([]string, 0, len(events))
	for _, e := range events {
		keys = append(keys, e.CalendarID+"\x1f"+e.GoogleEventID)
		_, err := tx.ExecContext(ctx, `
			INSERT INTO calendar_events
				(owner_id, calendar_id, household, google_event_id, ical_uid, summary, location,
				 start_at, end_at, all_day, busy, attendee_emails, synced_at)
			VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7, $8, $9, $10, $11, $12, now())
			ON CONFLICT (owner_id, calendar_id, google_event_id) DO UPDATE SET
				household = EXCLUDED.household, ical_uid = EXCLUDED.ical_uid, summary = EXCLUDED.summary,
				location = EXCLUDED.location, start_at = EXCLUDED.start_at, end_at = EXCLUDED.end_at,
				all_day = EXCLUDED.all_day, busy = EXCLUDED.busy, attendee_emails = EXCLUDED.attendee_emails,
				synced_at = now()`,
			ownerID, e.CalendarID, e.Household, e.GoogleEventID, e.ICalUID, e.Summary, e.Location,
			e.Start, e.End, e.AllDay, e.Busy, pq.Array(e.Attendees))
		if err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM calendar_events
		WHERE owner_id = $1 AND end_at > $2 AND start_at < $3
		  AND NOT ((calendar_id || chr(31) || google_event_id) = ANY($4))`,
		ownerID, from, to, pq.Array(keys)); err != nil {
		return err
	}
	return tx.Commit()
}

// Sources returns every owner's chosen calendars.
func (r *Repository) Sources(ctx context.Context) ([]CalendarSource, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT owner_id, google_calendar_id, name, role FROM calendar_sources ORDER BY owner_id, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CalendarSource
	for rows.Next() {
		var s CalendarSource
		if err := rows.Scan(&s.OwnerID, &s.CalendarID, &s.Name, &s.Role); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ReplaceSources stores the owner's full calendar choice.
func (r *Repository) ReplaceSources(ctx context.Context, ownerID int, sources []CalendarSource) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM calendar_sources WHERE owner_id = $1`, ownerID); err != nil {
		return err
	}
	for _, s := range sources {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO calendar_sources (owner_id, google_calendar_id, name, role) VALUES ($1, $2, $3, $4)`,
			ownerID, s.CalendarID, s.Name, s.Role); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *Repository) SetSyncState(ctx context.Context, ownerID int, syncErr error) error {
	var msg sql.NullString
	if syncErr != nil {
		msg = sql.NullString{String: syncErr.Error(), Valid: true}
	}
	// A failed sync keeps the last successful time.
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO calendar_sync_state (owner_id, last_synced_at, last_error)
		VALUES ($1, CASE WHEN $2::text IS NULL THEN now() END, $2)
		ON CONFLICT (owner_id) DO UPDATE SET
			last_synced_at = COALESCE(EXCLUDED.last_synced_at, calendar_sync_state.last_synced_at),
			last_error = EXCLUDED.last_error`, ownerID, msg)
	return err
}

func (r *Repository) SyncStates(ctx context.Context) ([]SyncState, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT owner_id, last_synced_at, COALESCE(last_error, '') FROM calendar_sync_state`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SyncState
	for rows.Next() {
		var s SyncState
		var t sql.NullTime
		if err := rows.Scan(&s.OwnerID, &t, &s.LastError); err != nil {
			return nil, err
		}
		if t.Valid {
			s.LastSyncedAt = &t.Time
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ListEvents returns every owner's events that overlap [from, to), by start time.
func (r *Repository) ListEvents(ctx context.Context, from, to time.Time) ([]Event, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT e.id, e.owner_id, e.calendar_id, COALESCE(s.name, ''), e.household, e.google_event_id,
		       COALESCE(e.ical_uid, ''), COALESCE(e.summary, ''), COALESCE(e.location, ''),
		       e.start_at, e.end_at, e.all_day, e.busy, e.attendee_emails, COALESCE(c.name, '')
		FROM calendar_events e
		LEFT JOIN activity_categories c ON c.id = e.category_id
		LEFT JOIN calendar_sources s ON s.owner_id = e.owner_id AND s.google_calendar_id = e.calendar_id
		WHERE e.end_at > $1 AND e.start_at < $2
		ORDER BY e.start_at, e.id`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.ID, &e.OwnerID, &e.CalendarID, &e.CalendarName, &e.Household, &e.GoogleEventID, &e.ICalUID, &e.Summary, &e.Location,
			&e.Start, &e.End, &e.AllDay, &e.Busy, pq.Array(&e.Attendees), &e.Category); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (r *Repository) Categories(ctx context.Context) ([]Category, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, name FROM activity_categories ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Category
	for rows.Next() {
		var c Category
		if err := rows.Scan(&c.ID, &c.Name); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *Repository) Rules(ctx context.Context) ([]Rule, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT r.id, r.keyword, r.category_id, c.name, r.priority
		FROM activity_rules r JOIN activity_categories c ON c.id = r.category_id
		ORDER BY c.name, r.keyword`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Rule
	for rows.Next() {
		var x Rule
		if err := rows.Scan(&x.ID, &x.Keyword, &x.CategoryID, &x.Category, &x.Priority); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (r *Repository) CreateRule(ctx context.Context, keyword string, categoryID, priority int) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO activity_rules (keyword, category_id, priority) VALUES ($1, $2, $3)`,
		keyword, categoryID, priority)
	return err
}

func (r *Repository) DeleteRule(ctx context.Context, id int) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM activity_rules WHERE id = $1`, id)
	return err
}

type eventText struct {
	ID         int64
	Summary    string
	Location   string
	CategoryID sql.NullInt64
}

func (r *Repository) eventTexts(ctx context.Context) ([]eventText, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, COALESCE(summary, ''), COALESCE(location, ''), category_id FROM calendar_events`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []eventText
	for rows.Next() {
		var t eventText
		if err := rows.Scan(&t.ID, &t.Summary, &t.Location, &t.CategoryID); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// setCategories writes the changed categories (0 = none) in one transaction.
func (r *Repository) setCategories(ctx context.Context, changes map[int64]int) error {
	if len(changes) == 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for id, cat := range changes {
		if _, err := tx.ExecContext(ctx,
			`UPDATE calendar_events SET category_id = NULLIF($2, 0) WHERE id = $1`, id, cat); err != nil {
			return err
		}
	}
	return tx.Commit()
}
