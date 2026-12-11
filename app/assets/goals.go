package assets

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"drfin/app/accounts"
)

var ErrGoalExists = errors.New("a goal with this name already exists")

// Goal is one savings purpose with what currently counts toward it. Money amounts
// are 2-decimal strings; Target and Percent are empty without a target.
type Goal struct {
	ID       int          `json:"id"`
	Name     string       `json:"name"`
	Target   string       `json:"target"`
	Assets   string       `json:"assets"`
	Accounts string       `json:"accounts"`
	Total    string       `json:"total"`
	Percent  string       `json:"percent"`
	Sources  []GoalSource `json:"sources"`
}

// GoalSource is a bank account linked to a goal.
type GoalSource struct {
	AccountID int    `json:"account_id"`
	OwnerID   int    `json:"owner_id"`
	Name      string `json:"name"`
	Amount    string `json:"amount"`  // allocated; empty = the rest of the balance
	Counted   string `json:"counted"` // never more than the balance holds
}

type FundingAccount struct {
	ID      int    `json:"id"`
	OwnerID int    `json:"owner_id"`
	Name    string `json:"name"`
	Balance string `json:"balance"`
}

type allocation struct {
	GoalID    int
	AccountID int
	Amount    string
}

type GoalList struct {
	Goals    []Goal           `json:"goals"`
	Accounts []FundingAccount `json:"accounts"`
}

type TrendPoint struct {
	Month string `json:"month"` // YYYY-MM
	Cost  string `json:"cost"`
	Value string `json:"value"`
}

type GoalRequest struct {
	Name string `json:"name"`
}

type TargetRequest struct {
	OwnerID int    `json:"owner_id"`
	Amount  string `json:"amount"` // empty removes the target
}

type AllocationRequest struct {
	Amount string `json:"amount"` // empty = the rest of the balance
}

type AssetGoalRequest struct {
	GoalID int `json:"goal_id"` // 0 clears it
}

// optionalAmount returns nil for an empty amount; otherwise a positive 2-decimal string.
func optionalAmount(v string) (*string, error) {
	if strings.TrimSpace(v) == "" {
		return nil, nil
	}
	n, err := accounts.NormalizeAmount(v)
	if err != nil {
		return nil, err
	}
	if n == "0.00" || strings.HasPrefix(n, "-") {
		return nil, fmt.Errorf("%w: amount must be above 0", accounts.ErrInvalidInput)
	}
	return &n, nil
}

// optionalID returns nil for "no goal".
func optionalID(id int) *int {
	if id <= 0 {
		return nil
	}
	return &id
}

func money(s string) (*big.Rat, error) {
	v, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, fmt.Errorf("could not parse amount %q", s)
	}
	return v, nil
}

// ListGoals returns every goal with its progress.
func (s *Service) ListGoals(ctx context.Context, ownerID *int) (GoalList, error) {
	goals, err := s.repo.ListGoals(ctx)
	if err != nil {
		return GoalList{}, err
	}
	targets, err := s.repo.ListTargets(ctx, ownerID)
	if err != nil {
		return GoalList{}, err
	}
	items, err := s.repo.List(ctx, ownerID)
	if err != nil {
		return GoalList{}, err
	}
	funding, err := s.repo.ListFundingAccounts(ctx, ownerID)
	if err != nil {
		return GoalList{}, err
	}
	allocations, err := s.repo.ListAllocations(ctx)
	if err != nil {
		return GoalList{}, err
	}
	if err := fillGoals(goals, targets, items, funding, allocations); err != nil {
		return GoalList{}, err
	}
	return GoalList{Goals: goals, Accounts: funding}, nil
}

// fillGoals computes the progress of each goal. Assets count at current value, else
// cost. Accounts count at most their positive balance, shared between their goals:
// fixed amounts are served first, then "the rest", so nothing is counted twice.
func fillGoals(goals []Goal, targets map[int]string, items []Summary, funding []FundingAccount, allocations []allocation) error {
	assetTotals := map[int]*big.Rat{}
	accountTotals := map[int]*big.Rat{}
	for _, g := range goals {
		assetTotals[g.ID] = new(big.Rat)
		accountTotals[g.ID] = new(big.Rat)
	}
	for _, a := range items {
		total, ok := assetTotals[a.GoalID]
		if !ok {
			continue
		}
		amount := a.CurrentValue
		if amount == "" {
			amount = a.Cost
		}
		v, err := money(amount)
		if err != nil {
			return err
		}
		total.Add(total, v)
	}

	byID := map[int]FundingAccount{}
	left := map[int]*big.Rat{} // balance not yet counted toward a goal
	for _, a := range funding {
		balance, err := money(a.Balance)
		if err != nil {
			return err
		}
		if balance.Sign() < 0 {
			balance = new(big.Rat)
		}
		byID[a.ID], left[a.ID] = a, balance
	}

	sources := map[int][]GoalSource{}
	for _, fixed := range []bool{true, false} {
		for _, al := range allocations {
			account, ok := byID[al.AccountID]
			if !ok || (al.Amount != "") != fixed || accountTotals[al.GoalID] == nil {
				continue
			}
			counted := new(big.Rat).Set(left[al.AccountID])
			if fixed {
				want, err := money(al.Amount)
				if err != nil {
					return err
				}
				if want.Cmp(counted) < 0 {
					counted = want
				}
			}
			left[al.AccountID].Sub(left[al.AccountID], counted)
			accountTotals[al.GoalID].Add(accountTotals[al.GoalID], counted)
			sources[al.GoalID] = append(sources[al.GoalID], GoalSource{
				AccountID: account.ID, OwnerID: account.OwnerID, Name: account.Name,
				Amount: al.Amount, Counted: counted.FloatString(2),
			})
		}
	}

	for i := range goals {
		g := &goals[i]
		total := new(big.Rat).Add(assetTotals[g.ID], accountTotals[g.ID])
		g.Assets = assetTotals[g.ID].FloatString(2)
		g.Accounts = accountTotals[g.ID].FloatString(2)
		g.Total = total.FloatString(2)
		g.Sources = sources[g.ID]
		if g.Target = targets[g.ID]; g.Target != "" {
			target, err := money(g.Target)
			if err != nil {
				return err
			}
			if target.Sign() > 0 {
				percent := new(big.Rat).Quo(total, target)
				g.Percent = percent.Mul(percent, big.NewRat(100, 1)).FloatString(1)
			}
		}
	}
	return nil
}

func (s *Service) CreateGoal(ctx context.Context, req GoalRequest) (int, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" || len([]rune(name)) > 100 {
		return 0, fmt.Errorf("%w: goal name is required (max 100 characters)", accounts.ErrInvalidInput)
	}
	return s.repo.CreateGoal(ctx, name)
}

func (s *Service) SetTarget(ctx context.Context, goalID int, req TargetRequest) error {
	if req.OwnerID <= 0 {
		return fmt.Errorf("%w: owner is required", accounts.ErrInvalidInput)
	}
	amount, err := optionalAmount(req.Amount)
	if err != nil {
		return err
	}
	return s.repo.SetTarget(ctx, req.OwnerID, goalID, amount)
}

func (s *Service) SetAllocation(ctx context.Context, goalID, accountID int, req AllocationRequest) error {
	amount, err := optionalAmount(req.Amount)
	if err != nil {
		return err
	}
	return s.repo.SetAllocation(ctx, goalID, accountID, amount)
}

func (s *Service) DeleteAllocation(ctx context.Context, goalID, accountID int) error {
	return s.repo.DeleteAllocation(ctx, goalID, accountID)
}

func (s *Service) SetAssetGoal(ctx context.Context, assetID int, req AssetGoalRequest) error {
	return s.repo.SetAssetGoal(ctx, assetID, optionalID(req.GoalID))
}

func (s *Service) Trend(ctx context.Context, ownerID *int) ([]TrendPoint, error) {
	return s.repo.Trend(ctx, ownerID)
}
