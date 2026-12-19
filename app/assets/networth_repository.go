package assets

import (
	"context"
	"fmt"

	"drfin/app/accounts"
)

// moneyAccount is an open account as the net worth view needs it.
type moneyAccount struct {
	OwnerID     int
	Name        string
	GroupName   string
	Currency    string
	Balance     string
	CreditLimit string // empty = none
}

// ListMoneyAccounts returns the open accounts. ownerID nil = every owner.
func (r *Repository) ListMoneyAccounts(ctx context.Context, ownerID *int) ([]moneyAccount, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT a.owner_id, a.name, COALESCE(ag.name, ''), a.currency, a.balance::text, COALESCE(a.credit_limit::text, '')
		FROM accounts a
		LEFT JOIN account_groups ag ON ag.id = a.account_group_id
		WHERE a.status = $2 AND ($1::int IS NULL OR a.owner_id = $1)
		ORDER BY a.id`, ownerID, accounts.StatusOpen)
	if err != nil {
		return nil, fmt.Errorf("could not retrieve accounts: %w", err)
	}
	defer rows.Close()

	var list []moneyAccount
	for rows.Next() {
		var a moneyAccount
		if err := rows.Scan(&a.OwnerID, &a.Name, &a.GroupName, &a.Currency, &a.Balance, &a.CreditLimit); err != nil {
			return nil, fmt.Errorf("could not scan account: %w", err)
		}
		list = append(list, a)
	}
	return list, rows.Err()
}

// CountClosedWithBalance counts closed accounts that still hold a balance; they are left out of the net worth.
func (r *Repository) CountClosedWithBalance(ctx context.Context, ownerID *int) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM accounts
		WHERE status <> $2 AND balance <> 0 AND ($1::int IS NULL OR owner_id = $1)`, ownerID, accounts.StatusOpen).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("could not count closed accounts: %w", err)
	}
	return n, nil
}

// ListOutstandingReceivables returns what each person still owes from split expenses.
func (r *Repository) ListOutstandingReceivables(ctx context.Context, ownerID *int) ([]BalanceLine, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT r.owner_id, r.name, SUM(e.amount)::text
		FROM receivables r JOIN receivable_entries e ON e.receivable_id = r.id
		WHERE ($1::int IS NULL OR r.owner_id = $1)
		GROUP BY r.id
		HAVING SUM(e.amount) > 0
		ORDER BY SUM(e.amount) DESC, r.id`, ownerID)
	if err != nil {
		return nil, fmt.Errorf("could not retrieve receivables: %w", err)
	}
	defer rows.Close()

	var list []BalanceLine
	for rows.Next() {
		l := BalanceLine{Kind: "Split expenses", Currency: accounts.CurrencyIDR, Converted: true}
		if err := rows.Scan(&l.OwnerID, &l.Name, &l.Balance); err != nil {
			return nil, fmt.Errorf("could not scan receivable: %w", err)
		}
		l.Amount = l.Balance
		list = append(list, l)
	}
	return list, rows.Err()
}

// RecentExpense returns the rupiah Expense total of the last 3 full months and how many of
// those months have any Expense, with the same filters as the dashboard's monthly total.
func (r *Repository) RecentExpense(ctx context.Context, ownerID *int) (total string, months int, err error) {
	err = r.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(t.amount), 0.00)::text, COUNT(DISTINCT date_trunc('month', t.trade_date))
		FROM transactions t
		JOIN transaction_types tt ON tt.id = t.type_id
		JOIN accounts a ON a.id = t.account_id
		WHERE tt.name = 'Expense' AND t.status <> 'Cancelled' AND a.currency = 'IDR'
			AND t.trade_date >= date_trunc('month', CURRENT_DATE) - INTERVAL '3 months'
			AND t.trade_date < date_trunc('month', CURRENT_DATE)
			AND ($1::int IS NULL OR a.owner_id = $1)`, ownerID).Scan(&total, &months)
	if err != nil {
		return "", 0, fmt.Errorf("could not retrieve recent expenses: %w", err)
	}
	return total, months, nil
}

// ListHeldCurrencies returns the foreign currencies of all open accounts.
func (r *Repository) ListHeldCurrencies(ctx context.Context) ([]string, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT DISTINCT currency FROM accounts WHERE status = $1 AND currency <> $2 ORDER BY currency`,
		accounts.StatusOpen, accounts.CurrencyIDR)
	if err != nil {
		return nil, fmt.Errorf("could not retrieve currencies: %w", err)
	}
	defer rows.Close()

	var list []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, fmt.Errorf("could not scan currency: %w", err)
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

func (r *Repository) ListRates(ctx context.Context) ([]Rate, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT currency, source, trim_scale(buy)::text, trim_scale(sell)::text, quoted_at, fetched_at < NOW() - INTERVAL '6 hours'
		FROM fx_rates ORDER BY currency, source`)
	if err != nil {
		return nil, fmt.Errorf("could not retrieve exchange rates: %w", err)
	}
	defer rows.Close()

	var list []Rate
	for rows.Next() {
		var x Rate
		if err := rows.Scan(&x.Currency, &x.Source, &x.Buy, &x.Sell, &x.QuotedAt, &x.Old); err != nil {
			return nil, fmt.Errorf("could not scan exchange rate: %w", err)
		}
		list = append(list, x)
	}
	return list, rows.Err()
}

// SaveRates replaces the stored rate of each currency and source, all or nothing.
func (r *Repository) SaveRates(ctx context.Context, rates []Rate) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to start transaction: %w", err)
	}
	defer tx.Rollback() // no-op after a successful Commit

	for _, x := range rates {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO fx_rates (currency, source, buy, sell, quoted_at)
			VALUES ($1, $2, $3::numeric, $4::numeric, $5)
			ON CONFLICT (currency, source) DO UPDATE
			SET buy = EXCLUDED.buy, sell = EXCLUDED.sell, quoted_at = EXCLUDED.quoted_at, fetched_at = NOW()`,
			x.Currency, x.Source, x.Buy, x.Sell, x.QuotedAt); err != nil {
			return fmt.Errorf("could not save %s rate: %w", x.Currency, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit exchange rates: %w", err)
	}
	return nil
}
