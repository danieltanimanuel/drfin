package synclog

import (
	"database/sql"
	"fmt"
)

type Repository struct {
	db *sql.DB
}

func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

// Start inserts a running row and returns its id.
func (r *Repository) Start(ownerID int) (int64, error) {
	var id int64
	err := r.db.QueryRow(`INSERT INTO gmail_sync_runs (owner_id) VALUES ($1) RETURNING id`, ownerID).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("start sync run: %w", err)
	}
	return id, nil
}

// Finish stores the result of a run together with its emails.
func (r *Repository) Finish(run Run, emails []Email) error {
	tx, err := r.db.Begin()
	if err != nil {
		return fmt.Errorf("finish sync run %d: %w", run.ID, err)
	}
	defer tx.Rollback()

	if _, err := tx.Exec(
		`UPDATE gmail_sync_runs SET
			gmail_address = NULLIF($2, ''), finished_at = now(), status = $3,
			found = $4, imported = $5, skipped = $6, failed = $7,
			error_message = NULLIF($8, ''), discovery_error = NULLIF($9, '')
		WHERE id = $1`,
		run.ID, run.GmailAddress, run.Status, run.Found, run.Imported, run.Skipped, run.Failed,
		run.Error, run.DiscoveryError,
	); err != nil {
		return fmt.Errorf("finish sync run %d: %w", run.ID, err)
	}

	for _, e := range emails {
		if _, err := tx.Exec(
			`INSERT INTO gmail_sync_run_emails
				(run_id, gmail_message_id, rfc822_message_id, sender, subject, internal_date, outcome, error_message, transaction_id)
			VALUES ($1, $2, NULLIF($3, ''), NULLIF($4, ''), NULLIF($5, ''), $6, $7, NULLIF($8, ''), $9)`,
			run.ID, e.GmailID, e.RFC822ID, e.Sender, e.Subject, e.InternalDate, e.Outcome, e.Error, e.TransactionID,
		); err != nil {
			return fmt.Errorf("store email of sync run %d: %w", run.ID, err)
		}
	}
	return tx.Commit()
}

const selectRuns = `SELECT r.id, r.owner_id, COALESCE(r.gmail_address, ''), r.started_at, r.finished_at, r.status,
		r.found, r.imported, r.skipped, r.failed,
		(SELECT count(*) FROM gmail_sync_run_emails e WHERE e.run_id = r.id AND e.outcome = 'candidate'),
		COALESCE(r.error_message, ''), COALESCE(r.discovery_error, '')
	FROM gmail_sync_runs r`

func scanRun(row interface{ Scan(...any) error }) (Run, error) {
	var run Run
	var finished sql.NullTime
	err := row.Scan(&run.ID, &run.OwnerID, &run.GmailAddress, &run.StartedAt, &finished, &run.Status,
		&run.Found, &run.Imported, &run.Skipped, &run.Failed, &run.Unhandled, &run.Error, &run.DiscoveryError)
	if finished.Valid {
		run.FinishedAt = &finished.Time
	}
	return run, err
}

// List returns the newest runs first. ownerID 0 means every owner.
func (r *Repository) List(ownerID, limit int) ([]Run, error) {
	rows, err := r.db.Query(selectRuns+`
		WHERE $1 = 0 OR r.owner_id = $1
		ORDER BY r.started_at DESC, r.id DESC
		LIMIT $2`, ownerID, limit)
	if err != nil {
		return nil, fmt.Errorf("list sync runs: %w", err)
	}
	defer rows.Close()

	runs := []Run{}
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return nil, fmt.Errorf("scan sync run: %w", err)
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

// Get returns sql.ErrNoRows (wrapped) when the run does not exist.
func (r *Repository) Get(id int64) (Run, error) {
	run, err := scanRun(r.db.QueryRow(selectRuns+` WHERE r.id = $1`, id))
	if err != nil {
		return Run{}, fmt.Errorf("get sync run %d: %w", id, err)
	}
	return run, nil
}

// Emails returns a run's emails, newest first.
func (r *Repository) Emails(runID int64) ([]Email, error) {
	rows, err := r.db.Query(
		`SELECT gmail_message_id, COALESCE(rfc822_message_id, ''), COALESCE(sender, ''), COALESCE(subject, ''),
			internal_date, outcome, COALESCE(error_message, ''), transaction_id
		FROM gmail_sync_run_emails WHERE run_id = $1
		ORDER BY internal_date DESC, id DESC`, runID)
	if err != nil {
		return nil, fmt.Errorf("list emails of sync run %d: %w", runID, err)
	}
	defer rows.Close()

	emails := []Email{}
	for rows.Next() {
		var e Email
		if err := rows.Scan(&e.GmailID, &e.RFC822ID, &e.Sender, &e.Subject, &e.InternalDate, &e.Outcome, &e.Error, &e.TransactionID); err != nil {
			return nil, fmt.Errorf("scan sync run email: %w", err)
		}
		emails = append(emails, e)
	}
	return emails, rows.Err()
}
