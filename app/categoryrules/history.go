package categoryrules

import (
	"context"
	"database/sql"
	"fmt"
	"math/big"
	"time"
)

// Run is one logged "apply rules" action. OwnerID is nil when it ran for all owners.
type Run struct {
	ID      int
	RunAt   time.Time
	OwnerID *int
	Updated int
}

// RunItem is the copy of a transaction taken when a run changed its category.
type RunItem struct {
	TradeDate   time.Time
	Description string
	Account     string
	Amount      *big.Float
	Category    string
}

// ListRuns returns the latest runs, newest first.
func (r *Repository) ListRuns(ctx context.Context) ([]Run, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, run_at, owner_id, updated_count
		FROM category_rule_runs
		ORDER BY id DESC
		LIMIT 50`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Run
	for rows.Next() {
		var x Run
		var owner sql.NullInt64
		if err := rows.Scan(&x.ID, &x.RunAt, &owner, &x.Updated); err != nil {
			return nil, err
		}
		if owner.Valid {
			id := int(owner.Int64)
			x.OwnerID = &id
		}
		list = append(list, x)
	}
	return list, rows.Err()
}

func (r *Repository) ListRunItems(ctx context.Context, runID int) ([]RunItem, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT trade_date, description, account_name, amount, category_name
		FROM category_rule_run_items
		WHERE run_id = $1
		ORDER BY trade_date DESC, id`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []RunItem
	for rows.Next() {
		var x RunItem
		var amount string
		if err := rows.Scan(&x.TradeDate, &x.Description, &x.Account, &amount, &x.Category); err != nil {
			return nil, err
		}
		var ok bool
		if x.Amount, ok = new(big.Float).SetString(amount); !ok {
			return nil, fmt.Errorf("invalid amount in run %d", runID)
		}
		list = append(list, x)
	}
	return list, rows.Err()
}

func (s *Service) ListRuns(ctx context.Context) ([]Run, error) {
	return s.repository.ListRuns(ctx)
}

func (s *Service) ListRunItems(ctx context.Context, runID int) ([]RunItem, error) {
	return s.repository.ListRunItems(ctx, runID)
}
