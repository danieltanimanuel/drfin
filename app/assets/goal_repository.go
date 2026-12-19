package assets

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"drfin/app/accounts"

	"github.com/lib/pq"
)

// Open accounts, in any currency, that can hold money for a goal; liability groups never do.
const fundingAccounts = `
	FROM accounts a
	LEFT JOIN account_groups ag ON ag.id = a.account_group_id
	WHERE a.status = 'O' AND COALESCE(ag.name, '') NOT IN ('Credit', 'Debt', 'Loan')`

func (r *Repository) ListGoals(ctx context.Context) ([]Goal, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, name, COALESCE(target::text, ''), COALESCE(to_char(target_date, 'YYYY-MM-DD'), '') FROM goals ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("could not retrieve goals: %w", err)
	}
	defer rows.Close()

	list := []Goal{}
	for rows.Next() {
		var g Goal
		if err := rows.Scan(&g.ID, &g.Name, &g.Target, &g.TargetDate); err != nil {
			return nil, fmt.Errorf("could not scan goal: %w", err)
		}
		list = append(list, g)
	}
	return list, rows.Err()
}

func (r *Repository) ListFundingAccounts(ctx context.Context, ownerID *int) ([]FundingAccount, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT a.id, a.owner_id, a.name, a.balance::text, a.currency`+fundingAccounts+`
		AND ($1::int IS NULL OR a.owner_id = $1)
		ORDER BY a.id`, ownerID)
	if err != nil {
		return nil, fmt.Errorf("could not retrieve goal accounts: %w", err)
	}
	defer rows.Close()

	list := []FundingAccount{}
	for rows.Next() {
		var a FundingAccount
		if err := rows.Scan(&a.ID, &a.OwnerID, &a.Name, &a.Balance, &a.Currency); err != nil {
			return nil, fmt.Errorf("could not scan goal account: %w", err)
		}
		list = append(list, a)
	}
	return list, rows.Err()
}

// ListAllocations is ordered by goal so a shared account is always split the same way.
func (r *Repository) ListAllocations(ctx context.Context) ([]allocation, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT goal_id, account_id, COALESCE(amount::text, '') FROM goal_accounts ORDER BY goal_id, account_id`)
	if err != nil {
		return nil, fmt.Errorf("could not retrieve goal allocations: %w", err)
	}
	defer rows.Close()

	var list []allocation
	for rows.Next() {
		var a allocation
		if err := rows.Scan(&a.GoalID, &a.AccountID, &a.Amount); err != nil {
			return nil, fmt.Errorf("could not scan goal allocation: %w", err)
		}
		list = append(list, a)
	}
	return list, rows.Err()
}

func (r *Repository) CreateGoal(ctx context.Context, name string) (int, error) {
	var id int
	err := r.db.QueryRowContext(ctx, `INSERT INTO goals (name) VALUES ($1) RETURNING id`, name).Scan(&id)
	if err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == "23505" { // unique_violation
			return 0, ErrGoalExists
		}
		return 0, fmt.Errorf("could not create goal: %w", err)
	}
	return id, nil
}

// ListGoalLinks returns every holding and account linked to a goal, of all owners.
func (r *Repository) ListGoalLinks(ctx context.Context, goalID int) ([]GoalLink, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT owner_id, name FROM assets WHERE goal_id = $1
		UNION ALL
		SELECT a.owner_id, a.name FROM goal_accounts g JOIN accounts a ON a.id = g.account_id WHERE g.goal_id = $1
		ORDER BY 1, 2`, goalID)
	if err != nil {
		return nil, fmt.Errorf("could not retrieve goal links: %w", err)
	}
	defer rows.Close()

	list := []GoalLink{}
	for rows.Next() {
		var l GoalLink
		if err := rows.Scan(&l.OwnerID, &l.Name); err != nil {
			return nil, fmt.Errorf("could not scan goal link: %w", err)
		}
		list = append(list, l)
	}
	return list, rows.Err()
}

// DeleteGoal unlinks the goal's holdings and accounts and removes it, all or nothing.
// The holdings, accounts and balances themselves are not changed.
func (r *Repository) DeleteGoal(ctx context.Context, goalID int) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to start transaction: %w", err)
	}
	defer tx.Rollback() // no-op after a successful Commit

	// The lock keeps a concurrent request from linking something to the goal being removed.
	var id int
	err = tx.QueryRowContext(ctx, `SELECT id FROM goals WHERE id = $1 FOR UPDATE`, goalID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: id %d", ErrGoalNotFound, goalID)
	}
	if err != nil {
		return fmt.Errorf("could not lock goal: %w", err)
	}
	for _, query := range []string{
		`UPDATE assets SET goal_id = NULL WHERE goal_id = $1`,
		`DELETE FROM goal_accounts WHERE goal_id = $1`,
		`DELETE FROM goal_targets WHERE goal_id = $1`,
		`DELETE FROM goals WHERE id = $1`,
	} {
		if _, err := tx.ExecContext(ctx, query, goalID); err != nil {
			return fmt.Errorf("could not delete goal: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit goal delete: %w", err)
	}
	return nil
}

// SetTarget stores the target and target date of a goal, shared by all owners; nil removes one.
func (r *Repository) SetTarget(ctx context.Context, goalID int, amount, date *string) error {
	res, err := r.db.ExecContext(ctx,
		`UPDATE goals SET target = $2::numeric, target_date = $3::date WHERE id = $1`, goalID, amount, date)
	if err != nil {
		return goalWriteError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("could not confirm target update: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("%w: unknown goal", accounts.ErrInvalidInput)
	}
	return nil
}

// SetAllocation links an account to a goal; a nil amount means the rest of the balance.
func (r *Repository) SetAllocation(ctx context.Context, goalID, accountID int, amount *string) error {
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO goal_accounts (account_id, goal_id, amount)
		SELECT a.id, $2::int, $3::numeric`+fundingAccounts+` AND a.id = $1
		ON CONFLICT (account_id, goal_id) DO UPDATE SET amount = EXCLUDED.amount`, accountID, goalID, amount)
	if err != nil {
		return goalWriteError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("could not confirm goal account: %w", err)
	}
	if n != 1 {
		return fmt.Errorf("%w: account %d cannot fund a goal", accounts.ErrInvalidInput, accountID)
	}
	return nil
}

func (r *Repository) DeleteAllocation(ctx context.Context, goalID, accountID int) error {
	if _, err := r.db.ExecContext(ctx,
		`DELETE FROM goal_accounts WHERE goal_id = $1 AND account_id = $2`, goalID, accountID); err != nil {
		return fmt.Errorf("could not remove goal account: %w", err)
	}
	return nil
}

// SetAssetGoal stores the goal of an asset; nil clears it.
func (r *Repository) SetAssetGoal(ctx context.Context, assetID int, goalID *int) error {
	res, err := r.db.ExecContext(ctx, `UPDATE assets SET goal_id = $2 WHERE id = $1`, assetID, goalID)
	if err != nil {
		return goalWriteError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("could not confirm goal update: %w", err)
	}
	if n != 1 {
		return fmt.Errorf("%w: id %d", ErrAssetNotFound, assetID)
	}
	return nil
}

// goalWriteError turns an unknown goal or owner into an input error.
func goalWriteError(err error) error {
	if err == nil {
		return nil
	}
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23503" { // foreign_key_violation
		return fmt.Errorf("%w: unknown goal or owner", accounts.ErrInvalidInput)
	}
	return fmt.Errorf("could not save: %w", err)
}

// Trend returns cost and value at the end of each of the last 12 months. Buys and
// sales are dated by their transaction, opening entries by when they were added.
// An asset without a recorded value counts at cost; a value recorded before a
// later-dated sale no longer applies.
func (r *Repository) Trend(ctx context.Context, ownerID *int) ([]TrendPoint, error) {
	rows, err := r.db.QueryContext(ctx, `
		WITH months AS (
			SELECT m, m + INTERVAL '1 month' AS next
			FROM generate_series(
				date_trunc('month', CURRENT_DATE::timestamp) - INTERVAL '11 months',
				date_trunc('month', CURRENT_DATE::timestamp),
				INTERVAL '1 month') AS m
		), entries AS (
			SELECT e.asset_id, e.kind, e.amount, COALESCE(t.trade_date, e.inserted_at) AS at
			FROM asset_entries e
			JOIN assets a ON a.id = e.asset_id
			LEFT JOIN transactions t ON t.id = e.transaction_id
			WHERE ($1::int IS NULL OR a.owner_id = $1)
		), held AS (
			SELECT months.m, months.next, e.asset_id, SUM(e.amount) AS cost
			FROM months JOIN entries e ON e.at < months.next
			GROUP BY months.m, months.next, e.asset_id
		)
		SELECT to_char(months.m, 'YYYY-MM'),
			COALESCE(SUM(h.cost), 0.00)::text,
			COALESCE(SUM(CASE WHEN h.cost <= 0 THEN 0 ELSE COALESCE(v.value, h.cost) END), 0.00)::text
		FROM months
		LEFT JOIN held h ON h.m = months.m
		LEFT JOIN LATERAL (
			SELECT av.value FROM asset_values av
			WHERE av.asset_id = h.asset_id AND av.valued_at < h.next
				AND NOT EXISTS (
					SELECT 1 FROM entries s
					WHERE s.asset_id = h.asset_id AND s.kind = 'Sell' AND s.at > av.valued_at AND s.at < h.next)
			ORDER BY av.valued_at DESC, av.id DESC
			LIMIT 1
		) v ON TRUE
		GROUP BY months.m
		ORDER BY months.m`, ownerID)
	if err != nil {
		return nil, fmt.Errorf("could not retrieve asset trend: %w", err)
	}
	defer rows.Close()

	list := []TrendPoint{}
	for rows.Next() {
		var p TrendPoint
		if err := rows.Scan(&p.Month, &p.Cost, &p.Value); err != nil {
			return nil, fmt.Errorf("could not scan asset trend: %w", err)
		}
		list = append(list, p)
	}
	return list, rows.Err()
}
