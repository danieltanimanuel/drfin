package transactions

import (
	"context"
	"database/sql"
	"drfin/app/accounts"
	"drfin/app/assets"
	"drfin/app/categories"
	"drfin/app/receivables"
	"drfin/app/shared/logdr"
	"drfin/app/transactiontypes"
	"fmt"
	"log"
	"math/big"
	"sort"
	"strings"
	"time"
)

type Service struct {
	Repository          *Repository
	AccountRepo         *accounts.Repository
	TransactionTypeRepo *transactiontypes.Repository
	CategoryRepo        *categories.Repository
	ReceivableRepo      *receivables.Repository
	AssetRepo           *assets.Repository
}

const (
	adjustmentTypeName     = "Adjustment"
	adjustmentCategoryName = "Unknown"
	maxAdjustmentNoteLen   = 500
)

func NewService(repository *Repository, accountRepo *accounts.Repository, transactionTypeRepo *transactiontypes.Repository, categoryRepo *categories.Repository, receivableRepo *receivables.Repository, assetRepo *assets.Repository) *Service {
	return &Service{
		Repository:          repository,
		AccountRepo:         accountRepo,
		TransactionTypeRepo: transactionTypeRepo,
		CategoryRepo:        categoryRepo,
		ReceivableRepo:      receivableRepo,
		AssetRepo:           assetRepo,
	}
}

func (s *Service) GetAllTransactions(ctx context.Context, ownerID *int) ([]DailyTransactionsDTO, error) {

	transactions, err := s.Repository.GetAllTransactions(ctx, ownerID)
	if err != nil {
		log.Printf("Error getting all transactions: %v", err)
		return nil, fmt.Errorf("could not fetch transactions: %w", err)
	}

	dailyMap := make(map[string]*DailyTransactionsDTO)

	for _, tx := range transactions {
		dayKey := tx.TradeDate.Format("2006-01-02")
		if _, ok := dailyMap[dayKey]; !ok {
			dailyMap[dayKey] = &DailyTransactionsDTO{
				Date: tx.TradeDate,
			}
		}
		if dailyMap[dayKey].IncomeTotal == nil {
			dailyMap[dayKey].IncomeTotal = big.NewFloat(0)
		}
		if dailyMap[dayKey].ExpenseTotal == nil {
			dailyMap[dayKey].ExpenseTotal = big.NewFloat(0)
		}
		// Cancelled rows stay in the list but never count in the totals.
		// Foreign amounts are not rupiah, so they are left out too.
		if tx.Status != StatusCancelled && tx.Currency == accounts.CurrencyIDR {
			switch tx.Type.Name {
			case "Income":
				dailyMap[dayKey].IncomeTotal =
					new(big.Float).Add(dailyMap[dayKey].IncomeTotal, tx.Amount)
			case "Expense":
				dailyMap[dayKey].ExpenseTotal =
					new(big.Float).Add(dailyMap[dayKey].ExpenseTotal, tx.Amount)
			}
		}
		dailyMap[dayKey].Transactions =
			append(dailyMap[dayKey].Transactions, tx)
	}

	// convert map → slice
	var grouped []DailyTransactionsDTO
	for _, v := range dailyMap {
		grouped = append(grouped, *v)
	}

	// sort by date desc
	sort.Slice(grouped, func(i, j int) bool {
		return grouped[i].Date.After(grouped[j].Date)
	})

	return grouped, nil
}

func (s *Service) GetTransactionByID(ctx context.Context, id int) (*Transaction, error) {

	transaction, err := s.Repository.GetTransactionByID(ctx, id)
	if err != nil {
		log.Printf("Error getting transaction by ID: %v", err)
		return nil, fmt.Errorf("could not fetch transaction with ID %d: %v", id, err)
	}

	return transaction, nil
}

func (s *Service) GetTransactionByIDDTO(ctx context.Context, id int) (*TransactionDTO, error) {

	transaction, err := s.Repository.GetTransactionByIDDTO(ctx, id)
	if err != nil {
		log.Printf("Error getting transaction by ID: %v", err)
		return nil, fmt.Errorf("could not fetch transaction with ID %d: %v", id, err)
	}

	return transaction, nil
}

// CategoryChange sets the category of one Unknown Expense.
type CategoryChange struct {
	TransactionID int `json:"id"`
	CategoryID    int `json:"category_id"`
}

func (s *Service) CategorizeUnknown(ctx context.Context, ownerID *int, changes []CategoryChange) (int, int, error) {
	return s.Repository.CategorizeUnknown(ctx, ownerID, changes)
}

func (s *Service) GetExpenseCategoryAggregates(
	ctx context.Context,
	startDate time.Time,
	endDate time.Time,
	ownerID *int,
) ([]CategoryAggregate, error) {

	return s.Repository.GetCategoryAggregatesByType(
		ctx,
		startDate,
		endDate,
		"Expense",
		ownerID,
	)
}

func (s *Service) GetIncomeCategoryAggregates(
	ctx context.Context,
	startDate time.Time,
	endDate time.Time,
	ownerID *int,
) ([]CategoryAggregate, error) {

	return s.Repository.GetCategoryAggregatesByType(
		ctx,
		startDate,
		endDate,
		"Income",
		ownerID,
	)
}

func (s *Service) CreateTransaction(ctx context.Context, t CreateTransactionDTO) (Transaction, error) {

	if t.OwnerID <= 0 {
		return Transaction{}, fmt.Errorf("owner is required")
	}

	// Begin SQL transaction WITH context
	tx, err := s.Repository.db.BeginTx(ctx, nil)
	if err != nil {
		return Transaction{}, fmt.Errorf("failed to start transaction: %w", err)
	}

	// Use a local variable for error tracking
	var txErr error
	// Ensure rollback if anything fails
	defer func() {
		if txErr != nil {
			log.Printf("Rolling back transaction due to error: %v", txErr)
			tx.Rollback()
		}
	}()

	// Inquiry necessary ID (type, account, category)
	transactiontype, txErr := s.TransactionTypeRepo.GetTransactionTypeByName(t.Type)
	if txErr != nil {
		return Transaction{}, fmt.Errorf("could not inquiry transaction types due to error : %v", txErr)
	}
	categoryName := t.Category
	if transactiontype.Name == adjustmentTypeName { // category_id is NOT NULL: placeholder, never shown
		categoryName = adjustmentCategoryName
	}
	category, txErr := s.CategoryRepo.GetCategoryByName(categoryName)
	if txErr != nil {
		return Transaction{}, fmt.Errorf("could not inquiry category due to error : %v", txErr)
	}
	account, txErr := s.AccountRepo.GetAccountByName(t.Account, t.OwnerID)
	if txErr != nil {
		return Transaction{}, fmt.Errorf("could not inquiry account due to error : %v", txErr)
	}

	isAdjustment := transactiontype.Name == adjustmentTypeName // UPDATED
	if isAdjustment && (t.Amount == nil || t.Amount.Sign() == 0) { // UPDATED
		txErr = fmt.Errorf("adjustment amount must not be zero") // UPDATED
		return Transaction{}, txErr // UPDATED
	} // UPDATED

	var accountDestID *int
	accountDestID = nil
	if transactiontype.ID != 1 && transactiontype.ID != 2 && !isAdjustment { // not Expense
		destOwnerID := t.OwnerID 
		if t.AccountDestOwnerID > 0 { 
			destOwnerID = t.AccountDestOwnerID 
		} 
		accountDest, txErr := s.AccountRepo.GetAccountByName(t.AccountDest, destOwnerID)
		if txErr != nil {
			return Transaction{}, fmt.Errorf("could not inquiry account due to error : %v", txErr)
		}
		accountDestID = &accountDest.ID
	}
	// Status to "Waiting" if coming from email, else "Confirmed"
	status := "Waiting"
	if t.Source != "Email" {
		status = "Confirmed"
	}

	input := Transaction{
		TradeDate:     t.TradeDate,
		TypeID:        transactiontype.ID,
		CategoryID:    category.ID,
		AccountID:     account.ID,
		AccountDestID: accountDestID,
		Amount:        t.Amount,
		DestAmount:    t.DestAmount,
		Description:   t.Description,
		Status:        status,
		Source:        t.Source,
	}

	if txErr = s.checkCurrencies(tx, input); txErr != nil {
		return Transaction{}, txErr
	}

	// ---- Persist transaction ----

	created, txErr := s.Repository.CreateTransaction(tx, input)
	if txErr != nil {
		return Transaction{}, fmt.Errorf("could not create transaction: %w", txErr)
	}

	// ---- Apply balance (single source of truth) ----

	if isAdjustment { // UPDATED: signed delta on the source account only
		txErr = s.AccountRepo.AddAccountBalance(tx, created.AccountID, created.Amount) // UPDATED
	} else { // UPDATED
		txErr = s.applyBalance(tx, created)
	} // UPDATED
	if txErr != nil {
		return Transaction{}, txErr
	}

	// ---- Commit ----

	txErr = tx.Commit()
	if txErr != nil {
		return Transaction{}, fmt.Errorf("failed to commit transaction: %w", txErr)
	}

	return created, nil
}

func affectsBalance(dto UpdateTransactionDBDTO) bool {
	return dto.Amount != nil ||
		dto.AccountID != nil ||
		dto.AccountDestID != nil ||
		dto.TypeID != nil
}

// receivedAmount is what the destination of a Transfer gets: DestAmount between
// currencies, otherwise the same amount that left the source.
func receivedAmount(t Transaction) *big.Float {
	if t.DestAmount != nil {
		return t.DestAmount
	}
	return t.Amount
}

// checkCurrencies keeps currencies from mixing: a transfer needs DestAmount exactly when its
// accounts differ in currency. A foreign Expense is allowed but left out of the rupiah totals;
// Income is IDR only.
func (s *Service) checkCurrencies(tx *sql.Tx, t Transaction) error {
	currency, err := s.AccountRepo.GetCurrency(tx, t.AccountID)
	if err != nil {
		return err
	}
	if t.AccountDestID == nil {
		if t.DestAmount != nil {
			return fmt.Errorf("%w: only a transfer can have a destination amount", ErrInvalidEdit)
		}
		if t.TypeID == 2 && currency != accounts.CurrencyIDR {
			return fmt.Errorf("%w: Income is not supported on a %s account", ErrInvalidEdit, currency)
		}
		return nil
	}

	destCurrency, err := s.AccountRepo.GetCurrency(tx, *t.AccountDestID)
	if err != nil {
		return err
	}
	if currency == destCurrency {
		if t.DestAmount != nil {
			return fmt.Errorf("%w: both accounts are in %s, so no destination amount is allowed", ErrInvalidEdit, currency)
		}
		return nil
	}
	if t.DestAmount == nil || t.DestAmount.Sign() <= 0 {
		return fmt.Errorf("%w: a transfer from %s to %s needs the received %s amount", ErrInvalidEdit, currency, destCurrency, destCurrency)
	}
	return nil
}

// requireIDR refuses a transaction on a foreign account: receivables and assets are in rupiah.
func (s *Service) requireIDR(tx *sql.Tx, accountID int) error {
	currency, err := s.AccountRepo.GetCurrency(tx, accountID)
	if err != nil {
		return err
	}
	if currency != accounts.CurrencyIDR {
		return fmt.Errorf("%w: not supported for a %s transaction", ErrInvalidEdit, currency)
	}
	return nil
}

func (s *Service) reverseBalance(
	tx *sql.Tx,
	t Transaction,
) error {

	switch t.TypeID {
	case 1: // Expense
		return s.AccountRepo.AddAccountBalance(
			tx,
			t.AccountID,
			t.Amount,
		)

	case 2: // Income
		return s.AccountRepo.SubstractAccountBalance(
			tx,
			t.AccountID,
			t.Amount,
		)

	case 3: // Transfer
		if err := s.AccountRepo.AddAccountBalance(
			tx,
			t.AccountID,
			t.Amount,
		); err != nil {
			return err
		}
		return s.AccountRepo.SubstractAccountBalance(
			tx,
			*t.AccountDestID,
			receivedAmount(t),
		)
		
	default:
		return fmt.Errorf("unknown transaction type: %d", t.TypeID)
	}
	
}

func (s *Service) applyBalance(
	tx *sql.Tx,
	t Transaction,
) error {

	switch t.TypeID {
	case 1: // Expense
		return s.AccountRepo.SubstractAccountBalance(
			tx,
			t.AccountID,
			t.Amount,
		)

	case 2: // Income
		return s.AccountRepo.AddAccountBalance(
			tx,
			t.AccountID,
			t.Amount,
		)

	default: // Transfer
		if err := s.AccountRepo.SubstractAccountBalance(
			tx,
			t.AccountID,
			t.Amount,
		); err != nil {
			return err
		}
		return s.AccountRepo.AddAccountBalance(
			tx,
			*t.AccountDestID,
			receivedAmount(t),
		)
	}
}

func (s *Service) UpdateTransaction(ctx context.Context, id int, dto UpdateTransactionDTO) (Transaction, error) {
	tx, err := s.Repository.db.BeginTx(ctx, nil)
	if err != nil {
		return Transaction{}, err
	}

	var txErr error
	defer func() {
		if txErr != nil {
			tx.Rollback()
		}
	}()

	// 1️⃣ Load existing transaction
	oldTx, txErr := s.Repository.GetTransactionByID(ctx, id)
	if txErr != nil {
		return Transaction{}, txErr
	}

	// Cancelled rows are read-only; cancelling goes through CancelTransaction only.
	if oldTx.Status == StatusCancelled {
		txErr = ErrTransactionCancelled
		return Transaction{}, txErr
	}
	if dto.Status != nil &&
		strings.EqualFold(strings.TrimSpace(*dto.Status), StatusCancelled) {
		txErr = fmt.Errorf("use cancel to cancel a transaction")
		return Transaction{}, txErr
	}
	
	ownerID, err := s.AccountRepo.GetOwnerID(oldTx.AccountID)
	if err != nil {
		txErr = err
		return Transaction{}, txErr
	}

	adjType, err := s.TransactionTypeRepo.GetTransactionTypeByName(adjustmentTypeName) // UPDATED
	if err != nil { // UPDATED
		txErr = err // UPDATED
		return Transaction{}, txErr // UPDATED
	} // UPDATED
	isAdjustment := oldTx.TypeID == adjType.ID // UPDATED
	toAdjustment := false                      // an Expense or Income becoming an Adjustment

	// 2️⃣ Resolve DTO → DB DTO (labels → IDs)
	dbDTO := UpdateTransactionDBDTO{}

	if dto.Amount != nil {
		// UPDATED: Adjustment is a signed, non-zero delta; every other type must be positive
		if dto.Amount.Sign() == 0 || (!isAdjustment && dto.Amount.Sign() < 0) { // UPDATED
			txErr = fmt.Errorf("%w: amount must be positive (an Adjustment may be negative, but not zero)", ErrInvalidEdit) // UPDATED
			return Transaction{}, txErr // UPDATED
		} // UPDATED
		dbDTO.Amount = dto.Amount
	}

	if dto.Type != nil {
		tt, err := s.TransactionTypeRepo.GetTransactionTypeByName(*dto.Type)
		if err != nil {
			return Transaction{}, err
		}
		if isAdjustment && tt.ID != adjType.ID {
			txErr = fmt.Errorf("%w: cannot change an Adjustment to another type; cancel it and create a new transaction", ErrInvalidEdit)
			return Transaction{}, txErr
		}
		// Expense and Income can become an Adjustment: a signed delta with the same balance effect.
		if !isAdjustment && tt.ID == adjType.ID {
			if oldTx.TypeID != 1 && oldTx.TypeID != 2 {
				txErr = fmt.Errorf("%w: only an Expense or Income can be changed to Adjustment", ErrInvalidEdit)
				return Transaction{}, txErr
			}
			toAdjustment = true
			if oldTx.TypeID == 1 { // Expense: money out, so the delta is negative
				amount := oldTx.Amount
				if dto.Amount != nil {
					amount = dto.Amount
				}
				dbDTO.Amount = new(big.Float).Neg(amount)
			}
		}
		dbDTO.TypeID = &tt.ID

		// Any non-transfer transaction cannot have destination.
		if tt.ID != 3 {
			dbDTO.ClearAccountDest = true
		}
	}

	if dto.Account != nil {
		acc, err := s.AccountRepo.GetAccountByName(*dto.Account, ownerID)
		if err != nil {
			return Transaction{}, err
		}
		dbDTO.AccountID = &acc.ID
	}

	if dto.NewReceivable != nil {

		if dto.Type == nil {
			return Transaction{}, fmt.Errorf(
				"transaction type is required when creating a receivable",
			)
		}

		if *dto.Type != "Transfer" {
			return Transaction{}, fmt.Errorf(
				"receivable destination can only be used for Transfer",
			)
		}

		accountName := strings.TrimSpace(*dto.NewReceivable)

		if accountName == "" {
			return Transaction{}, fmt.Errorf(
				"receivable account name cannot be empty",
			)
		}

		account, err := s.AccountRepo.CreateReceivableAccount(
			tx,
			accountName,
			ownerID,
		)
		if err != nil {
			return Transaction{}, err
		}

		dbDTO.AccountDestID = &account.ID
	}

	if dto.AccountDest != nil && *dto.AccountDest != "" {
		// An unchanged name keeps the current destination: it can belong to another owner, and
		// the source owner can have an account with the same name (for example a Pocket Valas).
		current, err := s.Repository.GetTransactionByIDDTO(ctx, id)
		if err != nil {
			txErr = err
			return Transaction{}, txErr
		}
		if oldTx.AccountDestID != nil && current.AccountDest != nil && current.AccountDest.Name == *dto.AccountDest {
			dbDTO.AccountDestID = oldTx.AccountDestID
		} else {
			acc, err := s.AccountRepo.GetAccountByName(*dto.AccountDest, ownerID)
			if err != nil {
				txErr = err
				return Transaction{}, txErr
			}
			dbDTO.AccountDestID = &acc.ID
		}
	}

	// The amount is in the account's currency, so it cannot move to an account in another one.
	if dbDTO.AccountID != nil && *dbDTO.AccountID != oldTx.AccountID {
		oldCurrency, err := s.AccountRepo.GetCurrency(tx, oldTx.AccountID)
		if err != nil {
			txErr = err
			return Transaction{}, txErr
		}
		newCurrency, err := s.AccountRepo.GetCurrency(tx, *dbDTO.AccountID)
		if err != nil {
			txErr = err
			return Transaction{}, txErr
		}
		if oldCurrency != newCurrency {
			txErr = fmt.Errorf("%w: cannot move a %s transaction to a %s account", ErrInvalidEdit, oldCurrency, newCurrency)
			return Transaction{}, txErr
		}
	}

	if dto.Category != nil && !isAdjustment {
		cat, err := s.CategoryRepo.GetCategoryByName(*dto.Category)
		if err != nil {
			txErr = err
			return Transaction{}, txErr
		}
		dbDTO.CategoryID = &cat.ID
	}

	dbDTO.Description = dto.Description
	dbDTO.Status = dto.Status
	dbDTO.TradeDate = dto.TradeDate

	// A transaction linked to a receivable keeps its amount, account and type: changing them
	// would break the balance reversal that the split or repayment relies on.
	linked, err := s.ReceivableRepo.HasEntryForTransactionTx(ctx, tx, id)
	if err != nil {
		txErr = err
		return Transaction{}, txErr
	}
	if linked &&
		((dbDTO.Amount != nil && dbDTO.Amount.Text('f', 2) != oldTx.Amount.Text('f', 2)) ||
			(dbDTO.AccountID != nil && *dbDTO.AccountID != oldTx.AccountID) ||
			(dbDTO.TypeID != nil && *dbDTO.TypeID != oldTx.TypeID)) {
		txErr = fmt.Errorf("%w: undo the split before changing its amount, account or type", ErrHasReceivable)
		return Transaction{}, txErr
	}

	// Same rule for a transaction moved to an asset: the asset entry holds part of its amount.
	hasAsset, err := s.AssetRepo.HasEntryForTransactionTx(ctx, tx, id)
	if err != nil {
		txErr = err
		return Transaction{}, txErr
	}
	if hasAsset &&
		((dbDTO.Amount != nil && dbDTO.Amount.Text('f', 2) != oldTx.Amount.Text('f', 2)) ||
			(dbDTO.AccountID != nil && *dbDTO.AccountID != oldTx.AccountID) ||
			(dbDTO.TypeID != nil && *dbDTO.TypeID != oldTx.TypeID)) {
		txErr = fmt.Errorf("%w: undo it from the asset before changing its amount, account or type", ErrHasAsset)
		return Transaction{}, txErr
	}

	// A transfer between currencies holds two amounts fixed by the bank's exchange rate.
	if oldTx.DestAmount != nil &&
		((dbDTO.Amount != nil && dbDTO.Amount.Text('f', 2) != oldTx.Amount.Text('f', 2)) ||
			(dbDTO.AccountID != nil && *dbDTO.AccountID != oldTx.AccountID) ||
			(dbDTO.AccountDestID != nil && (oldTx.AccountDestID == nil || *dbDTO.AccountDestID != *oldTx.AccountDestID)) ||
			(dbDTO.TypeID != nil && *dbDTO.TypeID != oldTx.TypeID)) {
		txErr = fmt.Errorf("%w: a transfer between currencies keeps its amount, accounts and type; cancel it instead", ErrInvalidEdit)
		return Transaction{}, txErr
	}

	logdr.Info("DBDTO Category", "ID", dbDTO.CategoryID)

	// 3️⃣ Update transaction row
	updatedTx, txErr :=
		s.Repository.UpdateTransactionTx(ctx, tx, id, dbDTO)
	if txErr != nil {
		return Transaction{}, txErr
	}

	// 4️⃣ Determine if balance is affected
	balanceAffected :=
		oldTx.Amount.Cmp(updatedTx.Amount) != 0 ||
			oldTx.TypeID != updatedTx.TypeID ||
			oldTx.AccountID != updatedTx.AccountID ||
			(oldTx.AccountDestID != nil && updatedTx.AccountDestID != nil &&
				*oldTx.AccountDestID != *updatedTx.AccountDestID) ||
			(oldTx.AccountDestID == nil && updatedTx.AccountDestID != nil) ||
			(oldTx.AccountDestID != nil && updatedTx.AccountDestID == nil)

	if balanceAffected {

		// Disallow same source & destination for transfer
		if updatedTx.TypeID == 3 &&
			updatedTx.AccountDestID != nil &&
			updatedTx.AccountID == *updatedTx.AccountDestID {

			txErr = fmt.Errorf("source and destination account must differ")
			return Transaction{}, txErr
		}

		if updatedTx.TypeID == 3 && updatedTx.AccountDestID == nil {
			txErr = fmt.Errorf("transfer requires a destination account")
			return Transaction{}, txErr
		}	

		if updatedTx.TypeID != 3 && updatedTx.AccountDestID != nil {
			txErr = fmt.Errorf("only transfer transactions can have a destination account")
			return Transaction{}, txErr
		}

		if txErr = s.checkCurrencies(tx, updatedTx); txErr != nil {
			return Transaction{}, txErr
		}

		// Reverse old balance
		if isAdjustment { // UPDATED
			txErr = s.AccountRepo.SubstractAccountBalance(tx, oldTx.AccountID, oldTx.Amount) // UPDATED
		} else { // UPDATED
			txErr = s.reverseBalance(tx, *oldTx)
		} // UPDATED
		if txErr != nil {
			return Transaction{}, txErr
		}

		// Apply new balance
		if isAdjustment || toAdjustment {
			txErr = s.AccountRepo.AddAccountBalance(tx, updatedTx.AccountID, updatedTx.Amount) // UPDATED
		} else { // UPDATED
			txErr = s.applyBalance(tx, updatedTx)
		} // UPDATED
		if txErr != nil {
			return Transaction{}, txErr
		}
	}

	// 5️⃣ Commit
	txErr = tx.Commit()
	if txErr != nil {
		return Transaction{}, txErr
	}

	return updatedTx, nil
}

// FindReversalTarget returns the id of the Expense a card reversal refers to, or 0 when none.
func (s *Service) FindReversalTarget(ctx context.Context, ownerID int, accountName string, amount *big.Float, reversalDate time.Time, description string) (int, error) {
	account, err := s.AccountRepo.GetAccountByName(accountName, ownerID)
	if err != nil {
		return 0, err
	}
	return s.Repository.FindReversalTarget(ctx, account.ID, amount.Text('f', 2), reversalDate.Format("2006-01-02"), description)
}

// DescribeExpense sets the description of the owner's Expense with this merchant text (upper case),
// exact amount and a trade date from `from` to `to` (both included; the oldest wins).
// It returns 0 when nothing matches.
func (s *Service) DescribeExpense(ctx context.Context, ownerID int, merchant, amount string, from, to time.Time, description string) (int, error) {
	return s.Repository.DescribeExpense(ctx, ownerID, merchant, amount, from.Format("2006-01-02"), to.Format("2006-01-02"), description)
}

// CancelTransaction soft-deletes a transaction: it reverses the balance effect
// and sets the status to Cancelled, all in one SQL transaction. A cancelled
// transaction cannot be cancelled again, edited, or restored.
func (s *Service) CancelTransaction(ctx context.Context, id int) error {
	tx, err := s.Repository.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to start transaction: %w", err)
	}
	defer tx.Rollback() // no-op after a successful Commit

	// Lock the row first so a concurrent cancel/update waits and then sees the latest state.
	t, err := s.Repository.GetTransactionForUpdateTx(ctx, tx, id)
	if err != nil {
		return err
	}
	if t.Status == StatusCancelled {
		return ErrAlreadyCancelled
	}

	linked, err := s.ReceivableRepo.HasEntryForTransactionTx(ctx, tx, id)
	if err != nil {
		return err
	}
	if linked {
		return fmt.Errorf("%w: a split Expense must be undone first, and a repayment cannot be cancelled", ErrHasReceivable)
	}

	hasAsset, err := s.AssetRepo.HasEntryForTransactionTx(ctx, tx, id)
	if err != nil {
		return err
	}
	if hasAsset {
		return fmt.Errorf("%w: undo it from the asset first", ErrHasAsset)
	}

	if err := s.reverseBalanceForCancel(tx, *t); err != nil {
		return err
	}
	if err := s.Repository.MarkCancelledTx(ctx, tx, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit cancel: %w", err)
	}
	return nil
}

// reverseBalanceForCancel undoes the balance effect of t.
// Expense, Income and Transfer reuse reverseBalance (unchanged, shared with update).
// Adjustment is handled here only, because reverseBalance/applyBalance must not learn it.
// Any other type is rejected without touching balances.
func (s *Service) reverseBalanceForCancel(tx *sql.Tx, t Transaction) error {
	switch t.TypeID {
	case 1, 2, 3:
		if t.TypeID == 3 && t.AccountDestID == nil {
			return fmt.Errorf("transfer %d has no destination account", t.ID)
		}
		return s.reverseBalance(tx, t)
	}

	adjType, err := s.TransactionTypeRepo.GetTransactionTypeByName(adjustmentTypeName)
	if err != nil {
		return fmt.Errorf("could not look up adjustment type: %w", err)
	}
	if t.TypeID != adjType.ID {
		return fmt.Errorf("%w: type id %d", ErrCancelNotSupported, t.TypeID)
	}

	// Adjustment amount is a signed delta (new - old) on the source account only.
	// Subtracting it undoes it: +2,000 becomes -2,000 and -2,000 becomes +2,000.
	return s.AccountRepo.SubstractAccountBalance(tx, t.AccountID, t.Amount)
}

func (s *Service) AdjustAccountBalance(ctx context.Context, accountID int, req AdjustBalanceRequest) (AdjustBalanceResult, error) {
	if accountID <= 0 {
		return AdjustBalanceResult{}, fmt.Errorf("%w: invalid account id", accounts.ErrInvalidInput)
	}
	newBalance, err := accounts.NormalizeAmount(req.NewBalance)
	if err != nil {
		return AdjustBalanceResult{}, err
	}
	note := strings.TrimSpace(req.Note)
	if len([]rune(note)) > maxAdjustmentNoteLen {
		return AdjustBalanceResult{}, fmt.Errorf("%w: note is too long", accounts.ErrInvalidInput)
	}

	// Lookups before the SQL transaction so it stays short.
	adjType, err := s.TransactionTypeRepo.GetTransactionTypeByName(adjustmentTypeName)
	if err != nil {
		return AdjustBalanceResult{}, err
	}
	category, err := s.CategoryRepo.GetCategoryByName(adjustmentCategoryName)
	if err != nil {
		return AdjustBalanceResult{}, err
	}

	tx, err := s.Repository.db.BeginTx(ctx, nil)
	if err != nil {
		return AdjustBalanceResult{}, fmt.Errorf("failed to start transaction: %w", err)
	}
	defer tx.Rollback() // no-op after a successful Commit

	oldBalance, delta, err := s.AccountRepo.LockAndDiffBalance(tx, accountID, newBalance)
	if err != nil {
		return AdjustBalanceResult{}, err
	}

	result := AdjustBalanceResult{
		AccountID:  accountID,
		OldBalance: oldBalance,
		NewBalance: newBalance,
		Delta:      delta,
	}

	d, ok := new(big.Rat).SetString(delta)
	if !ok {
		return AdjustBalanceResult{}, fmt.Errorf("could not parse balance difference %q", delta)
	}
	if d.Sign() == 0 {
		return result, nil // nothing to adjust
	}

	description := fmt.Sprintf("Balance adjustment: %s -> %s", oldBalance, newBalance)
	if note != "" {
		description += " (" + note + ")"
	}

	id, err := s.Repository.InsertAdjustmentTx(tx, accountID, adjType.ID, category.ID, delta, description, time.Now())
	if err != nil {
		return AdjustBalanceResult{}, err
	}
	if err := s.AccountRepo.SetAccountBalance(tx, accountID, newBalance); err != nil {
		return AdjustBalanceResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return AdjustBalanceResult{}, fmt.Errorf("failed to commit adjustment: %w", err)
	}

	result.TransactionID = id
	return result, nil
}

// SplitTransaction cuts an Expense in two. The Expense keeps req.KeepAmount and the rest
// becomes a Loan to req.Receivable (a person of the Expense account's owner, created when
// new). Kept + rest equals the old amount and the money already left the account, so no
// account balance is touched.
func (s *Service) SplitTransaction(ctx context.Context, id int, req SplitRequest) (SplitResult, error) {
	if id <= 0 {
		return SplitResult{}, fmt.Errorf("%w: invalid transaction id", ErrInvalidEdit)
	}
	keep, err := accounts.NormalizeAmount(req.KeepAmount)
	if err != nil {
		return SplitResult{}, err
	}
	keepRat, ok := new(big.Rat).SetString(keep)
	if !ok {
		return SplitResult{}, fmt.Errorf("%w: invalid keep amount", ErrInvalidEdit)
	}
	name := strings.TrimSpace(req.Receivable)
	if name == "" || len([]rune(name)) > 255 {
		return SplitResult{}, fmt.Errorf("%w: receivable name is required (max 255 characters)", ErrInvalidEdit)
	}

	tx, err := s.Repository.db.BeginTx(ctx, nil)
	if err != nil {
		return SplitResult{}, fmt.Errorf("failed to start transaction: %w", err)
	}
	defer tx.Rollback() // no-op after a successful Commit

	t, err := s.Repository.GetTransactionForUpdateTx(ctx, tx, id)
	if err != nil {
		return SplitResult{}, err
	}
	if t.Status == StatusCancelled {
		return SplitResult{}, ErrAlreadyCancelled
	}
	if t.TypeID != 1 { // Expense
		return SplitResult{}, fmt.Errorf("%w: only an Expense can be split", ErrInvalidEdit)
	}
	if err := s.requireIDR(tx, t.AccountID); err != nil {
		return SplitResult{}, err
	}

	total := t.Amount.Text('f', 2)
	totalRat, ok := new(big.Rat).SetString(total)
	if !ok {
		return SplitResult{}, fmt.Errorf("could not parse transaction amount %q", total)
	}
	if keepRat.Sign() < 0 || keepRat.Cmp(totalRat) >= 0 {
		return SplitResult{}, fmt.Errorf("%w: keep amount must be 0 or more and below %s", ErrInvalidEdit, total)
	}
	loan := new(big.Rat).Sub(totalRat, keepRat).FloatString(2)

	ownerID, err := s.AccountRepo.GetOwnerID(t.AccountID)
	if err != nil {
		return SplitResult{}, err
	}

	if err := s.Repository.SetAmountTx(ctx, tx, id, keep); err != nil {
		return SplitResult{}, err
	}
	rec, err := s.ReceivableRepo.FindOrCreateTx(ctx, tx, ownerID, name)
	if err != nil {
		return SplitResult{}, err
	}
	entryID, err := s.ReceivableRepo.AddEntryTx(ctx, tx, rec.ID, id, receivables.KindLoan, loan, fmt.Sprintf("Split from #%d", id))
	if err != nil {
		return SplitResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return SplitResult{}, fmt.Errorf("failed to commit split: %w", err)
	}

	return SplitResult{
		TransactionID: id,
		KeptAmount:    keep,
		ReceivableID:  rec.ID,
		EntryID:       entryID,
		LoanAmount:    loan,
	}, nil
}

// UndoSplit removes one Loan entry and adds its amount back to the Expense it was split from.
// It is refused when the person has already repaid so much that outstanding would go negative.
func (s *Service) UndoSplit(ctx context.Context, entryID int) (UndoSplitResult, error) {
	if entryID <= 0 {
		return UndoSplitResult{}, fmt.Errorf("%w: invalid entry id", ErrInvalidEdit)
	}

	tx, err := s.Repository.db.BeginTx(ctx, nil)
	if err != nil {
		return UndoSplitResult{}, fmt.Errorf("failed to start transaction: %w", err)
	}
	defer tx.Rollback() // no-op after a successful Commit

	entry, err := s.ReceivableRepo.GetEntryTx(ctx, tx, entryID)
	if err != nil {
		return UndoSplitResult{}, err
	}
	if entry.Kind != receivables.KindLoan {
		return UndoSplitResult{}, fmt.Errorf("%w: only a loan can be undone", ErrInvalidEdit)
	}

	// Lock order: transaction row, then receivable row (same as SplitTransaction).
	t, err := s.Repository.GetTransactionForUpdateTx(ctx, tx, entry.TransactionID)
	if err != nil {
		return UndoSplitResult{}, err
	}
	if t.Status == StatusCancelled {
		return UndoSplitResult{}, ErrAlreadyCancelled
	}
	if t.TypeID != 1 { // Expense
		return UndoSplitResult{}, fmt.Errorf("%w: the loan is not linked to an Expense", ErrInvalidEdit)
	}
	if _, err := s.ReceivableRepo.LockTx(ctx, tx, entry.ReceivableID); err != nil {
		return UndoSplitResult{}, err
	}

	outstanding, err := s.ReceivableRepo.OutstandingTx(ctx, tx, entry.ReceivableID)
	if err != nil {
		return UndoSplitResult{}, err
	}
	outstandingRat, ok1 := new(big.Rat).SetString(outstanding)
	loanRat, ok2 := new(big.Rat).SetString(entry.Amount)
	if !ok1 || !ok2 {
		return UndoSplitResult{}, fmt.Errorf("could not parse receivable amounts %q, %q", outstanding, entry.Amount)
	}
	if new(big.Rat).Sub(outstandingRat, loanRat).Sign() < 0 {
		return UndoSplitResult{}, fmt.Errorf("%w: part of this amount was already repaid", ErrInvalidEdit)
	}

	total := t.Amount.Text('f', 2)
	totalRat, ok := new(big.Rat).SetString(total)
	if !ok {
		return UndoSplitResult{}, fmt.Errorf("could not parse transaction amount %q", total)
	}
	newAmount := new(big.Rat).Add(totalRat, loanRat).FloatString(2)

	if err := s.ReceivableRepo.DeleteEntryTx(ctx, tx, entryID); err != nil {
		return UndoSplitResult{}, err
	}
	if err := s.Repository.SetAmountTx(ctx, tx, t.ID, newAmount); err != nil {
		return UndoSplitResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return UndoSplitResult{}, fmt.Errorf("failed to commit undo: %w", err)
	}

	return UndoSplitResult{
		TransactionID:  t.ID,
		RestoredAmount: loanRat.FloatString(2),
		NewAmount:      newAmount,
	}, nil
}

// RepayReceivable records money a person paid back: a positive Adjustment on the receiving
// account (so it is not income) and a negative Repayment entry, in one SQL transaction.
// Any amount above the outstanding is recorded as an Income on the same account.
func (s *Service) RepayReceivable(ctx context.Context, receivableID int, req RepayRequest) (RepayResult, error) {
	if receivableID <= 0 || req.AccountID <= 0 {
		return RepayResult{}, fmt.Errorf("%w: receivable and account are required", accounts.ErrInvalidInput)
	}
	amount, err := accounts.NormalizeAmount(req.Amount)
	if err != nil {
		return RepayResult{}, err
	}
	amountRat, ok := new(big.Rat).SetString(amount)
	if !ok || amountRat.Sign() <= 0 {
		return RepayResult{}, fmt.Errorf("%w: amount must be above 0", accounts.ErrInvalidInput)
	}
	note := strings.TrimSpace(req.Note)
	if len([]rune(note)) > maxAdjustmentNoteLen {
		return RepayResult{}, fmt.Errorf("%w: note is too long", accounts.ErrInvalidInput)
	}

	// Lookups before the SQL transaction so it stays short.
	adjType, err := s.TransactionTypeRepo.GetTransactionTypeByName(adjustmentTypeName)
	if err != nil {
		return RepayResult{}, err
	}
	category, err := s.CategoryRepo.GetCategoryByName(adjustmentCategoryName)
	if err != nil {
		return RepayResult{}, err
	}
	accountOwnerID, err := s.AccountRepo.GetOwnerID(req.AccountID)
	if err != nil {
		return RepayResult{}, err
	}
	tx, err := s.Repository.db.BeginTx(ctx, nil)
	if err != nil {
		return RepayResult{}, fmt.Errorf("failed to start transaction: %w", err)
	}
	defer tx.Rollback() // no-op after a successful Commit

	rec, err := s.ReceivableRepo.LockTx(ctx, tx, receivableID)
	if err != nil {
		return RepayResult{}, err
	}
	if rec.OwnerID != accountOwnerID {
		return RepayResult{}, fmt.Errorf("%w: the account belongs to a different owner than the receivable", ErrInvalidEdit)
	}

	outstanding, err := s.ReceivableRepo.OutstandingTx(ctx, tx, rec.ID)
	if err != nil {
		return RepayResult{}, err
	}
	outstandingRat, ok := new(big.Rat).SetString(outstanding)
	if !ok {
		return RepayResult{}, fmt.Errorf("could not parse outstanding amount %q", outstanding)
	}
	// Anything above the outstanding is not a repayment: it is recorded as Income.
	repayRat := new(big.Rat).Set(amountRat)
	extraRat := new(big.Rat)
	if amountRat.Cmp(outstandingRat) > 0 {
		repayRat.Set(outstandingRat)
		if repayRat.Sign() < 0 {
			repayRat.SetInt64(0)
		}
		extraRat.Sub(amountRat, repayRat)
	}

	currency, err := s.AccountRepo.GetCurrency(tx, req.AccountID)
	if err != nil {
		return RepayResult{}, err
	}
	if currency != accounts.CurrencyIDR {
		return RepayResult{}, fmt.Errorf("%w: a repayment must go to an IDR account", ErrInvalidEdit)
	}

	now := time.Now()
	result := RepayResult{ReceivableID: rec.ID, Amount: amount}

	if repayRat.Sign() > 0 {
		repayAmount := repayRat.FloatString(2)
		balanceDelta, ok := new(big.Float).SetPrec(256).SetString(repayAmount)
		if !ok {
			return RepayResult{}, fmt.Errorf("could not parse amount %q", repayAmount)
		}
		description := "Repayment from " + rec.Name
		if note != "" {
			description += " (" + note + ")"
		}
		adjID, err := s.Repository.InsertAdjustmentTx(tx, req.AccountID, adjType.ID, category.ID, repayAmount, description, now)
		if err != nil {
			return RepayResult{}, err
		}
		if err := s.AccountRepo.AddAccountBalance(tx, req.AccountID, balanceDelta); err != nil {
			return RepayResult{}, err
		}
		negative := new(big.Rat).Neg(repayRat).FloatString(2)
		if _, err := s.ReceivableRepo.AddEntryTx(ctx, tx, rec.ID, adjID, receivables.KindRepayment, negative, description); err != nil {
			return RepayResult{}, err
		}
		result.TransactionID = adjID
	}

	if extraRat.Sign() > 0 {
		extraAmount := extraRat.FloatString(2)
		extraFloat, ok := new(big.Float).SetPrec(256).SetString(extraAmount)
		if !ok {
			return RepayResult{}, fmt.Errorf("could not parse amount %q", extraAmount)
		}
		description := "Extra payment from " + rec.Name
		if note != "" {
			description += " (" + note + ")"
		}
		income, err := s.Repository.CreateTransaction(tx, Transaction{
			TradeDate:   now,
			TypeID:      2, // Income
			CategoryID:  category.ID,
			AccountID:   req.AccountID,
			Amount:      extraFloat,
			Description: description,
			Status:      "Confirmed",
			Source:      "Manual",
		})
		if err != nil {
			return RepayResult{}, fmt.Errorf("could not create income: %w", err)
		}
		if err := s.applyBalance(tx, income); err != nil {
			return RepayResult{}, err
		}
		result.IncomeTransactionID = income.ID
		result.IncomeAmount = extraAmount
	}

	if err := tx.Commit(); err != nil {
		return RepayResult{}, fmt.Errorf("failed to commit repayment: %w", err)
	}

	result.Outstanding = new(big.Rat).Sub(outstandingRat, repayRat).FloatString(2)
	return result, nil
}
