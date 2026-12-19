package assets

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"drfin/app/accounts"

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
			COALESCE(a.goal_id, 0),
			COALESCE(to_char(a.valued_at, 'YYYY-MM-DD'), ''),
			a.asset_type <> 'Deposit' AND COALESCE(a.valued_at < NOW() - INTERVAL '30 days', TRUE),
			COALESCE(trim_scale(a.coupon_rate)::text, ''),
			COALESCE(a.face_value::text, ''),
			COALESCE(a.coupon_months, 0),
			COALESCE(to_char(a.coupon_from, 'YYYY-MM-DD'), ''),
			(SELECT COALESCE(SUM(t.amount), 0.00)::text
				FROM asset_coupons c JOIN transactions t ON t.id = c.transaction_id
				WHERE c.asset_id = a.id AND t.status <> 'Cancelled'),
			COALESCE(SUM(e.amount) FILTER (WHERE e.kind <> 'Sell'), 0.00)::text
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
			&s.MaturityDate, &s.Matured, &s.Realized, &s.Closed, &s.GoalID, &s.ValuedAt, &s.ValueStale,
			&s.CouponRate, &s.FaceValue, &s.CouponMonths, &s.CouponFrom, &s.CouponsReceived, &s.Invested); err != nil {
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

// SetQuantity corrects the total units held. The difference goes on the newest purchase; cost is
// unchanged. A stock's current value keeps its price per share; other types keep their typed value.
func (r *Repository) SetQuantity(ctx context.Context, id int, quantity string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to start transaction: %w", err)
	}
	defer tx.Rollback() // no-op after a successful Commit

	holding, err := r.LockHoldingTx(ctx, tx, id)
	if err != nil {
		return err
	}
	if holding.Cost == "0.00" {
		return fmt.Errorf("%w: this asset is closed", accounts.ErrInvalidInput)
	}
	held := holding.Quantity
	if held == "" {
		held = "0"
	}

	var positive bool
	err = tx.QueryRowContext(ctx, `
		UPDATE asset_entries
		SET quantity = COALESCE(quantity, 0) + $2::numeric - $3::numeric
		WHERE id = (SELECT MAX(id) FROM asset_entries WHERE asset_id = $1 AND kind <> 'Sell')
		RETURNING quantity > 0`, id, quantity, held).Scan(&positive)
	if err != nil {
		return fmt.Errorf("could not update units: %w", err)
	}
	if !positive {
		return fmt.Errorf("%w: the newest purchase would have no units left", accounts.ErrInvalidInput)
	}

	if holding.Type == TypeStock {
		// valued_at stays: the price itself is not newer.
		if _, err := tx.ExecContext(ctx, `
			WITH scaled AS (
				SELECT id, current_value AS old, round(current_value * $2::numeric / NULLIF($3::numeric, 0), 2) AS value
				FROM assets WHERE id = $1
			), history AS (
				INSERT INTO asset_values (asset_id, value)
				SELECT id, value FROM scaled WHERE value <> old
			)
			UPDATE assets a SET current_value = s.value
			FROM scaled s WHERE a.id = s.id AND s.value <> s.old`, id, quantity, held); err != nil {
			return fmt.Errorf("could not update stock value: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit units: %w", err)
	}
	return nil
}

// ApplyStockPrices values every open stock at shares x price (by ticker = asset name), all or nothing.
// It returns how many were valued and a warning for each one that keeps its old value.
func (r *Repository) ApplyStockPrices(ctx context.Context, prices map[string]string) (int, []string, error) {
	warnings := []string{}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, warnings, fmt.Errorf("failed to start transaction: %w", err)
	}
	defer tx.Rollback() // no-op after a successful Commit

	// Buying and selling lock the asset row too, so the units read below cannot change before the commit.
	if _, err := tx.ExecContext(ctx,
		`SELECT id FROM assets WHERE asset_type = $1 ORDER BY id FOR UPDATE`, TypeStock); err != nil {
		return 0, warnings, fmt.Errorf("could not lock stocks: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT a.id, upper(trim(a.name))
		FROM assets a JOIN asset_entries e ON e.asset_id = a.id
		WHERE a.asset_type = $1
		GROUP BY a.id
		HAVING SUM(e.amount) > 0
		ORDER BY a.id`, TypeStock)
	if err != nil {
		return 0, warnings, fmt.Errorf("could not retrieve stocks: %w", err)
	}
	defer rows.Close()
	type stock struct {
		id     int
		ticker string
	}
	var stocks []stock
	for rows.Next() {
		var s stock
		if err := rows.Scan(&s.id, &s.ticker); err != nil {
			return 0, warnings, fmt.Errorf("could not scan stock: %w", err)
		}
		stocks = append(stocks, s)
	}
	if err := rows.Err(); err != nil {
		return 0, warnings, fmt.Errorf("error iterating stocks: %w", err)
	}

	saved := 0
	for _, s := range stocks {
		price, ok := prices[s.ticker]
		if !ok {
			warnings = append(warnings, "no price found for "+s.ticker)
			continue
		}
		// An entry without units would make the value too low. History gets a row only on a change.
		var id int
		err := tx.QueryRowContext(ctx, `
			WITH priced AS (
				SELECT a.id, a.current_value AS old, round(SUM(e.quantity) * $2::numeric, 2) AS value
				FROM assets a JOIN asset_entries e ON e.asset_id = a.id
				WHERE a.id = $1
				GROUP BY a.id
				HAVING bool_and(e.quantity IS NOT NULL) AND SUM(e.quantity) > 0
			), history AS (
				INSERT INTO asset_values (asset_id, value)
				SELECT id, value FROM priced WHERE value IS DISTINCT FROM old
			)
			UPDATE assets a SET current_value = p.value, valued_at = NOW()
			FROM priced p WHERE a.id = p.id
			RETURNING a.id`, s.id, price).Scan(&id)
		if err == sql.ErrNoRows {
			warnings = append(warnings, s.ticker+" has an entry without units")
			continue
		}
		if err != nil {
			return 0, warnings, fmt.Errorf("could not update stock value: %w", err)
		}
		saved++
	}
	if err := tx.Commit(); err != nil {
		return 0, warnings, fmt.Errorf("failed to commit stock values: %w", err)
	}
	return saved, warnings, nil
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
func (r *Repository) Create(ctx context.Context, ownerID int, name, assetType, cost string, quantity, value, maturity *string, goalID *int, couponRate, faceValue *string) (int, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("failed to start transaction: %w", err)
	}
	defer tx.Rollback() // no-op after a successful Commit

	var id int
	err = tx.QueryRowContext(ctx, `
		INSERT INTO assets (owner_id, name, asset_type, current_value, valued_at, maturity_date, goal_id, coupon_rate, face_value)
		VALUES ($1, $2, $3, $4::numeric, CASE WHEN $4::numeric IS NULL THEN NULL ELSE NOW() END, $5::date, $6, $7::numeric, $8::numeric)
		RETURNING id`, ownerID, name, assetType, value, maturity, goalID, couponRate, faceValue).Scan(&id)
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
	err := tx.QueryRowContext(ctx, `SELECT owner_id, asset_type FROM assets WHERE id = $1 FOR UPDATE`, assetID).Scan(&h.OwnerID, &h.Type)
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

// HasEntryForTransactionTx reports whether the transaction is linked to an asset: buy, sale or coupon.
func (r *Repository) HasEntryForTransactionTx(ctx context.Context, tx *sql.Tx, transactionID int) (bool, error) {
	var exists bool
	err := tx.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM asset_entries WHERE transaction_id = $1)
		     OR EXISTS (SELECT 1 FROM asset_coupons WHERE transaction_id = $1)`,
		transactionID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("could not check asset entries: %w", err)
	}
	return exists, nil
}

// SetCouponTerms stores a bond's coupon rate, face value and schedule; nil clears.
func (r *Repository) SetCouponTerms(ctx context.Context, id int, rate, face *string, months *int, from *string) error {
	res, err := r.db.ExecContext(ctx,
		`UPDATE assets SET coupon_rate = $2::numeric, face_value = $3::numeric, coupon_months = $5::smallint, coupon_from = $6::date
		WHERE id = $1 AND asset_type = $4`,
		id, rate, face, TypeBond, months, from)
	if err != nil {
		return fmt.Errorf("could not update coupon: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("could not confirm coupon update: %w", err)
	}
	if n != 1 {
		return fmt.Errorf("%w: no bond with id %d", ErrAssetNotFound, id)
	}
	return nil
}

func (r *Repository) ListCoupons(ctx context.Context, assetID int) ([]Coupon, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT t.id, to_char(t.trade_date, 'YYYY-MM-DD'), t.amount::text
		FROM asset_coupons c JOIN transactions t ON t.id = c.transaction_id
		WHERE c.asset_id = $1 AND t.status <> 'Cancelled'
		ORDER BY t.trade_date DESC, t.id DESC`, assetID)
	if err != nil {
		return nil, fmt.Errorf("could not retrieve coupons: %w", err)
	}
	defer rows.Close()

	list := []Coupon{}
	for rows.Next() {
		var c Coupon
		if err := rows.Scan(&c.TransactionID, &c.Date, &c.Amount); err != nil {
			return nil, fmt.Errorf("could not scan coupon: %w", err)
		}
		list = append(list, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating coupons: %w", err)
	}
	return list, nil
}

// ListBondIncomes returns, from a date on, the Incomes linked to a bond and the rupiah Incomes
// linked to no asset.
func (r *Repository) ListBondIncomes(ctx context.Context, ownerID *int, from string) ([]BondIncome, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT COALESCE(c.asset_id, 0), acc.owner_id, t.id, to_char(t.trade_date, 'YYYY-MM-DD'), t.amount::text
		FROM transactions t
		JOIN accounts acc ON acc.id = t.account_id
		LEFT JOIN asset_coupons c ON c.transaction_id = t.id
		WHERE t.type_id = 2 AND t.status <> 'Cancelled' AND t.trade_date >= $2::date
			AND ($1::int IS NULL OR acc.owner_id = $1)
			AND (c.asset_id IS NOT NULL OR (acc.currency = 'IDR'
				AND NOT EXISTS (SELECT 1 FROM asset_entries e WHERE e.transaction_id = t.id)))
		ORDER BY t.trade_date, t.id`, ownerID, from)
	if err != nil {
		return nil, fmt.Errorf("could not retrieve bond incomes: %w", err)
	}
	defer rows.Close()

	var list []BondIncome
	for rows.Next() {
		var i BondIncome
		if err := rows.Scan(&i.AssetID, &i.OwnerID, &i.TransactionID, &i.Date, &i.Amount); err != nil {
			return nil, fmt.Errorf("could not scan bond income: %w", err)
		}
		list = append(list, i)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating bond incomes: %w", err)
	}
	return list, nil
}

// AddCouponTx links an Income transaction to a bond.
func (r *Repository) AddCouponTx(ctx context.Context, tx *sql.Tx, assetID, transactionID int) error {
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO asset_coupons (transaction_id, asset_id) VALUES ($1, $2)`, transactionID, assetID); err != nil {
		return fmt.Errorf("could not link coupon: %w", err)
	}
	return nil
}

// DeleteCoupon removes the link; the Income transaction is untouched.
func (r *Repository) DeleteCoupon(ctx context.Context, transactionID int) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM asset_coupons WHERE transaction_id = $1`, transactionID)
	if err != nil {
		return fmt.Errorf("could not unlink coupon: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("could not confirm coupon unlink: %w", err)
	}
	if n != 1 {
		return fmt.Errorf("%w: transaction %d", ErrCouponNotFound, transactionID)
	}
	return nil
}
