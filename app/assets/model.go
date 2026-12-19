package assets

import (
	"errors"
	"fmt"
	"math/big"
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
	ErrAssetNotFound  = errors.New("asset not found")
	ErrEntryNotFound  = errors.New("asset entry not found")
	ErrAssetExists    = errors.New("an asset with this name already exists")
	ErrAlreadySold    = errors.New("part of this was already sold; undo the sale first")
	ErrCouponNotFound = errors.New("coupon not found")
)

const TypeBond = "Bond"

// NUMERIC(7,4), limited to 100 by the validation.
var ratePattern = regexp.MustCompile(`^\d{1,3}(\.\d{1,4})?$`)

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
	Realized     string `json:"realized"`    // profit (+) or loss (-) of all sales; empty without sales
	Closed       bool   `json:"closed"`      // sold, with no cost left
	GoalID       int    `json:"goal_id"`     // 0 = no goal
	ValuedAt     string `json:"valued_at"`   // YYYY-MM-DD or empty
	ValueStale   bool   `json:"value_stale"` // no value set in the last 30 days; never for a Deposit

	// Stocks with known units only; empty otherwise.
	AverageCost string `json:"average_cost"` // per share
	Price       string `json:"price"`        // current value per share

	// Bonds only; empty otherwise.
	CouponRate      string `json:"coupon_rate"`      // % per year
	FaceValue       string `json:"face_value"`       // as typed; empty = cost
	CouponMonths    int    `json:"coupon_months"`    // months between coupons; 0 = not set
	CouponFrom      string `json:"coupon_from"`      // YYYY-MM-DD; coupons before it are not tracked
	Yield           string `json:"yield"`            // current yield, %
	CouponsReceived string `json:"coupons_received"` // linked Income
	CapitalGain     string `json:"capital_gain"`     // unrealized + realized
	TotalReturn     string `json:"total_return"`     // coupons + capital gain
	ReturnPercent   string `json:"return_percent"`   // of everything bought
	Invested        string `json:"-"`                // cost of all Opening and Buy entries
}

// Holding is what is left of an asset, read while its row is locked.
type Holding struct {
	OwnerID  int
	Type     string
	Cost     string // 2-decimal string
	Quantity string // empty when no units are tracked
}

// List is the grid with its totals. TotalValue counts an asset without a current value at cost.
type List struct {
	Items      []Summary `json:"items"`
	TotalCost  string    `json:"total_cost"`
	TotalValue string    `json:"total_value"`
}

// Coupon is an Income transaction linked to a bond.
type Coupon struct {
	TransactionID int    `json:"transaction_id"`
	Date          string `json:"date"` // YYYY-MM-DD
	Amount        string `json:"amount"`
}

// CouponTermsRequest sets a bond's coupon rate, face value and schedule; empty clears.
type CouponTermsRequest struct {
	CouponRate   string `json:"coupon_rate"`
	FaceValue    string `json:"face_value"`
	CouponMonths string `json:"coupon_months"` // 1, 3, 6 or 12
	CouponFrom   string `json:"coupon_from"`   // YYYY-MM-DD; empty = today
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
	CouponRate   string `json:"coupon_rate"`   // Bond only, optional
	FaceValue    string `json:"face_value"`    // Bond only, optional
}

type ValueRequest struct {
	CurrentValue string `json:"current_value"` // empty clears it
}

// QuantityRequest corrects the total units held; cost is not changed.
type QuantityRequest struct {
	Quantity string `json:"quantity"`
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

// couponTerms returns nil for each empty field.
func couponTerms(rate, face string) (*string, *string, error) {
	var r, f *string
	if rate = strings.TrimSpace(rate); rate != "" {
		n, ok := new(big.Rat).SetString(rate)
		if !ratePattern.MatchString(rate) || !ok || n.Cmp(big.NewRat(100, 1)) > 0 {
			return nil, nil, fmt.Errorf("%w: coupon rate %q must be 0 to 100 with at most 4 decimals", accounts.ErrInvalidInput, rate)
		}
		r = &rate
	}
	if strings.TrimSpace(face) != "" {
		n, err := accounts.NormalizeAmount(face)
		if err != nil {
			return nil, nil, err
		}
		if n == "0.00" || strings.HasPrefix(n, "-") {
			return nil, nil, fmt.Errorf("%w: face value must be above 0", accounts.ErrInvalidInput)
		}
		f = &n
	}
	return r, f, nil
}
