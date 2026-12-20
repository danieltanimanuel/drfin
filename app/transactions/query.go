package transactions

const (
	queryInsertRuleRun = `INSERT INTO category_rule_runs (owner_id) VALUES ($1) RETURNING id`

	// Copies the row after its category was changed.
	queryInsertRuleRunItem = `
		INSERT INTO category_rule_run_items (run_id, transaction_id, trade_date, description, account_name, amount, category_name)
		SELECT $1, t.id, t.trade_date, COALESCE(t.description, ''), a.name, t.amount, c.name
		FROM transactions t
		JOIN accounts a ON a.id = t.account_id
		JOIN categories c ON c.id = t.category_id
		WHERE t.id = $2`

	queryFinishRuleRun = `UPDATE category_rule_runs SET updated_count = $2 WHERE id = $1`

	// Touches only the category, and only while the row is still an Unknown Expense.
	queryCategorizeUnknown = `
		UPDATE transactions
		SET category_id = $2, last_updated_at = NOW()
		WHERE id = $1 AND type_id = 1 AND status <> 'Cancelled'
		  AND category_id IN (SELECT id FROM categories WHERE name = 'Unknown')`

	queryGetAllTransaction = `
        SELECT 
            t.id, t.parent_id, t.trade_date, t.type_id, t.category_id, t.account_id, 
            t.account_dest_id, t.amount, t.description, t.status, t.source, 
            t.inserted_at, t.last_updated_at, t.confirmed_at, 
            c.name, 
			tt.name,
			a.name,
			ad.name,
			COALESCE((SELECT s.name FROM asset_entries e JOIN assets s ON s.id = e.asset_id WHERE e.transaction_id = t.id), ''),
			t.dest_amount, COALESCE(a.currency, 'IDR'), COALESCE(ad.currency, '')
        FROM 
            transactions t
        LEFT JOIN 
            transaction_types tt ON t.type_id = tt.id
        LEFT JOIN 
            accounts a ON t.account_id = a.id
        LEFT JOIN 
            accounts ad ON t.account_dest_id = ad.id
        LEFT JOIN 
            categories c ON t.category_id = c.id
         WHERE ($1::int IS NULL OR a.owner_id = $1 OR ad.owner_id = $1) AND t.status <> 'Cancelled'
        ORDER BY 
            t.id DESC
    `
    queryGetTransactionByID = 
    `
        SELECT 
            t.id, t.parent_id, t.trade_date, t.type_id, t.category_id, t.account_id, 
            t.account_dest_id, t.amount, t.description, t.status, t.source, 
            t.inserted_at, t.last_updated_at, t.confirmed_at, 
            c.name, 
			tt.name,
			a.name,
			ad.name,
			t.dest_amount, COALESCE(a.currency, 'IDR'), COALESCE(ad.currency, '')
        FROM 
            transactions t
        LEFT JOIN 
            transaction_types tt ON t.type_id = tt.id
        LEFT JOIN 
            accounts a ON t.account_id = a.id
        LEFT JOIN 
            accounts ad ON t.account_dest_id = ad.id
        LEFT JOIN 
            categories c ON t.category_id = c.id
        WHERE t.id = $1
    `

    

	queryInsertTransactionManual = `INSERT INTO transactions (parent_id, trade_date, type_id, category_id, account_id, account_dest_id, amount, description, status, source, inserted_at, last_updated_at, confirmed_at, dest_amount) 
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NOW(), NOW(), NOW(), $11::numeric) RETURNING id`

	queryInsertTransactionAuto = `INSERT INTO transactions (parent_id, trade_date, type_id, category_id, account_id, account_dest_id, amount, description, status, source, inserted_at, last_updated_at, dest_amount) 
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NOW(), NOW(), $11::numeric) RETURNING id`

    queryInsertTransactionAdjustment = `INSERT INTO transactions (parent_id, trade_date, type_id, category_id, account_id, account_dest_id, amount, description, status, source, inserted_at, last_updated_at, confirmed_at)
		VALUES (0, $1, $2, $3, $4, NULL, $5::numeric, $6, 'Confirmed', 'Manual', NOW(), NOW(), NOW()) RETURNING id`

	// Cancel path: lock the row so concurrent cancel/update serialize.
	queryGetTransactionForUpdate = `
		SELECT id, type_id, account_id, account_dest_id, amount::text, dest_amount::text, status
		FROM transactions
		WHERE id = $1
		FOR UPDATE`

	queryMarkTransactionCancelled = `
		UPDATE transactions
		SET status = 'Cancelled', last_updated_at = NOW()
		WHERE id = $1 AND status <> 'Cancelled'`

	// Card reversal: the Expense (type 1) of this amount from the last 30 days.
	// Same merchant first, then the latest. Split Expenses cannot be cancelled, so skip them.
	queryFindReversalTarget = `
		SELECT t.id FROM transactions t
		WHERE t.account_id = $1 AND t.type_id = 1 AND t.status <> 'Cancelled'
		  AND t.amount = $2::numeric
		  AND t.trade_date::date BETWEEN $3::date - 30 AND $3::date
		  AND NOT EXISTS (SELECT 1 FROM receivable_entries e WHERE e.transaction_id = t.id)
		  AND NOT EXISTS (SELECT 1 FROM asset_entries x WHERE x.transaction_id = t.id)
		ORDER BY (LOWER(TRIM(t.description)) = LOWER(TRIM($4))) DESC NULLS LAST,
		         t.trade_date DESC, t.id DESC
		LIMIT 1`

    // Split path: runs while the row is locked by GetTransactionForUpdateTx.
	queryUpdateTransactionAmount = `
		UPDATE transactions
		SET amount = $2::numeric, last_updated_at = NOW()
		WHERE id = $1 AND status <> 'Cancelled'`

	// Asset path: Expense <-> Adjustment, same row lock as above.
	queryUpdateTransactionTypeAmount = `
		UPDATE transactions
		SET type_id = $2, amount = $3::numeric, account_dest_id = NULL, last_updated_at = NOW()
		WHERE id = $1 AND status <> 'Cancelled'`

	// Order email: describes the oldest Expense that still has the bank's merchant text.
	queryDescribeExpense = `
		UPDATE transactions
		SET description = $5, last_updated_at = NOW()
		WHERE id = (
			SELECT t.id FROM transactions t
			JOIN accounts a ON a.id = t.account_id
			WHERE a.owner_id = $1 AND t.type_id = 1 AND t.status <> 'Cancelled'
			  AND UPPER(TRIM(t.description)) = $2
			  AND t.amount = $3::numeric
			  AND t.trade_date BETWEEN $4::date AND $6::date
			ORDER BY t.trade_date, t.id
			LIMIT 1
			FOR UPDATE OF t)
		RETURNING id`
)