package accounts

import (
	"database/sql"
	"drfin/app/accountgroups"
	"html/template"
	"math/big"
	"strings"
	"time"
)

// CurrencyIDR is the default account currency. Totals only add up IDR accounts.
const CurrencyIDR = "IDR"

const (
	StatusOpen   = "O"
	StatusClosed = "C"
)

// IsImportName reports whether the Gmail import finds this account by its exact name
// (see app/gmail), so renaming it would break the import.
func IsImportName(name string) bool {
	switch name {
	case "Tahapan Gold", "Tahapan Xpresi", "Blu", "CC BCA":
		return true
	}
	return strings.HasPrefix(name, "MyBCAPocket ")
}

type Account struct {
	ID             int          `json:"id"`
	Name           string       `json:"name"`
	AccountNumber  string       `json:"account_number"`
	Balance        *big.Float   `json:"balance"`
	AccountGroupID int          `json:"account_group_id"`
	Status         string       `json:"status"`
	InsertedAt     time.Time    `json:"inserted_at"`
	ClosedAt       sql.NullTime `json:"closed_at"`
	CreditLimit    *big.Float   `json:"credit_limit"`
}
type AccountDTO struct {
	ID            int                        `json:"id"`
	Name          string                     `json:"name"`
	AccountNumber string                     `json:"account_number"`
	Balance       *big.Float                 `json:"balance"`
	AccountGroup  accountgroups.AccountGroup `json:"account_group"`
	Status        string                     `json:"status"`
	InsertedAt    time.Time                  `json:"inserted_at"`
	ClosedAt      sql.NullTime               `json:"closed_at"`
	CreditLimit   *big.Float                 `json:"credit_limit"`
	OwnerID       int                        `json:"owner_id"`
	Currency      string                     `json:"currency"`
}

type AccountPage struct {
	Accounts     []AccountDTO
	AccountsJSON template.JS // safe to inject JSON into template
}

type CreateAccountRequest struct {
	Name           string `json:"name"`
	AccountGroupID int    `json:"account_group_id"`
	InitialBalance string `json:"initial_balance"` // optional, defaults to 0
	CreditLimit    string `json:"credit_limit"`    // optional
	OwnerID        int    `json:"owner_id"`
	Currency       string `json:"currency"`       // optional, empty = IDR
	AccountNumber  string `json:"account_number"` // optional
}

// UpdateAccountRequest holds the editable account fields. Owner and currency are fixed, and the
// balance changes only through transactions (see AdjustAccountBalance).
type UpdateAccountRequest struct {
	Name           string `json:"name"`
	AccountGroupID int    `json:"account_group_id"`
	AccountNumber  string `json:"account_number"` // empty clears it
	CreditLimit    string `json:"credit_limit"`   // empty clears it
	Status         string `json:"status"`         // StatusOpen or StatusClosed
}

// AccountConfigRow is one account in the Accounts config popup.
type AccountConfigRow struct {
	ID             int
	Name           string
	AccountNumber  string
	Balance        *big.Float
	AccountGroupID int
	GroupName      string
	Status         string
	CreditLimit    *big.Float // nil when not set
	CreditLimitRaw string     // exact decimal for the form, "" when not set
	OwnerID        int
	Currency       string
}

func (a AccountConfigRow) IsClosed() bool   { return a.Status == StatusClosed }
func (a AccountConfigRow) HasBalance() bool { return a.Balance.Sign() != 0 }
func (a AccountConfigRow) NameLocked() bool { return IsImportName(a.Name) }
