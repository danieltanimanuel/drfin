package assets

import (
	"context"
	"fmt"
	"math/big"
	"strings"
	"sync"

	"drfin/app/accounts"
)

type Service struct {
	repo       *Repository
	calendarMu sync.Mutex
}

func NewService(repo *Repository) *Service {
	return &Service{repo: repo}
}

// List returns the assets with exact totals.
func (s *Service) List(ctx context.Context, ownerID *int) (List, error) {
	items, err := s.repo.List(ctx, ownerID)
	if err != nil {
		return List{}, err
	}
	cost, value := new(big.Rat), new(big.Rat)
	for i := range items {
		if err := setBondReturn(&items[i]); err != nil {
			return List{}, err
		}
		if err := setStockPrice(&items[i]); err != nil {
			return List{}, err
		}
		a := items[i]
		c, ok := new(big.Rat).SetString(a.Cost)
		if !ok {
			return List{}, fmt.Errorf("could not parse asset cost %q", a.Cost)
		}
		v := c
		if a.CurrentValue != "" {
			if v, ok = new(big.Rat).SetString(a.CurrentValue); !ok {
				return List{}, fmt.Errorf("could not parse asset value %q", a.CurrentValue)
			}
		}
		cost.Add(cost, c)
		value.Add(value, v)
	}
	return List{Items: items, TotalCost: cost.FloatString(2), TotalValue: value.FloatString(2)}, nil
}

func (s *Service) ListEntries(ctx context.Context, assetID int) ([]Entry, error) {
	return s.repo.ListEntries(ctx, assetID)
}

func (s *Service) Create(ctx context.Context, req CreateRequest) (int, error) {
	if req.OwnerID <= 0 {
		return 0, fmt.Errorf("%w: owner is required", accounts.ErrInvalidInput)
	}
	name, err := ValidateName(req.Name)
	if err != nil {
		return 0, err
	}
	if err := ValidateType(req.Type); err != nil {
		return 0, err
	}
	cost, err := accounts.NormalizeAmount(req.Cost)
	if err != nil {
		return 0, err
	}
	if cost == "0.00" || strings.HasPrefix(cost, "-") {
		return 0, fmt.Errorf("%w: cost must be above 0", accounts.ErrInvalidInput)
	}
	quantity, err := ValidateQuantity(req.Quantity)
	if err != nil {
		return 0, err
	}
	value, err := optionalValue(req.CurrentValue)
	if err != nil {
		return 0, err
	}
	maturity, err := optionalDate(req.MaturityDate)
	if err != nil {
		return 0, err
	}
	rate, face, err := couponTerms(req.CouponRate, req.FaceValue)
	if err != nil {
		return 0, err
	}
	if req.Type != TypeBond && (rate != nil || face != nil) {
		return 0, fmt.Errorf("%w: only a bond has a coupon", accounts.ErrInvalidInput)
	}
	return s.repo.Create(ctx, req.OwnerID, name, req.Type, cost, quantity, value, maturity, optionalID(req.GoalID), rate, face)
}

func (s *Service) SetMaturity(ctx context.Context, id int, req MaturityRequest) error {
	date, err := optionalDate(req.MaturityDate)
	if err != nil {
		return err
	}
	return s.repo.SetMaturity(ctx, id, date)
}

func (s *Service) SetValue(ctx context.Context, id int, req ValueRequest) error {
	value, err := optionalValue(req.CurrentValue)
	if err != nil {
		return err
	}
	return s.repo.SetValue(ctx, id, value)
}

func (s *Service) SetQuantity(ctx context.Context, id int, req QuantityRequest) error {
	quantity, err := ValidateQuantity(req.Quantity)
	if err != nil {
		return err
	}
	if quantity == nil {
		return fmt.Errorf("%w: units are required", accounts.ErrInvalidInput)
	}
	if n, err := money(*quantity); err != nil || n.Sign() <= 0 {
		return fmt.Errorf("%w: units must be above 0", accounts.ErrInvalidInput)
	}
	return s.repo.SetQuantity(ctx, id, *quantity)
}

func (s *Service) SetCouponTerms(ctx context.Context, id int, req CouponTermsRequest) error {
	rate, face, err := couponTerms(req.CouponRate, req.FaceValue)
	if err != nil {
		return err
	}
	months, from, err := couponSchedule(req.CouponMonths, req.CouponFrom)
	if err != nil {
		return err
	}
	return s.repo.SetCouponTerms(ctx, id, rate, face, months, from)
}

func (s *Service) ListCoupons(ctx context.Context, assetID int) ([]Coupon, error) {
	return s.repo.ListCoupons(ctx, assetID)
}

func (s *Service) DeleteCoupon(ctx context.Context, transactionID int) error {
	return s.repo.DeleteCoupon(ctx, transactionID)
}

// setBondReturn fills the yield and total return of a bond; other types get none.
func setBondReturn(a *Summary) error {
	if a.Type != TypeBond {
		a.CouponsReceived = ""
		return nil
	}
	var parseErr error
	rat := func(v string) *big.Rat { // empty = 0
		n := new(big.Rat)
		if v != "" {
			if _, ok := n.SetString(v); !ok {
				parseErr = fmt.Errorf("could not parse amount %q of asset %d", v, a.ID)
			}
		}
		return n
	}
	cost, value, invested := rat(a.Cost), rat(a.CurrentValue), rat(a.Invested)
	coupons, capital := rat(a.CouponsReceived), rat(a.Realized)
	rate, face := rat(a.CouponRate), rat(a.FaceValue)
	if parseErr != nil {
		return parseErr
	}

	// Without a current value an open bond counts at cost, so it has no unrealized gain.
	if a.CurrentValue != "" && !a.Closed {
		capital.Add(capital, new(big.Rat).Sub(value, cost))
	}
	total := new(big.Rat).Add(coupons, capital)
	a.CapitalGain, a.TotalReturn = capital.FloatString(2), total.FloatString(2)
	hundred := big.NewRat(100, 1)
	if invested.Sign() > 0 {
		a.ReturnPercent = new(big.Rat).Mul(new(big.Rat).Quo(total, invested), hundred).FloatString(2)
	}

	// Current yield = yearly coupon on the face value / what the bond is worth now.
	if a.CouponRate == "" || a.Closed {
		return nil
	}
	if a.FaceValue == "" {
		face = cost
	}
	if a.CurrentValue == "" {
		value = cost
	}
	if value.Sign() > 0 {
		a.Yield = new(big.Rat).Quo(new(big.Rat).Mul(rate, face), value).FloatString(2)
	}
	return nil
}
