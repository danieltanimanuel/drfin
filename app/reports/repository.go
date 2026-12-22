package reports

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type Repository struct {
	db *sql.DB
}

func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

// ExpenseRow is one expense for the Google Sheets report. Amount stays the
// database's decimal text, so it never passes through a float.
type ExpenseRow struct {
	ID          int64
	Date        time.Time
	WeekStart   string // Monday, YYYY-MM-DD
	Month       string // YYYY-MM
	Semester    string // YYYY-H1 or YYYY-H2
	Year        string
	Owner       string
	Category    string
	Account     string
	Amount      string
	Description string
}

// ListExpenses uses the dashboard's expense rules (GetCategoryAggregatesByType):
// type Expense, not Cancelled, IDR accounts. All owners, all dates.
func (r *Repository) ListExpenses(ctx context.Context) ([]ExpenseRow, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT
			t.id,
			t.trade_date,
			to_char(date_trunc('week', t.trade_date), 'YYYY-MM-DD'),
			to_char(t.trade_date, 'YYYY-MM'),
			to_char(t.trade_date, 'YYYY') || '-H' || CASE WHEN extract(month FROM t.trade_date) <= 6 THEN '1' ELSE '2' END,
			to_char(t.trade_date, 'YYYY'),
			COALESCE(u.name, ''),
			c.name,
			a.name,
			t.amount::text,
			COALESCE(t.description, '')
		FROM transactions t
		JOIN transaction_types tt ON tt.id = t.type_id
		JOIN categories c ON c.id = t.category_id
		JOIN accounts a ON a.id = t.account_id
		LEFT JOIN users u ON u.id = a.owner_id
		WHERE tt.name = 'Expense'
		  AND t.status <> 'Cancelled'
		  AND a.currency = 'IDR'
		ORDER BY t.trade_date, t.id`)
	if err != nil {
		return nil, fmt.Errorf("could not list expenses: %w", err)
	}
	defer rows.Close()

	var list []ExpenseRow
	for rows.Next() {
		var e ExpenseRow
		if err := rows.Scan(&e.ID, &e.Date, &e.WeekStart, &e.Month, &e.Semester, &e.Year,
			&e.Owner, &e.Category, &e.Account, &e.Amount, &e.Description); err != nil {
			return nil, fmt.Errorf("could not scan expense: %w", err)
		}
		list = append(list, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating expenses: %w", err)
	}
	return list, nil
}
