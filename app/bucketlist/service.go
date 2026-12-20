package bucketlist

import (
	"context"
	"fmt"
	"math/big"
	"strings"
	"time"

	"drfin/app/accounts"
	"drfin/app/assets"
)

// soonDays is how close a planned date must be to count as "soon will buy".
const soonDays = 60

const dateLayout = "2006-01-02"

type Service struct {
	repo   *Repository
	assets *assets.Service
}

func NewService(repo *Repository, assetsService *assets.Service) *Service {
	return &Service{repo: repo, assets: assetsService}
}

// List returns the bucket list with its savings plan. Goals are shared, so progress
// counts every owner's money even when one owner is selected.
func (s *Service) List(ctx context.Context, ownerID *int) (Page, error) {
	items, err := s.repo.List(ctx, ownerID)
	if err != nil {
		return Page{}, err
	}
	goals, err := s.assets.ListGoals(ctx, nil)
	if err != nil {
		return Page{}, err
	}
	return buildPage(items, goals.Goals, time.Now())
}

func buildPage(items []Item, goals []assets.Goal, now time.Time) (Page, error) {
	page := Page{Items: items, Goals: []GoalOption{}}
	byID := map[int]assets.Goal{}
	for _, g := range goals {
		byID[g.ID] = g
		page.Goals = append(page.Goals, GoalOption{ID: g.ID, Name: g.Name})
	}

	dueSoon, toSave, monthly, waiting := new(big.Rat), new(big.Rat), new(big.Rat), new(big.Rat)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	for n := range items {
		i := &items[n]
		if i.ClosedOn != "" {
			continue
		}
		var date time.Time
		if i.TargetDate != "" {
			var err error
			if date, err = time.Parse(dateLayout, i.TargetDate); err != nil {
				return Page{}, fmt.Errorf("could not parse target date: %w", err)
			}
			i.DaysLeft = int(date.Sub(today).Hours() / 24)
			i.Soon = i.DaysLeft <= soonDays
		}

		saved := new(big.Rat)
		if g, ok := byID[i.GoalID]; ok {
			var err error
			if saved, err = amount(g.Total); err != nil {
				return Page{}, err
			}
			i.GoalName, i.Saved = g.Name, g.Total
		}
		if i.Price == "" {
			page.Unpriced++
			continue
		}
		price, err := amount(i.Price)
		if err != nil {
			return Page{}, err
		}
		if i.Saved != "" {
			percent := new(big.Rat).Quo(saved, price)
			i.Percent = percent.Mul(percent, big.NewRat(100, 1)).FloatString(1)
		}
		if i.Soon {
			dueSoon.Add(dueSoon, price)
		}
		if i.Stage == StageWaiting {
			waiting.Add(waiting, price)
			continue
		}

		remaining := new(big.Rat).Sub(price, saved)
		if remaining.Sign() < 0 {
			remaining = new(big.Rat)
		}
		i.Remaining = remaining.FloatString(2)
		toSave.Add(toSave, remaining)
		if remaining.Sign() > 0 && i.TargetDate != "" && i.DaysLeft >= 0 {
			perMonth := monthlyAmount(remaining, today, date)
			i.Monthly = perMonth.FloatString(2)
			monthly.Add(monthly, perMonth)
		}
	}
	page.DueSoon = dueSoon.FloatString(2)
	page.ToSave = toSave.FloatString(2)
	page.Monthly = monthly.FloatString(2)
	page.Waiting = waiting.FloatString(2)
	return page, nil
}

// monthlyAmount spreads an amount over the calendar months until date, at least 1,
// rounded up to the cent. Same rule as the savings plan of a goal.
func monthlyAmount(remaining *big.Rat, today, date time.Time) *big.Rat {
	months := max(1, (date.Year()-today.Year())*12+int(date.Month())-int(today.Month()))
	cents := new(big.Rat).Mul(remaining, big.NewRat(100, int64(months)))
	up, rest := new(big.Int).QuoRem(cents.Num(), cents.Denom(), new(big.Int))
	if rest.Sign() > 0 {
		up.Add(up, big.NewInt(1))
	}
	return new(big.Rat).SetFrac(up, big.NewInt(100))
}

func amount(s string) (*big.Rat, error) {
	v, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, fmt.Errorf("could not parse amount %q", s)
	}
	return v, nil
}

func (s *Service) Create(ctx context.Context, req ItemRequest) (int, error) {
	row, err := validate(req)
	if err != nil {
		return 0, err
	}
	return s.repo.Create(ctx, row)
}

func (s *Service) Update(ctx context.Context, id int, req ItemRequest) error {
	row, err := validate(req)
	if err != nil {
		return err
	}
	return s.repo.Update(ctx, id, row)
}

// SetStage marks an item bought or dropped, or reopens it. No transaction is created.
func (s *Service) SetStage(ctx context.Context, id int, stage string) error {
	switch stage {
	case StageSaving, StageWaiting:
		return s.repo.SetStage(ctx, id, stage, false)
	case StageBought, StageDropped:
		return s.repo.SetStage(ctx, id, stage, true)
	}
	return fmt.Errorf("%w: unknown status", accounts.ErrInvalidInput)
}

func validate(req ItemRequest) (itemRow, error) {
	row := itemRow{Name: strings.TrimSpace(req.Name), Category: req.Category, Stage: req.Stage}
	if row.Name == "" || len([]rune(row.Name)) > 255 {
		return row, fmt.Errorf("%w: name is required (max 255 characters)", accounts.ErrInvalidInput)
	}
	switch req.Category {
	case "Holiday", "Priority", "Nice to have":
	default:
		return row, fmt.Errorf("%w: unknown category", accounts.ErrInvalidInput)
	}
	if req.Stage != StageSaving && req.Stage != StageWaiting {
		return row, fmt.Errorf("%w: unknown status", accounts.ErrInvalidInput)
	}
	if req.OwnerID < 0 || req.GoalID < 0 {
		return row, fmt.Errorf("%w: unknown goal or owner", accounts.ErrInvalidInput)
	}
	if req.OwnerID > 0 {
		row.OwnerID = &req.OwnerID
	}
	if req.GoalID > 0 {
		row.GoalID = &req.GoalID
	}
	if strings.TrimSpace(req.Price) != "" {
		price, err := accounts.NormalizeAmount(req.Price)
		if err != nil {
			return row, err
		}
		if strings.HasPrefix(price, "-") || price == "0.00" {
			return row, fmt.Errorf("%w: price must be above 0", accounts.ErrInvalidInput)
		}
		row.Price = &price
	}
	if req.TargetDate != "" {
		if _, err := time.Parse(dateLayout, req.TargetDate); err != nil {
			return row, fmt.Errorf("%w: date must be YYYY-MM-DD", accounts.ErrInvalidInput)
		}
		row.TargetDate = &req.TargetDate
	}
	if note := strings.TrimSpace(req.Note); note != "" {
		if len([]rune(note)) > 1000 {
			return row, fmt.Errorf("%w: note is too long (max 1000 characters)", accounts.ErrInvalidInput)
		}
		row.Note = &note
	}
	return row, nil
}
