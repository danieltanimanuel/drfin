package assets

import (
	"context"
	"fmt"
	"math/big"
	"strings"

	"drfin/app/accounts"
)

type Service struct {
	repo *Repository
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
	for _, a := range items {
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
	return s.repo.Create(ctx, req.OwnerID, name, req.Type, cost, quantity, value, maturity, optionalID(req.GoalID))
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
