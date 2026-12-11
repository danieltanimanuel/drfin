package assets

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/lib/pq"
)

type Repository struct {
	db *sql.DB
}

func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

// List returns one row per asset. ownerID nil = every owner.
func (r *Repository) List(ctx context.Context, ownerID *int) ([]Summary, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT a.id, a.owner_id, a.name, a.asset_type,
			COALESCE(SUM(e.amount), 0.00)::text,
			COALESCE(trim_scale(SUM(e.quantity))::text, ''),
			COALESCE(a.current_value::text, ''),
			COALESCE((a.current_value - COALESCE(SUM(e.amount), 0))::text, ''),
			COALESCE(to_char(a.maturity_date, 'YYYY-MM-DD'), ''),
			COALESCE(a.maturity_date <= CURRENT_DATE, FALSE),
			COALESCE((SUM(e.proceeds + e.amount) FILTER (WHERE e.kind = 'Sell'))::text, ''),
			COALESCE(SUM(e.amount), 0) = 0 AND COUNT(*) FILTER (WHERE e.kind = 'Sell') > 0,
			COALESCE(a.goal_id, 0)
		FROM assets a
		LEFT JOIN asset_entries e ON e.asset_id = a.id
		WHERE ($1::int IS NULL OR a.owner_id = $1)
		GROUP BY a.id
		ORDER BY a.asset_type, lower(a.name), a.id`, ownerID)
	if err != nil {
		return nil, fmt.Errorf("could not retrieve assets: %w", err)
	}
	defer rows.Close()

	list := []Summary{}
	for rows.Next() {
		var s Summary
		if err := rows.Scan(&s.ID, &s.OwnerID, &s.Name, &s.Type, &s.Cost, &s.Quantity, &s.CurrentValue, &s.Gain,
			&s.MaturityDate, &s.Matured, &s.Realized, &s.Closed, &s.GoalID); err != nil {
			return nil, fmt.Errorf("could not scan asset: %w", err)
		}
		list = append(list, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating assets: %w", err)
	}
	return list, nil
}

func (r *Repository) ListEntries(ctx context.Context, assetID int) ([]Entry, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, asset_id, COALESCE(transaction_id, 0), kind, amount::text,
			COALESCE(trim_scale(quantity)::text, ''), COALESCE(proceeds::text, ''),
			COALESCE((proceeds + amount)::text, ''), inserted_at
		FROM asset_entries
		WHERE asset_id = $1
		ORDER BY id DESC`, assetID)
	if err != nil {
		return nil, fmt.Errorf("could not retrieve asset entries: %w", err)
	}
	defer rows.Close()

	list := []Entry{}
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.AssetID, &e.TransactionID, &e.Kind, &e.Amount, &e.Quantity, &e.Proceeds, &e.Gain, &e.InsertedAt); err != nil {
			return nil, fmt.Errorf("could not scan asset entry: %w", err)
		}
		list = append(list, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating asset entries: %w", err)
	}
	return list, nil
}

// SetValue stores the user's current value; nil clears it.
func (r *Repository) SetValue(ctx context.Context, id int, value *string) error {
	// One statement, so the history cannot disagree with the asset.
	res, err := r.db.ExecContext(ctx, `
		WITH updated AS (
			UPDATE assets
			SET current_value = $2::numeric,
			    valued_at = CASE WHEN $2::numeric IS NULL THEN NULL ELSE NOW() END
			WHERE id = $1
			RETURNING id, current_value
		)
		INSERT INTO asset_values (asset_id, value)
		SELECT id, current_value FROM updated`, id, value)
	if err != nil {
		return fmt.Errorf("could not update asset value: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("could not confirm value update: %w", err)
	}
	if n != 1 {
		return fmt.Errorf("%w: id %d", ErrAssetNotFound, id)
	}
	return nil
}

// SetMaturity stores the maturity date; nil clears it.
func (r *Repository) SetMaturity(ctx context.Context, id int, date *string) error {
	res, err := r.db.ExecContext(ctx, `UPDATE assets SET maturity_date = $2::date WHERE id = $1`, id, date)
	if err != nil {
		return fmt.Errorf("could not update maturity date: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("could not confirm maturity update: %w", err)
	}
	if n != 1 {
		return fmt.Errorf("%w: id %d", ErrAssetNotFound, id)
	}
	return nil
}

// Create inserts a new asset with its Opening entry in one SQL transaction.
func (r *Repository) Create(ctx context.Context, ownerID int, name, assetType, cost string, quantity, value, maturity *string, goalID *int) (int, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("failed to start transaction: %w", err)
	}
	defer tx.Rollback() // no-op after a successful Commit

	var id int
	err = tx.QueryRowContext(ctx, `
		INSERT INTO assets (owner_id, name, asset_type, current_value, valued_at, maturity_date, goal_id)
		VALUES ($1, $2, $3, $4::numeric, CASE WHEN $4::numeric IS NULL THEN NULL ELSE NOW() END, $5::date, $6)
		RETURNING id`, ownerID, name, assetType, value, maturity, goalID).Scan(&id)
	if err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == "23505" { // unique_violation
			return 0, ErrAssetExists
		}
		return 0, goalWriteError(err) // an unknown goal or owner
	}
	if value != nil {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO asset_values (asset_id, value) VALUES ($1, $2::numeric)`, id, *value); err != nil {
			return 0, fmt.Errorf("could not record asset value: %w", err)
		}
	}
	if _, err := r.AddEntryTx(ctx, tx, id, nil, KindOpening, cost, quantity); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("failed to commit asset: %w", err)
	}
	return id, nil
}

//
// WRITE (inside the caller's SQL transaction)
//

// FindOrCreateTx returns the id of the owner's asset with this name (case-insensitive),
// creating it with assetType when it does not exist yet. An existing type is kept.
// The asset row stays locked until the SQL transaction ends.
func (r *Repository) FindOrCreateTx(ctx context.Context, tx *sql.Tx, ownerID int, name, assetType string) (int, error) {
	var id int
	err := tx.QueryRowContext(ctx, `
		INSERT INTO assets (owner_id, name, asset_type)
		VALUES ($1, $2, $3)
		ON CONFLICT (owner_id, lower(name)) DO UPDATE SET name = assets.name
		RETURNING id`, ownerID, name, assetType).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("could not create asset: %w", err)
	}
	return id, nil
}

// AddEntryTx inserts an entry; transactionID is nil only for an Opening entry.
func (r *Repository) AddEntryTx(ctx context.Context, tx *sql.Tx, assetID int, transactionID *int, kind, amount string, quantity *string) (int, error) {
	var id int
	err := tx.QueryRowContext(ctx, `
		INSERT INTO asset_entries (asset_id, transaction_id, kind, amount, quantity)
		VALUES ($1, $2, $3, $4::numeric, $5::numeric)
		RETURNING id`, assetID, transactionID, kind, amount, quantity).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("could not insert asset entry: %w", err)
	}
	return id, nil
}

func (r *Repository) GetEntryTx(ctx context.Context, tx *sql.Tx, id int) (*Entry, error) {
	var e Entry
	err := tx.QueryRowContext(ctx, `
		SELECT id, asset_id, COALESCE(transaction_id, 0), kind, amount::text, COALESCE(proceeds::text, '')
		FROM asset_entries WHERE id = $1`, id).
		Scan(&e.ID, &e.AssetID, &e.TransactionID, &e.Kind, &e.Amount, &e.Proceeds)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("%w: id %d", ErrEntryNotFound, id)
	}
	if err != nil {
		return nil, fmt.Errorf("could not read asset entry: %w", err)
	}
	return &e, nil
}

// LockHoldingTx locks the asset row and returns what is left of it.
func (r *Repository) LockHoldingTx(ctx context.Context, tx *sql.Tx, assetID int) (*Holding, error) {
	var h Holding
	err := tx.QueryRowContext(ctx, `SELECT owner_id FROM assets WHERE id = $1 FOR UPDATE`, assetID).Scan(&h.OwnerID)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("%w: id %d", ErrAssetNotFound, assetID)
	}
	if err != nil {
		return nil, fmt.Errorf("could not lock asset: %w", err)
	}
	err = tx.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(amount), 0.00)::text, COALESCE(trim_scale(SUM(quantity))::text, '')
		FROM asset_entries WHERE asset_id = $1`, assetID).Scan(&h.Cost, &h.Quantity)
	if err != nil {
		return nil, fmt.Errorf("could not read asset holding: %w", err)
	}
	return &h, nil
}

// AddSellTx records a sale. cost and quantity are positive here and stored negative.
// The current value is cleared because it no longer matches what is left.
func (r *Repository) AddSellTx(ctx context.Context, tx *sql.Tx, assetID, transactionID int, cost, proceeds string, quantity *string) (int, error) {
	var id int
	err := tx.QueryRowContext(ctx, `
		INSERT INTO asset_entries (asset_id, transaction_id, kind, amount, quantity, proceeds)
		VALUES ($1, $2, 'Sell', -($3::numeric), -($4::numeric), $5::numeric)
		RETURNING id`, assetID, transactionID, cost, quantity, proceeds).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("could not insert sale: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE assets SET current_value = NULL, valued_at = NULL WHERE id = $1`, assetID); err != nil {
		return 0, fmt.Errorf("could not clear asset value: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO asset_values (asset_id, value) VALUES ($1, NULL)`, assetID); err != nil {
		return 0, fmt.Errorf("could not record cleared value: %w", err)
	}
	return id, nil
}

// DeleteEntryTx removes the entry, and the asset too when it was its last entry.
// It is refused when the remaining sales would exceed the remaining purchases.
func (r *Repository) DeleteEntryTx(ctx context.Context, tx *sql.Tx, entryID, assetID int) error {
	// Lock the asset so a concurrent buy cannot add an entry to a row being removed.
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM assets WHERE id = $1 FOR UPDATE`, assetID); err != nil {
		return fmt.Errorf("could not lock asset: %w", err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM asset_entries WHERE id = $1`, entryID)
	if err != nil {
		return fmt.Errorf("could not delete asset entry: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("could not confirm entry delete: %w", err)
	}
	if n != 1 {
		return fmt.Errorf("%w: id %d", ErrEntryNotFound, entryID)
	}
	var oversold bool
	if err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(amount), 0) < 0 OR COALESCE(SUM(quantity), 0) < 0
		FROM asset_entries WHERE asset_id = $1`, assetID).Scan(&oversold); err != nil {
		return fmt.Errorf("could not check remaining holding: %w", err)
	}
	if oversold {
		return ErrAlreadySold // the caller rolls back the delete
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM assets
		WHERE id = $1 AND NOT EXISTS (SELECT 1 FROM asset_entries WHERE asset_id = $1)`, assetID); err != nil {
		return fmt.Errorf("could not delete empty asset: %w", err)
	}
	return nil
}

// HasEntryForTransactionTx reports whether the transaction was moved to an asset.
func (r *Repository) HasEntryForTransactionTx(ctx context.Context, tx *sql.Tx, transactionID int) (bool, error) {
	var exists bool
	err := tx.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM asset_entries WHERE transaction_id = $1)`,
		transactionID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("could not check asset entries: %w", err)
	}
	return exists, nil
}
