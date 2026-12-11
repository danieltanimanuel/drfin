package categories

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// unknownName is looked up by name by Gmail import, adjustments and category rules.
const unknownName = "Unknown"

// maxNameLength matches categories.name varchar(50).
const maxNameLength = 50

var (
	ErrInvalidName   = errors.New("category name must be 1 to 50 characters")
	ErrDuplicateName = errors.New("a category with this name already exists")
	ErrReservedName  = errors.New("the Unknown category cannot be renamed")
	ErrNotFound      = errors.New("category not found")
)

// Service handles the business logic and uses the repository to interact with the database.
type Service struct {
	repository *Repository
}

// NewService creates and returns a new service instance.
func NewService(repository *Repository) *Service {
	return &Service{repository: repository}
}

// GetAllCategories fetches all categories using the repository.
func (s *Service) GetAllCategories() ([]Category, error) {
	return s.repository.GetAllCategories()
}

// GetTransactionTypeByID fetches a transaction type by its ID.
func (s *Service) GetCategoryByID(id int) (*Category, error) {
	return s.repository.GetCategoryByID(id)
}

// CreateTransactionType creates a new transaction type.
func (s *Service) CreateCategory(c Category) (Category, error) {
	c.Name = strings.TrimSpace(c.Name)
	all, err := s.repository.GetAllCategories()
	if err != nil {
		return Category{}, err
	}
	if err := validateName(all, 0, c.Name); err != nil {
		return Category{}, err
	}
	return s.repository.CreateCategory(c)
}

// UpdateTransactionType updates an existing transaction type.
func (s *Service) UpdateCategory(id int, c Category) (Category, error) {
	c.Name = strings.TrimSpace(c.Name)
	all, err := s.repository.GetAllCategories()
	if err != nil {
		return Category{}, err
	}
	current := ""
	for _, existing := range all {
		if existing.ID == id {
			current = existing.Name
		}
	}
	if current == "" {
		return Category{}, ErrNotFound
	}
	if current == unknownName && c.Name != unknownName {
		return Category{}, ErrReservedName
	}
	if err := validateName(all, id, c.Name); err != nil {
		return Category{}, err
	}
	return s.repository.UpdateCategory(id, c)
}

// validateName checks a trimmed name; id is the category being renamed, 0 for a new one.
func validateName(all []Category, id int, name string) error {
	if name == "" || utf8.RuneCountInString(name) > maxNameLength {
		return ErrInvalidName
	}
	for _, existing := range all {
		if existing.ID != id && strings.EqualFold(existing.Name, name) {
			return ErrDuplicateName
		}
	}
	return nil
}

// DeleteTransactionType deletes a transaction type by its ID.
func (s *Service) DeleteCategory(id int) error {
	return s.repository.DeleteCategory(id)
}

func (s *Service) GetBudgets() ([]Budget, error) {
	return s.repository.GetBudgets()
}

func (s *Service) SetBudget(categoryID int, amount string) error {
	return s.repository.SetBudget(categoryID, amount)
}

func (s *Service) DeleteBudget(categoryID int) error {
	return s.repository.DeleteBudget(categoryID)
}