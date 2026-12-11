package categoryrules

import (
	"context"
	"drfin/app/categories"
	"drfin/app/transactions"
	"errors"
	"fmt"
	"strings"
)

var ErrInvalidRule = errors.New("invalid rule")

const unknownCategory = "Unknown"

type Service struct {
	repository         *Repository
	categoryService    *categories.Service
	transactionService *transactions.Service
}

func NewService(repository *Repository, categoryService *categories.Service, transactionService *transactions.Service) *Service {
	return &Service{repository: repository, categoryService: categoryService, transactionService: transactionService}
}

func (s *Service) List(ctx context.Context) ([]Record, error) {
	return s.repository.List(ctx)
}

func (s *Service) Create(ctx context.Context, x Record) error {
	if err := s.validate(&x); err != nil {
		return err
	}
	return s.repository.Create(ctx, x)
}

func (s *Service) Update(ctx context.Context, x Record) error {
	if err := s.validate(&x); err != nil {
		return err
	}
	return s.repository.Update(ctx, x)
}

func (s *Service) Delete(ctx context.Context, id int) error {
	return s.repository.Delete(ctx, id)
}

func (s *Service) validate(x *Record) error {
	x.Pattern = strings.TrimSpace(x.Pattern)
	switch x.Field {
	case "description", "merchant_pan", "dest_account":
	default:
		return fmt.Errorf("%w: unknown match field", ErrInvalidRule)
	}
	if x.Type != "contains" && x.Type != "exact" {
		return fmt.Errorf("%w: unknown match type", ErrInvalidRule)
	}
	// A pattern without letters or digits would never match anything.
	if Normalize(x.Pattern) == "" {
		return fmt.Errorf("%w: pattern needs letters or digits", ErrInvalidRule)
	}
	all, err := s.categoryService.GetAllCategories()
	if err != nil {
		return err
	}
	for _, c := range all {
		if c.ID == x.CategoryID && c.Name != unknownCategory {
			return nil
		}
	}
	return fmt.Errorf("%w: choose a category", ErrInvalidRule)
}

// Proposal is an Unknown Expense together with the category the active rules give it.
type Proposal struct {
	Transaction transactions.TransactionDTO
	CategoryID  int
	Category    string
}

// Preview matches the active rules against Unknown Expenses without changing anything.
// Only description rules can match: merchant PAN and destination account are not stored.
func (s *Service) Preview(ctx context.Context, ownerID *int) ([]Proposal, error) {
	rules, err := s.repository.LoadActive(ctx)
	if err != nil {
		return nil, err
	}
	categoryIDs := make(map[string]int, len(rules))
	for _, r := range rules {
		categoryIDs[r.Category] = r.CategoryID
	}
	days, err := s.transactionService.GetAllTransactions(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	var proposals []Proposal
	for _, day := range days {
		for _, t := range day.Transactions {
			if t.Type.Name != "Expense" || t.Category.Name != unknownCategory {
				continue
			}
			name, ok := Match(rules, Keys{Description: t.Description})
			if !ok || name == unknownCategory {
				continue
			}
			proposals = append(proposals, Proposal{Transaction: t, CategoryID: categoryIDs[name], Category: name})
		}
	}
	return proposals, nil
}

// ApplyResult reports one run. RunID is 0 when nothing changed.
type ApplyResult struct {
	RunID   int `json:"run_id"`
	Updated int `json:"updated"`
	Skipped int `json:"skipped"`
}

// Apply saves and logs the previewed changes that the rules still propose.
func (s *Service) Apply(ctx context.Context, ownerID *int, previewed []transactions.CategoryChange) (ApplyResult, error) {
	proposals, err := s.Preview(ctx, ownerID)
	if err != nil {
		return ApplyResult{}, err
	}
	wanted := make(map[transactions.CategoryChange]bool, len(previewed))
	for _, c := range previewed {
		wanted[c] = true
	}
	var changes []transactions.CategoryChange
	for _, p := range proposals {
		c := transactions.CategoryChange{TransactionID: p.Transaction.ID, CategoryID: p.CategoryID}
		if wanted[c] {
			changes = append(changes, c)
		}
	}
	runID, updated, err := s.transactionService.CategorizeUnknown(ctx, ownerID, changes)
	if err != nil {
		return ApplyResult{}, err
	}
	return ApplyResult{RunID: runID, Updated: updated, Skipped: len(wanted) - updated}, nil
}
