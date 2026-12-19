package assets

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"drfin/app/accounts"
)

var (
	ErrGoalExists   = errors.New("a goal with this name already exists")
	ErrGoalNotFound = errors.New("goal not found")
)

// Goal is one savings purpose with what currently counts toward it. Money amounts
// are 2-decimal strings; Target and Percent are empty without a target. Remaining,
// MonthsLeft and Monthly are the savings plan, set only with a target and a date.
type Goal struct {
	ID       int          `json:"id"`
	Name     string       `json:"name"`
	Target   string       `json:"target"`
	Assets   string       `json:"assets"`
	Accounts string       `json:"accounts"`
	Total    string       `json:"total"`
	Percent  string       `json:"percent"`
	Sources  []GoalSource `json:"sources"`

	TargetDate string `json:"target_date"` // YYYY-MM-DD, empty = none
	Remaining  string `json:"remaining"`   // still to save, from all owners' money
	MonthsLeft int    `json:"months_left"` // 0 once the date has passed
	Monthly    string `json:"monthly"`
}

// GoalSource is a bank account linked to a goal.
type GoalSource struct {
	AccountID int    `json:"account_id"`
	OwnerID   int    `json:"owner_id"`
	Name      string `json:"name"`
	Currency  string `json:"currency"`
	Amount    string `json:"amount"`    // allocated, in Currency; empty = the rest of the balance
	Counted   string `json:"counted"`   // in Currency, never more than the balance holds
	Rupiah    string `json:"rupiah"`    // Counted in rupiah, as added to the goal
	Converted bool   `json:"converted"` // false = no exchange rate, nothing added
}

// GoalLink is a holding or account of any owner that deleting the goal would unlink.
type GoalLink struct {
	OwnerID int    `json:"owner_id"`
	Name    string `json:"name"`
}

type FundingAccount struct {
	ID       int    `json:"id"`
	OwnerID  int    `json:"owner_id"`
	Name     string `json:"name"`
	Balance  string `json:"balance"` // in Currency
	Currency string `json:"currency"`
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
	Amount     string `json:"amount"`      // empty removes the target
	TargetDate string `json:"target_date"` // YYYY-MM-DD, empty removes it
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
	rates, err := s.repo.ListRates(ctx)
	if err != nil {
		return GoalList{}, err
	}
	currencies := make([]string, 0, len(rates))
	for _, x := range rates {
		currencies = append(currencies, x.Currency)
	}
	prices, err := new(NetWorth).setRates(currencies, rates) // the same prices as the net worth
	if err != nil {
		return GoalList{}, err
	}
	// The target is shared, so the savings plan counts every owner's money.
	shared := goals
	if ownerID != nil {
		shared = append([]Goal(nil), goals...)
		allItems, err := s.repo.List(ctx, nil)
		if err != nil {
			return GoalList{}, err
		}
		allFunding, err := s.repo.ListFundingAccounts(ctx, nil)
		if err != nil {
			return GoalList{}, err
		}
		if err := fillGoals(shared, allItems, allFunding, allocations, prices); err != nil {
			return GoalList{}, err
		}
	}
	if err := fillGoals(goals, items, funding, allocations, prices); err != nil {
		return GoalList{}, err
	}
	now := time.Now()
	for i := range goals {
		if err := planSavings(&goals[i], shared[i].Total, now); err != nil {
			return GoalList{}, err
		}
	}
	return GoalList{Goals: goals, Accounts: funding}, nil
}

// fillGoals computes the progress of each goal. Assets count at current value, else
// cost. Accounts count at most their positive balance, shared between their goals:
// fixed amounts are served first, then "the rest", so nothing is counted twice.
// Accounts are split in their own currency, then converted to rupiah; without a rate they add nothing.
func fillGoals(goals []Goal, items []Summary, funding []FundingAccount, allocations []allocation, prices map[string]*big.Rat) error {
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
			rupiah, converted := toRupiah(counted, account.Currency, prices)
			accountTotals[al.GoalID].Add(accountTotals[al.GoalID], rupiah)
			sources[al.GoalID] = append(sources[al.GoalID], GoalSource{
				AccountID: account.ID, OwnerID: account.OwnerID, Name: account.Name, Currency: account.Currency,
				Amount: al.Amount, Counted: counted.FloatString(2), Rupiah: rupiah.FloatString(2), Converted: converted,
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
		if g.Target != "" {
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

// planSavings sets what to save each month to reach the target by its date. Months
// are calendar months from this month to the target month, at least 1; the monthly
// amount is rounded up to the cent.
func planSavings(g *Goal, total string, now time.Time) error {
	if g.Target == "" || g.TargetDate == "" {
		return nil
	}
	date, err := time.Parse("2006-01-02", g.TargetDate)
	if err != nil {
		return fmt.Errorf("could not parse target date: %w", err)
	}
	target, err := money(g.Target)
	if err != nil {
		return err
	}
	saved, err := money(total)
	if err != nil {
		return err
	}
	remaining := new(big.Rat).Sub(target, saved)
	if remaining.Sign() <= 0 {
		g.Remaining = "0.00"
		return nil
	}
	g.Remaining = remaining.FloatString(2)
	if g.TargetDate < now.Format("2006-01-02") {
		return nil
	}
	g.MonthsLeft = max(1, (date.Year()-now.Year())*12+int(date.Month())-int(now.Month()))

	cents := new(big.Rat).Mul(remaining, big.NewRat(100, int64(g.MonthsLeft)))
	up, rest := new(big.Int).QuoRem(cents.Num(), cents.Denom(), new(big.Int))
	if rest.Sign() > 0 {
		up.Add(up, big.NewInt(1))
	}
	g.Monthly = new(big.Rat).SetFrac(up, big.NewInt(100)).FloatString(2)
	return nil
}

func (s *Service) CreateGoal(ctx context.Context, req GoalRequest) (int, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" || len([]rune(name)) > 100 {
		return 0, fmt.Errorf("%w: goal name is required (max 100 characters)", accounts.ErrInvalidInput)
	}
	return s.repo.CreateGoal(ctx, name)
}

func (s *Service) ListGoalLinks(ctx context.Context, goalID int) ([]GoalLink, error) {
	return s.repo.ListGoalLinks(ctx, goalID)
}

func (s *Service) DeleteGoal(ctx context.Context, goalID int) error {
	return s.repo.DeleteGoal(ctx, goalID)
}

func (s *Service) SetTarget(ctx context.Context, goalID int, req TargetRequest) error {
	amount, err := optionalAmount(req.Amount)
	if err != nil {
		return err
	}
	date, err := optionalDate(req.TargetDate)
	if err != nil {
		return err
	}
	return s.repo.SetTarget(ctx, goalID, amount, date)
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
