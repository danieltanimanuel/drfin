package bucketlist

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

// List returns the items of an owner plus the family's, or everything for a nil owner.
// Open items come first: by category (Priority first), then by date.
func (r *Repository) List(ctx context.Context, ownerID *int) ([]Item, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, COALESCE(owner_id, 0), name, category, stage, COALESCE(price::text, ''),
			COALESCE(to_char(target_date, 'YYYY-MM-DD'), ''), COALESCE(note, ''), COALESCE(goal_id, 0),
			COALESCE(to_char(closed_at, 'YYYY-MM-DD'), '')
		FROM bucket_items
		WHERE $1::int IS NULL OR owner_id IS NULL OR owner_id = $1
		ORDER BY closed_at DESC NULLS FIRST,
			CASE category WHEN 'Priority' THEN 1 WHEN 'Holiday' THEN 2 ELSE 3 END,
			target_date NULLS LAST, id`, ownerID)
	if err != nil {
		return nil, fmt.Errorf("could not retrieve bucket list: %w", err)
	}
	defer rows.Close()

	list := []Item{}
	for rows.Next() {
		var i Item
		if err := rows.Scan(&i.ID, &i.OwnerID, &i.Name, &i.Category, &i.Stage, &i.Price,
			&i.TargetDate, &i.Note, &i.GoalID, &i.ClosedOn); err != nil {
			return nil, fmt.Errorf("could not scan bucket list item: %w", err)
		}
		list = append(list, i)
	}
	return list, rows.Err()
}

func (r *Repository) Create(ctx context.Context, i itemRow) (int, error) {
	var id int
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO bucket_items (owner_id, name, category, stage, price, target_date, note, goal_id)
		VALUES ($1, $2, $3, $4, $5::numeric, $6::date, $7, $8) RETURNING id`,
		i.OwnerID, i.Name, i.Category, i.Stage, i.Price, i.TargetDate, i.Note, i.GoalID).Scan(&id)
	if err != nil {
		return 0, writeFailure(err)
	}
	return id, nil
}

// Update changes an open item; a bought or dropped one must be reopened first.
func (r *Repository) Update(ctx context.Context, id int, i itemRow) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE bucket_items SET owner_id = $2, name = $3, category = $4, stage = $5,
			price = $6::numeric, target_date = $7::date, note = $8, goal_id = $9
		WHERE id = $1 AND closed_at IS NULL`,
		id, i.OwnerID, i.Name, i.Category, i.Stage, i.Price, i.TargetDate, i.Note, i.GoalID)
	return oneRow(res, err)
}

// SetStage moves an item. Closing it frees its goal for another item.
func (r *Repository) SetStage(ctx context.Context, id int, stage string, closed bool) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE bucket_items SET stage = $2,
			closed_at = CASE WHEN $3::boolean THEN COALESCE(closed_at, NOW()) END,
			goal_id = CASE WHEN $3::boolean THEN NULL ELSE goal_id END
		WHERE id = $1`, id, stage, closed)
	return oneRow(res, err)
}

func oneRow(res sql.Result, err error) error {
	if err != nil {
		return writeFailure(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("could not confirm bucket list update: %w", err)
	}
	if n != 1 {
		return ErrItemNotFound
	}
	return nil
}

func writeFailure(err error) error {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) {
		switch pqErr.Code {
		case "23505": // unique_violation: goal_id is the only unique column
			return ErrGoalTaken
		case "23503": // foreign_key_violation
			return fmt.Errorf("%w: unknown goal or owner", accounts.ErrInvalidInput)
		}
	}
	return fmt.Errorf("could not save bucket list item: %w", err)
}
