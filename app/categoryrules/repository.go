package categoryrules

import (
	"context"
	"database/sql"
	"errors"
)

var ErrRuleNotFound = errors.New("rule not found")

// Record is a stored rule as managed on the config screen, inactive ones included.
type Record struct {
	ID         int    `json:"id"`
	CategoryID int    `json:"category_id"`
	Field      string `json:"match_field"`
	Type       string `json:"match_type"`
	Pattern    string `json:"pattern"`
	Priority   int    `json:"priority"`
	Active     bool   `json:"active"`
}

func (r *Repository) List(ctx context.Context) ([]Record, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, category_id, match_field, match_type, pattern, priority, active
		FROM category_rules
		ORDER BY match_field, priority DESC, pattern, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Record
	for rows.Next() {
		var x Record
		if err := rows.Scan(&x.ID, &x.CategoryID, &x.Field, &x.Type, &x.Pattern, &x.Priority, &x.Active); err != nil {
			return nil, err
		}
		list = append(list, x)
	}
	return list, rows.Err()
}

func (r *Repository) Create(ctx context.Context, x Record) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO category_rules (category_id, match_field, match_type, pattern, priority, active)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		x.CategoryID, x.Field, x.Type, x.Pattern, x.Priority, x.Active)
	return err
}

func (r *Repository) Update(ctx context.Context, x Record) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE category_rules
		SET category_id = $2, match_field = $3, match_type = $4, pattern = $5, priority = $6, active = $7
		WHERE id = $1`,
		x.ID, x.CategoryID, x.Field, x.Type, x.Pattern, x.Priority, x.Active)
	return requireOneRow(res, err)
}

func (r *Repository) Delete(ctx context.Context, id int) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM category_rules WHERE id = $1`, id)
	return requireOneRow(res, err)
}

func requireOneRow(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrRuleNotFound
	}
	return nil
}
