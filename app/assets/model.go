package assets

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"drfin/app/accounts"
)

const (
	KindOpening = "Opening"
	KindBuy     = "Buy"
	KindSell    = "Sell"
)

var (
	ErrAssetNotFound = errors.New("asset not found")
	ErrEntryNotFound = errors.New("asset entry not found")
	ErrAssetExists   = errors.New("an asset with this name already exists")
	ErrAlreadySold   = errors.New("part of this was already sold; undo the sale first")
)

var types = map[string]bool{
	"Bond": true, "Mutual Fund": true, "Deposit": true, "Stock": true, "Gold": true, "Other": true,
}

// NUMERIC(24,6): up to 18 integer digits and 6 decimals.
var quantityPattern = regexp.MustCompile(`^\d{1,18}(\.\d{1,6})?$`)

// Summary is one asset on the dashboard. Money amounts are 2-decimal strings;
// CurrentValue and Gain are empty until the user sets a value.
type Summary struct {
	ID           int    `json:"id"`
	OwnerID      int    `json:"owner_id"`
	Name         string `json:"name"`
	Type         string `json:"type"`
	Cost         string `json:"cost"`
	Quantity     string `json:"quantity"`
	CurrentValue string `json:"current_value"`
	Gain         string `json:"gain"`
	MaturityDate string `json:"maturity_date"` // YYYY-MM-DD or empty
	Matured      bool   `json:"matured"`
	Realized     string `json:"realized"` // profit (+) or loss (-) of all sales; empty without sales
	Closed       bool   `json:"closed"`   // sold, with no cost left
	GoalID       int    `json:"goal_id"`  // 0 = no goal
}

// Holding is what is left of an asset, read while its row is locked.
type Holding struct {
	OwnerID  int
	Cost     string // 2-decimal string
	Quantity string // empty when no units are tracked
}

// List is the grid with its totals. TotalValue counts an asset without a current value at cost.
type List struct {
	Items      []Summary `json:"items"`
	TotalCost  string    `json:"total_cost"`
	TotalValue string    `json:"total_value"`
}

type Entry struct {
	ID            int       `json:"id"`
	AssetID       int       `json:"asset_id"`
	TransactionID int       `json:"transaction_id"` // 0 for an Opening entry
	Kind          string    `json:"kind"`
	Amount        string    `json:"amount"`
	Quantity      string    `json:"quantity"`
	Proceeds      string    `json:"proceeds"` // Sell only
	Gain          string    `json:"gain"`     // Sell only
	InsertedAt    time.Time `json:"inserted_at"`
}

// CreateRequest adds an asset already owned: no transaction and no balance change.
type CreateRequest struct {
	OwnerID      int    `json:"owner_id"`
	Name         string `json:"name"`
	Type         string `json:"type"`
	Cost         string `json:"cost"`
	Quantity     string `json:"quantity"`
	CurrentValue string `json:"current_value"`
	MaturityDate string `json:"maturity_date"` // YYYY-MM-DD, optional
	GoalID       int    `json:"goal_id"`       // optional
}

type ValueRequest struct {
	CurrentValue string `json:"current_value"` // empty clears it
}

type MaturityRequest struct {
	MaturityDate string `json:"maturity_date"` // YYYY-MM-DD; empty clears it
}

// optionalDate returns nil for an empty date.
func optionalDate(d string) (*string, error) {
	d = strings.TrimSpace(d)
	if d == "" {
		return nil, nil
	}
	if _, err := time.Parse("2006-01-02", d); err != nil {
		return nil, fmt.Errorf("%w: date %q must be YYYY-MM-DD", accounts.ErrInvalidInput, d)
	}
	return &d, nil
}

// ValidateName returns the trimmed asset name.
func ValidateName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 255 {
		return "", fmt.Errorf("%w: asset name is required (max 255 characters)", accounts.ErrInvalidInput)
	}
	return name, nil
}

func ValidateType(t string) error {
	if !types[t] {
		return fmt.Errorf("%w: unknown asset type %q", accounts.ErrInvalidInput, t)
	}
	return nil
}

// ValidateQuantity returns nil for an empty quantity.
func ValidateQuantity(q string) (*string, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, nil
	}
	if !quantityPattern.MatchString(q) {
		return nil, fmt.Errorf("%w: quantity %q must be a positive number with at most 6 decimals", accounts.ErrInvalidInput, q)
	}
	return &q, nil
}

// optionalValue returns nil for an empty value; otherwise a non-negative 2-decimal string.
func optionalValue(v string) (*string, error) {
	if strings.TrimSpace(v) == "" {
		return nil, nil
	}
	n, err := accounts.NormalizeAmount(v)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(n, "-") {
		return nil, fmt.Errorf("%w: current value cannot be negative", accounts.ErrInvalidInput)
	}
	return &n, nil
}
