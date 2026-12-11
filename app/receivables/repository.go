package receivables

import (
	"context"
	"database/sql"
	"fmt"
	"log"
)

type Repository struct {
	db *sql.DB
}

func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

//
// READ
//

// List returns one row per person. ownerID nil = every owner. Unpaid people come first.
func (r *Repository) List(ctx context.Context, ownerID *int) ([]Summary, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT r.id, r.owner_id, r.name,
			COALESCE(SUM(e.amount) FILTER (WHERE e.kind = 'Loan'), 0)::text,
			COALESCE(-SUM(e.amount) FILTER (WHERE e.kind = 'Repayment'), 0)::text,
			COALESCE(SUM(e.amount), 0)::text
		FROM receivables r
		LEFT JOIN receivable_entries e ON e.receivable_id = r.id
		WHERE ($1::int IS NULL OR r.owner_id = $1) AND 
		GROUP BY r.id
		ORDER BY COALESCE(SUM(e.amount), 0) DESC, r.name, r.id`, ownerID)
	if err != nil {
		log.Printf("Error fetching receivables: %v", err)
		return nil, fmt.Errorf("could not retrieve receivables: %w", err)
	}
	defer rows.Close()

	list := []Summary{}
	for rows.Next() {
		var s Summary
		if err := rows.Scan(&s.ID, &s.OwnerID, &s.Name, &s.Lent, &s.Repaid, &s.Outstanding); err != nil {
			return nil, fmt.Errorf("could not scan receivable: %w", err)
		}
		list = append(list, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating receivables: %w", err)
	}
	return list, nil
}

func (r *Repository) ListEntries(ctx context.Context, receivableID int) ([]Entry, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, receivable_id, transaction_id, kind, amount::text, description, inserted_at
		FROM receivable_entries
		WHERE receivable_id = $1
		ORDER BY id DESC`, receivableID)
	if err != nil {
		log.Printf("Error fetching receivable entries: %v", err)
		return nil, fmt.Errorf("could not retrieve receivable entries: %w", err)
	}
	defer rows.Close()

	list := []Entry{}
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.ReceivableID, &e.TransactionID, &e.Kind, &e.Amount, &e.Description, &e.InsertedAt); err != nil {
			return nil, fmt.Errorf("could not scan receivable entry: %w", err)
		}
		list = append(list, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating receivable entries: %w", err)
	}
	return list, nil
}

func (r *Repository) GetOwnerID(ctx context.Context, receivableID int) (int, error) {
	var ownerID int
	err := r.db.QueryRowContext(ctx, `SELECT owner_id FROM receivables WHERE id = $1`, receivableID).Scan(&ownerID)
	if err == sql.ErrNoRows {
		return 0, fmt.Errorf("%w: id %d", ErrReceivableNotFound, receivableID)
	}
	if err != nil {
		return 0, fmt.Errorf("could not read receivable owner: %w", err)
	}
	return ownerID, nil
}

//
// WRITE (inside the caller's SQL transaction)
//

// FindOrCreateTx returns the owner's receivable with this name (case-insensitive),
// creating it when it does not exist yet.
func (r *Repository) FindOrCreateTx(ctx context.Context, tx *sql.Tx, ownerID int, name string) (*Receivable, error) {
	var rec Receivable
	err := tx.QueryRowContext(ctx, `
		INSERT INTO receivables (owner_id, name)
		VALUES ($1, $2)
		ON CONFLICT (owner_id, lower(name)) DO UPDATE SET name = receivables.name
		RETURNING id, owner_id, name`, ownerID, name).Scan(&rec.ID, &rec.OwnerID, &rec.Name)
	if err != nil {
		log.Printf("Error finding or creating receivable: %v", err)
		return nil, fmt.Errorf("could not create receivable: %w", err)
	}
	return &rec, nil
}

// LockTx reads a receivable and locks its row until the SQL transaction ends.
func (r *Repository) LockTx(ctx context.Context, tx *sql.Tx, id int) (*Receivable, error) {
	var rec Receivable
	err := tx.QueryRowContext(ctx, `SELECT id, owner_id, name FROM receivables WHERE id = $1 FOR UPDATE`, id).
		Scan(&rec.ID, &rec.OwnerID, &rec.Name)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("%w: id %d", ErrReceivableNotFound, id)
	}
	if err != nil {
		return nil, fmt.Errorf("could not lock receivable: %w", err)
	}
	return &rec, nil
}

// OutstandingTx returns SUM(amount) as a 2-decimal string.
func (r *Repository) OutstandingTx(ctx context.Context, tx *sql.Tx, receivableID int) (string, error) {
	var total string
	err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(amount), 0)::text FROM receivable_entries WHERE receivable_id = $1`,
		receivableID).Scan(&total)
	if err != nil {
		return "", fmt.Errorf("could not read outstanding amount: %w", err)
	}
	return total, nil
}

func (r *Repository) AddEntryTx(ctx context.Context, tx *sql.Tx, receivableID, transactionID int, kind, amount, description string) (int, error) {
	var id int
	err := tx.QueryRowContext(ctx, `
		INSERT INTO receivable_entries (receivable_id, transaction_id, kind, amount, description)
		VALUES ($1, $2, $3, $4::numeric, $5)
		RETURNING id`, receivableID, transactionID, kind, amount, description).Scan(&id)
	if err != nil {
		log.Printf("Error inserting receivable entry: %v", err)
		return 0, fmt.Errorf("could not insert receivable entry: %w", err)
	}
	return id, nil
}

func (r *Repository) GetEntryTx(ctx context.Context, tx *sql.Tx, id int) (*Entry, error) {
	var e Entry
	err := tx.QueryRowContext(ctx, `
		SELECT id, receivable_id, transaction_id, kind, amount::text, description, inserted_at
		FROM receivable_entries WHERE id = $1`, id).
		Scan(&e.ID, &e.ReceivableID, &e.TransactionID, &e.Kind, &e.Amount, &e.Description, &e.InsertedAt)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("%w: id %d", ErrEntryNotFound, id)
	}
	if err != nil {
		return nil, fmt.Errorf("could not read receivable entry: %w", err)
	}
	return &e, nil
}

func (r *Repository) DeleteEntryTx(ctx context.Context, tx *sql.Tx, id int) error {
	res, err := tx.ExecContext(ctx, `DELETE FROM receivable_entries WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("could not delete receivable entry: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("could not confirm entry delete: %w", err)
	}
	if n != 1 {
		return fmt.Errorf("%w: id %d", ErrEntryNotFound, id)
	}
	return nil
}

// HasEntryForTransactionTx reports whether any entry (Loan or Repayment) points at the transaction.
func (r *Repository) HasEntryForTransactionTx(ctx context.Context, tx *sql.Tx, transactionID int) (bool, error) {
	var exists bool
	err := tx.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM receivable_entries WHERE transaction_id = $1)`,
		transactionID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("could not check receivable entries: %w", err)
	}
	return exists, nil
}
