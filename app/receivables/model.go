package receivables

import (
	"errors"
	"time"
)

const (
	KindLoan      = "Loan"
	KindRepayment = "Repayment"
)

var (
	ErrReceivableNotFound = errors.New("receivable not found")
	ErrEntryNotFound      = errors.New("receivable entry not found")
)

type Receivable struct {
	ID      int
	OwnerID int
	Name    string
}

// Summary is one row of the dashboard grid. Amounts are 2-decimal strings.
type Summary struct {
	ID          int    `json:"id"`
	OwnerID     int    `json:"owner_id"`
	Name        string `json:"name"`
	Lent        string `json:"lent"`
	Repaid      string `json:"repaid"`
	Outstanding string `json:"outstanding"`
}

// Entry amount is positive for a Loan and negative for a Repayment.
type Entry struct {
	ID            int       `json:"id"`
	ReceivableID  int       `json:"receivable_id"`
	TransactionID int       `json:"transaction_id"`
	Kind          string    `json:"kind"`
	Amount        string    `json:"amount"`
	Description   string    `json:"description"`
	InsertedAt    time.Time `json:"inserted_at"`
}
