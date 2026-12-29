package transactions

import (
	"errors"
	"math/big"
	"time"
)

// StatusCancelled marks a transaction whose balance effect has been reversed.
// A cancelled transaction is kept for audit and can never be changed or restored.
const StatusCancelled = "Cancelled"

var (
	ErrTransactionNotFound  = errors.New("transaction not found")
	ErrAlreadyCancelled     = errors.New("transaction is already cancelled")
	ErrCancelNotSupported   = errors.New("cancel is not supported for this transaction type")
	ErrTransactionCancelled = errors.New("cancelled transaction cannot be modified")
	ErrInvalidBatch = errors.New("invalid cancel batch request")
	ErrResetBlocked = errors.New("gmail reset blocked")
	ErrInvalidEdit  = errors.New("invalid transaction edit")
	ErrHasReceivable = errors.New("transaction is linked to a receivable")
	ErrHasAsset      = errors.New("transaction is linked to an asset")
)

type Transaction struct {
	ID            int        `json:"id"`
	ParentID      int        `json:"parent_id"`
	TradeDate     time.Time  `json:"trade_date"`
	TypeID        int        `json:"type_id"`
	CategoryID    int        `json:"category_id"`
	AccountID     int        `json:"account_id"`
	AccountDestID *int       `json:"account_dest_id"`
	Amount        *big.Float `json:"amount"`
	DestAmount    *big.Float `json:"dest_amount,omitempty"` // Transfer between currencies: amount received, in the destination's currency
	Description   string     `json:"description"`
	Status        string     `json:"status"`
	Source        string     `json:"source"`
	InsertedAt    time.Time  `json:"inserted_at"`
	LastUpdatedAt time.Time  `json:"last_updated_at"`
	ConfirmedAt   *time.Time `json:"confirmed_at"`
}

type TransactionDTO struct {
	ID            int             `json:"id"`
	ParentID      int             `json:"parent_id"`
	TradeDate     time.Time       `json:"trade_date"`
	Type          TransactionType `json:"type"`
	Category      Category        `json:"category"`
	Account       Account         `json:"account_id"`
	AccountDest   *Account         `json:"account_dest_id"`
	Amount        *big.Float      `json:"amount"` //Why *?
	Description   string          `json:"description"`
	Status        string          `json:"status"`
	Source        string          `json:"source"`
	InsertedAt    time.Time       `json:"inserted_at"`
	LastUpdatedAt time.Time       `json:"last_updated_at"`
	ConfirmedAt   *time.Time      `json:"confirmed_at"`
	OwnerName     string          `json:"owner_name,omitempty"`
	DestOwnerName string          `json:"dest_owner_name,omitempty"` // set only when AccountDest belongs to another owner
	AssetName     string          `json:"asset_name,omitempty"` // set when moved to an asset; list query only
	DestAmount    *big.Float      `json:"dest_amount,omitempty"`
	Currency      string          `json:"currency"`                // of Account
	DestCurrency  string          `json:"dest_currency,omitempty"` // of AccountDest
}

// AmountPlain returns the amount as an unformatted 2-decimal string for form inputs.
func (t TransactionDTO) AmountPlain() string { // UPDATED: new method
	if t.Amount == nil {
		return ""
	}
	return t.Amount.Text('f', 2)
}

type DailyTransactionsDTO struct {
	Date         time.Time
	IncomeTotal  *big.Float
	ExpenseTotal *big.Float
	Transactions []TransactionDTO
}

type CreateTransactionDTO struct {
	TradeDate   time.Time  `json:"trade_date"`
	Type        string     `json:"type"`
	Category    string     `json:"category"`
	Account     string     `json:"account_id"`
	AccountDest string     `json:"account_dest_id"`
	AccountDestOwnerID int `json:"account_dest_owner_id"` // UPDATED: 0 = same owner as OwnerID
	DestAmount  *big.Float `json:"dest_amount"` // required when the accounts differ in currency
	Amount      *big.Float `json:"amount"` //Why *?
	Description string     `json:"description"`
	Status      string     `json:"status"`
	Source      string     `json:"source"`
	OwnerID     int        `json:"owner_id"`
}

// ✅ Enhancement:
// Using pointers lets you distinguish:
// nil → field not updated
// value → field updated
type UpdateTransactionDTO struct {
    TradeDate        *time.Time `json:"trade_date,omitempty"`
    Type             *string    `json:"type,omitempty"`
    Category         *string    `json:"category,omitempty"`
    Account          *string    `json:"account,omitempty"`
    AccountDest      *string    `json:"account_dest,omitempty"`
    NewReceivable    *string    `json:"new_receivable,omitempty"`
    Amount           *big.Float `json:"amount,omitempty"`
    Description      *string    `json:"description,omitempty"`
    Status           *string    `json:"status,omitempty"`
    Source           *string    `json:"source,omitempty"`
}

// Internal DB DTO (ID-based, repository-facing)
type UpdateTransactionDBDTO struct {
	TradeDate     *time.Time
	TypeID        *int
	CategoryID    *int
	AccountID     *int
	AccountDestID *int
	ClearAccountDest bool
	Amount        *big.Float
	Description   *string
	Status        *string
}

type TransactionType struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type Category struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type Account struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type CategoryAggregate struct {
	CategoryName string
	TotalAmount  *big.Float
}

type AdjustBalanceRequest struct {
	NewBalance string `json:"new_balance"`
	Note       string `json:"note"`
}

type AdjustBalanceResult struct {
	AccountID     int    `json:"account_id"`
	OldBalance    string `json:"old_balance"`
	NewBalance    string `json:"new_balance"`
	Delta         string `json:"delta"`
	TransactionID int    `json:"transaction_id,omitempty"` // 0 when nothing changed
}

type SplitRequest struct {
	KeepAmount string `json:"keep_amount"`
	Receivable string `json:"receivable"` // person who owes the rest; an existing name is reused, a new one is created
}

type SplitResult struct {
	TransactionID int    `json:"transaction_id"`
	KeptAmount    string `json:"kept_amount"`
	ReceivableID  int    `json:"receivable_id"`
	EntryID       int    `json:"entry_id"`
	LoanAmount    string `json:"loan_amount"` // positive
}

type UndoSplitResult struct {
	TransactionID  int    `json:"transaction_id"`
	RestoredAmount string `json:"restored_amount"`
	NewAmount      string `json:"new_amount"`
}

type RepayRequest struct {
	AccountID int    `json:"account_id"` // account that received the money
	Amount    string `json:"amount"`
	Note      string `json:"note"`
}

type RepayResult struct {
	ReceivableID  int    `json:"receivable_id"`
	TransactionID int    `json:"transaction_id"`
	Amount        string `json:"amount"`
	Outstanding   string `json:"outstanding"`
	// Set when the payment was larger than the outstanding: the extra is an Income.
	IncomeTransactionID int    `json:"income_transaction_id,omitempty"`
	IncomeAmount        string `json:"income_amount,omitempty"`
}