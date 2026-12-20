package transactions

import (
	"context" // ADD
	"database/sql"
	"fmt"
	"log"
	"math/big"
	"time"
)

type Repository struct {
	db *sql.DB
}

func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

// parseDestAmount reads a nullable dest_amount at the same 256-bit precision as balances.
func parseDestAmount(s sql.NullString) (*big.Float, error) {
	if !s.Valid {
		return nil, nil
	}
	amount, ok := new(big.Float).SetPrec(256).SetString(s.String)
	if !ok {
		return nil, fmt.Errorf("invalid numeric value for dest_amount: %s", s.String)
	}
	return amount, nil
}

//
// READ
//

func (r *Repository) GetAllTransactions(ctx context.Context, ownerID *int) ([]TransactionDTO, error) {

	// Enhancement:
	// QueryContext respects request timeout & cancellation
	rows, err := r.db.QueryContext(ctx, queryGetAllTransaction, ownerID)
	if err != nil {
		log.Printf("Error fetching transactions: %v", err)
		return nil, fmt.Errorf("could not retrieve transactions: %w", err)
	}
	defer rows.Close()

	var transactions []TransactionDTO
	for rows.Next() {
		var transaction TransactionDTO
		var amount []byte
		var accountDestID sql.NullInt64
		var accountDestName sql.NullString
		var destAmount sql.NullString

		if err := rows.Scan(
			&transaction.ID,
			&transaction.ParentID,
			&transaction.TradeDate,
			&transaction.Type.ID,
			&transaction.Category.ID,
			&transaction.Account.ID,
			&accountDestID,
			&amount,
			&transaction.Description,
			&transaction.Status,
			&transaction.Source,
			&transaction.InsertedAt,
			&transaction.LastUpdatedAt,
			&transaction.ConfirmedAt,
			&transaction.Category.Name,
			&transaction.Type.Name,
			&transaction.Account.Name,
			&accountDestName,
			&transaction.AssetName,
			&destAmount,
			&transaction.Currency,
			&transaction.DestCurrency,
		); err != nil {
			log.Printf("Error scanning row: %v", err)
			return nil, fmt.Errorf("could not scan row: %w", err)
		}

		if accountDestID.Valid {
			transaction.AccountDest = &Account{
				ID: int(accountDestID.Int64),
			}

			if accountDestName.Valid {
				transaction.AccountDest.Name = accountDestName.String
			}
		}

		transaction.Amount, _, err =
			new(big.Float).Parse(string(amount), 10)

		if err != nil {
			log.Printf("Error parsing amount: %v", err)
			return nil, fmt.Errorf("could not parse amount: %w", err)
		}

		if transaction.DestAmount, err = parseDestAmount(destAmount); err != nil {
			return nil, err
		}

		transactions = append(transactions, transaction)
	}

	if err := rows.Err(); err != nil {
		log.Printf("Error iterating rows: %v", err)
		return nil, fmt.Errorf("error iterating rows: %w", err)
	}

	return transactions, nil
}

func (r *Repository) GetTransactionByID(
	ctx context.Context, // ADD
	id int,
) (*Transaction, error) {

	var t Transaction
	var amount []byte
	var destAmount sql.NullString

	err := r.db.QueryRowContext(ctx, `
		SELECT
			id, parent_id, trade_date, type_id, category_id,
			account_id, account_dest_id, amount, description,
			status, source, inserted_at, last_updated_at, confirmed_at, dest_amount
		FROM transactions
		WHERE id = $1
	`, id).Scan(
		&t.ID,
		&t.ParentID,
		&t.TradeDate,
		&t.TypeID,
		&t.CategoryID,
		&t.AccountID,
		&t.AccountDestID,
		&amount,
		&t.Description,
		&t.Status,
		&t.Source,
		&t.InsertedAt,
		&t.LastUpdatedAt,
		&t.ConfirmedAt,
		&destAmount,
	)

	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("transaction with ID %d not found", id)
		}
		log.Printf("Error fetching transaction by ID: %v", err)
		return nil, fmt.Errorf("could not retrieve transaction: %w", err)
	}

	t.Amount, _, err =
		new(big.Float).Parse(string(amount), 10)
	if err != nil {
		log.Printf("Error parsing amount: %v", err)
		return nil, fmt.Errorf("could not parse amount: %w", err)
	}

	if t.DestAmount, err = parseDestAmount(destAmount); err != nil {
		return nil, err
	}

	return &t, nil
}

func (r *Repository) GetTransactionByIDDTO(
	ctx context.Context, // ADD
	id int,
) (*TransactionDTO, error) {

	var transaction TransactionDTO
	var amount []byte
	var accountDestID sql.NullInt64
	var accountDestName sql.NullString
	var destAmount sql.NullString

	err := r.db.QueryRowContext(ctx, queryGetTransactionByID, id).Scan(
		&transaction.ID,
		&transaction.ParentID,
		&transaction.TradeDate,
		&transaction.Type.ID,
		&transaction.Category.ID,
		&transaction.Account.ID,
		&accountDestID,
		&amount,
		&transaction.Description,
		&transaction.Status,
		&transaction.Source,
		&transaction.InsertedAt,
		&transaction.LastUpdatedAt,
		&transaction.ConfirmedAt,
		&transaction.Category.Name,
		&transaction.Type.Name,
		&transaction.Account.Name,
		&accountDestName,
		&destAmount,
		&transaction.Currency,
		&transaction.DestCurrency,
	)

	if accountDestID.Valid {
			transaction.AccountDest = &Account{
				ID: int(accountDestID.Int64),
			}

			if accountDestName.Valid {
				transaction.AccountDest.Name = accountDestName.String
			}
		}

	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("transaction with ID %d not found", id)
		}
		log.Printf("Error fetching transaction by ID: %v", err)
		return nil, fmt.Errorf("could not retrieve transaction: %w", err)
	}

	transaction.Amount, _, err =
		new(big.Float).Parse(string(amount), 10)
	if err != nil {
		log.Printf("Error parsing amount: %v", err)
		return nil, fmt.Errorf("could not parse amount: %w", err)
	}

	if transaction.DestAmount, err = parseDestAmount(destAmount); err != nil {
		return nil, err
	}

	return &transaction, nil
}

// FindReversalTarget returns the id of the matching Expense, or 0 when there is none.
// date is "YYYY-MM-DD".
func (r *Repository) FindReversalTarget(ctx context.Context, accountID int, amount, date, description string) (int, error) {
	var id int
	err := r.db.QueryRowContext(ctx, queryFindReversalTarget, accountID, amount, date, description).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("could not search reversed transaction: %w", err)
	}
	return id, nil
}

// DescribeExpense replaces the description of the matching Expense and returns its id,
// or 0 when there is none. Amount, status and balances are not touched.
func (r *Repository) DescribeExpense(ctx context.Context, ownerID int, merchant, amount, from, to, description string) (int, error) {
	var id int
	err := r.db.QueryRowContext(ctx, queryDescribeExpense, ownerID, merchant, amount, from, description, to).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("could not describe transaction: %w", err)
	}
	return id, nil
}

//
// CREATE (inside SQL transaction)
//
func (r *Repository) CreateTransaction(
	tx *sql.Tx,
	t Transaction,
) (Transaction, error) {

	log.Printf("%v", t)

	var transactionID int

	query := queryInsertTransactionAuto
	if t.Source == "Manual" {
		query = queryInsertTransactionManual
	}

	// Convert big.Float → string (DB-safe)
	amount := t.Amount.Text('f', 2)
	var destAmount *string
	if t.DestAmount != nil {
		s := t.DestAmount.Text('f', 2)
		destAmount = &s
	}

	err := tx.QueryRow(
		query,
		t.ParentID,
		t.TradeDate,
		t.TypeID,
		t.CategoryID,
		t.AccountID,
		t.AccountDestID,
		amount,
		t.Description,
		t.Status,
		t.Source,
		destAmount,
	).Scan(&transactionID)

	if err != nil {
		log.Printf("Error inserting transaction: %v", err)
		return Transaction{}, fmt.Errorf("could not insert transaction: %w", err)
	}

	t.ID = transactionID
	return t, nil
}

//
// UPDATE
//

func (r *Repository) UpdateTransaction(
	ctx context.Context, // ADD
	id int,
	dto UpdateTransactionDBDTO,
) (Transaction, error) {

	query := `
		UPDATE transactions
		SET
			trade_date      = COALESCE($1, trade_date),
			type_id         = COALESCE($2, type_id),
			category_id     = COALESCE($3, category_id),
			account_id      = COALESCE($4, account_id),
			account_dest_id = COALESCE($5, account_dest_id),
			amount          = COALESCE($6, amount),
			description     = COALESCE($7, description),
			status          = COALESCE($8, status),
			last_updated_at = NOW()
		WHERE id = $9
		RETURNING *;
	`

	var t Transaction

	err := r.db.QueryRowContext(
		ctx,
		query,
		dto.TradeDate,
		dto.Amount,
		dto.Description,
		dto.CategoryID,
		dto.AccountID,
		dto.AccountDestID,
		dto.Status,
		id,
	).Scan(
		&t.ID,
		&t.ParentID,
		&t.TradeDate,
		&t.TypeID,
		&t.CategoryID,
		&t.AccountID,
		&t.AccountDestID,
		&t.Amount,
		&t.Description,
		&t.Status,
		&t.Source,
		&t.InsertedAt,
		&t.LastUpdatedAt,
		&t.ConfirmedAt,
	)

	if err != nil {
		if err == sql.ErrNoRows {
			return Transaction{}, fmt.Errorf("transaction not found")
		}
		log.Printf("update transaction failed by ID: %v", err)
		return Transaction{}, fmt.Errorf("update transaction failed: %w", err)
	}
	return t, nil
}

func (r *Repository) UpdateTransactionTx(
	ctx context.Context,
	tx *sql.Tx,
	id int,
	dto UpdateTransactionDBDTO,
) (Transaction, error) {

	query := `
		UPDATE transactions
		SET
			trade_date      = COALESCE($1, trade_date),
			type_id         = COALESCE($2, type_id),
			category_id     = COALESCE($3, category_id),
			account_id      = COALESCE($4, account_id),
			account_dest_id =
							CASE
								WHEN $6 = true THEN NULL
								ELSE COALESCE($5, account_dest_id)
							END,
			amount          = COALESCE($7::numeric, amount), 
			description     = COALESCE($8, description),
			status          = COALESCE($9, status),
			last_updated_at = NOW()
		WHERE id = $10
		  AND status <> 'Cancelled'
		RETURNING id, parent_id, trade_date, type_id, category_id,
			account_id, account_dest_id, amount, description,
			status, source, inserted_at, last_updated_at, confirmed_at, dest_amount;
	`

	var t Transaction
	var amountStr string
	var destAmount sql.NullString

	var amountArg *string 
	if dto.Amount != nil { 
		s := dto.Amount.Text('f', 2) 
		amountArg = &s
	} 

	err := tx.QueryRowContext(
		ctx,
		query,
		dto.TradeDate,
		dto.TypeID,
		dto.CategoryID,
		dto.AccountID,
		dto.AccountDestID,
		dto.ClearAccountDest,
		amountArg, 
		dto.Description,
		dto.Status,
		id,
	).Scan(
		&t.ID,
		&t.ParentID,
		&t.TradeDate,
		&t.TypeID,
		&t.CategoryID,
		&t.AccountID,
		&t.AccountDestID,
		&amountStr,
		&t.Description,
		&t.Status,
		&t.Source,
		&t.InsertedAt,
		&t.LastUpdatedAt,
		&t.ConfirmedAt,
		&destAmount,
	)

	if err != nil {
		if err == sql.ErrNoRows {
			return Transaction{}, fmt.Errorf("transaction not found or already cancelled")
		}
		log.Printf("update transaction failed by ID: %v", err)
		return Transaction{}, fmt.Errorf("update transaction failed: %w", err)
	}

	amount := new(big.Float)
	_, ok := amount.SetString(amountStr)
	if !ok {
		return Transaction{}, fmt.Errorf("invalid numeric value for amount: %s", amountStr)
	}

	t.Amount = amount
	if t.DestAmount, err = parseDestAmount(destAmount); err != nil {
		return Transaction{}, err
	}

	return t, nil
}

//
// CANCEL (soft delete)
//

// GetTransactionForUpdateTx reads the fields needed to reverse a transaction
// and locks the row until the SQL transaction ends.
func (r *Repository) GetTransactionForUpdateTx(
	ctx context.Context,
	tx *sql.Tx,
	id int,
) (*Transaction, error) {

	var t Transaction
	var amountStr string
	var destAmount sql.NullString

	err := tx.QueryRowContext(ctx, queryGetTransactionForUpdate, id).Scan(
		&t.ID,
		&t.TypeID,
		&t.AccountID,
		&t.AccountDestID,
		&amountStr,
		&destAmount,
		&t.Status,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("%w: id %d", ErrTransactionNotFound, id)
		}
		log.Printf("Error locking transaction for cancel: %v", err)
		return nil, fmt.Errorf("could not retrieve transaction: %w", err)
	}

	// 256-bit precision, same as the accounts repository.
	amount, ok := new(big.Float).SetPrec(256).SetString(amountStr)
	if !ok {
		return nil, fmt.Errorf("invalid numeric value for amount: %s", amountStr)
	}
	t.Amount = amount
	if t.DestAmount, err = parseDestAmount(destAmount); err != nil {
		return nil, err
	}

	return &t, nil
}

// MarkCancelledTx sets the status to Cancelled. It fails if the row is
// missing or already cancelled, so a balance can never be reversed twice.
func (r *Repository) MarkCancelledTx(
	ctx context.Context,
	tx *sql.Tx,
	id int,
) error {

	res, err := tx.ExecContext(ctx, queryMarkTransactionCancelled, id)
	if err != nil {
		log.Printf("Error cancelling transaction: %v", err)
		return fmt.Errorf("could not cancel transaction: %w", err)
	}

	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("could not confirm cancel: %w", err)
	}
	if n != 1 {
		return ErrAlreadyCancelled
	}
	return nil
}

// SetAmountTx sets the amount of a non-cancelled transaction. The caller holds the row lock.
func (r *Repository) SetAmountTx(ctx context.Context, tx *sql.Tx, id int, amount string) error {
	res, err := tx.ExecContext(ctx, queryUpdateTransactionAmount, id, amount)
	if err != nil {
		log.Printf("Error updating transaction amount: %v", err)
		return fmt.Errorf("could not update amount: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("could not confirm amount update: %w", err)
	}
	if n != 1 {
		return ErrTransactionCancelled
	}
	return nil
}

// SetTypeAndAmountTx changes the type and signed amount and clears the destination account.
func (r *Repository) SetTypeAndAmountTx(ctx context.Context, tx *sql.Tx, id, typeID int, amount string) error {
	res, err := tx.ExecContext(ctx, queryUpdateTransactionTypeAmount, id, typeID, amount)
	if err != nil {
		return fmt.Errorf("could not update type and amount: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("could not confirm type update: %w", err)
	}
	if n != 1 {
		return ErrTransactionCancelled
	}
	return nil
}

// CategorizeUnknown applies all changes and logs them as one rule run, in a single
// database transaction. It returns the run ID (0 when nothing changed) and how many
// rows changed. Balances, amounts and status are not touched.
func (r *Repository) CategorizeUnknown(ctx context.Context, ownerID *int, changes []CategoryChange) (int, int, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()

	runID, updated := 0, 0
	for _, c := range changes {
		res, err := tx.ExecContext(ctx, queryCategorizeUnknown, c.TransactionID, c.CategoryID)
		if err != nil {
			return 0, 0, fmt.Errorf("could not categorize transaction %d: %w", c.TransactionID, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, 0, err
		}
		if n == 0 {
			continue // no longer an Unknown Expense
		}
		if runID == 0 {
			if err := tx.QueryRowContext(ctx, queryInsertRuleRun, ownerID).Scan(&runID); err != nil {
				return 0, 0, fmt.Errorf("could not log rule run: %w", err)
			}
		}
		if _, err := tx.ExecContext(ctx, queryInsertRuleRunItem, runID, c.TransactionID); err != nil {
			return 0, 0, fmt.Errorf("could not log transaction %d: %w", c.TransactionID, err)
		}
		updated++
	}
	if runID != 0 {
		if _, err := tx.ExecContext(ctx, queryFinishRuleRun, runID, updated); err != nil {
			return 0, 0, fmt.Errorf("could not log rule run: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	return runID, updated, nil
}

func (r *Repository) GetCategoryAggregatesByType(
	ctx context.Context,
	startDate time.Time,
	endDate time.Time,
	typeName string,
	ownerID *int,
) ([]CategoryAggregate, error) {

	query := `
		SELECT
			c.name AS category_name,
			COALESCE(SUM(t.amount), 0) AS total_amount
		FROM transactions t
		JOIN categories c ON t.category_id = c.id
		JOIN transaction_types tt ON t.type_id = tt.id
		JOIN accounts a ON t.account_id = a.id
		WHERE t.trade_date BETWEEN $1 AND $2
		  AND tt.name = $3
		  AND t.status <> 'Cancelled'
		  AND a.currency = 'IDR'
		  AND ($4::int IS NULL OR a.owner_id = $4)
		GROUP BY c.name
		ORDER BY total_amount DESC;
	`

	rows, err := r.db.QueryContext(ctx, query, startDate, endDate, typeName, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []CategoryAggregate

	for rows.Next() {
		var categoryName string
		var totalStr string

		if err := rows.Scan(&categoryName, &totalStr); err != nil {
			return nil, err
		}

		totalFloat, _, err := big.ParseFloat(totalStr, 10, 128, big.ToNearestEven)
		if err != nil {
			return nil, err
		}

		results = append(results, CategoryAggregate{
			CategoryName: categoryName,
			TotalAmount:  totalFloat,
		})
	}

	return results, nil
}

func (r *Repository) InsertAdjustmentTx(
	tx *sql.Tx,
	accountID, typeID, categoryID int,
	amount, description string,
	tradeDate time.Time,
) (int, error) {
	var id int
	err := tx.QueryRow(queryInsertTransactionAdjustment,
		tradeDate, typeID, categoryID, accountID, amount, description,
	).Scan(&id)
	if err != nil {
		log.Printf("Error inserting adjustment: %v", err)
		return 0, fmt.Errorf("could not insert adjustment: %w", err)
	}
	return id, nil
}