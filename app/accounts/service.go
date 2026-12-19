package accounts

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

type Service struct {
	repository *Repository
}

func NewService(repository *Repository) *Service {
	return &Service{repository: repository}
}

func (s *Service) GetAllAccounts(ownerID *int) ([]AccountDTO, error) {
	return s.repository.GetAllAccounts(ownerID)
}

// GetOpenAccounts returns the open accounts, plus any closed account listed in keepIDs.
func (s *Service) GetOpenAccounts(ownerID *int, keepIDs ...int) ([]AccountDTO, error) {
	all, err := s.repository.GetAllAccounts(ownerID)
	if err != nil {
		return nil, err
	}
	var open []AccountDTO
	for _, a := range all {
		if a.Status != StatusClosed || slices.Contains(keepIDs, a.ID) {
			open = append(open, a)
		}
	}
	return open, nil
}

func (s *Service) GetAccountByAccountNumber(accountNumber string, ownerID int) (*AccountDTO, error) {
	return s.repository.GetAccountByAccountNumber(accountNumber, ownerID)
}

func (s *Service) GetAccountByAccountNumberOtherOwner(accountNumber string, ownerID int) (*AccountDTO, error) {
	return s.repository.GetAccountByAccountNumberOtherOwner(accountNumber, ownerID)
}

func (s *Service) FindAccountNamesByNumberMask(ownerID int, prefix, suffix, currency string) ([]string, error) {
	return s.repository.FindAccountNamesByNumberMask(ownerID, prefix, suffix, currency)
}

func (s *Service) FindAccountNameByNumberCurrency(ownerID int, accountNumber, currency string) (string, error) {
	return s.repository.FindAccountNameByNumberCurrency(ownerID, accountNumber, currency)
}

func (s *Service) FindListedAccount(accountNumber, currency string, senderOwnerID int) (*AccountDTO, error) {
	return s.repository.FindListedAccount(accountNumber, currency, senderOwnerID)
}

func (s *Service) GetAccountNumberByName(name string, ownerID int) (string, error) {
	return s.repository.GetAccountNumberByName(name, ownerID)
}

func (s *Service) GetAccountOwnerID(accountID int) (int, error) {
	return s.repository.GetOwnerID(accountID)
}

func (s *Service) CreateReceivable(
	ctx context.Context,
	name string,
	ownerID int,
) (*Account, error) {

	tx, err := s.repository.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to start transaction: %w", err)
	}

	account, err := s.repository.CreateReceivableAccount(tx, name, ownerID)
	if err != nil {
		if rollbackErr := tx.Rollback(); rollbackErr != nil {
			log.Printf("rollback failed: %v", rollbackErr)
		}

		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("failed to commit receivable account: %w", err)
	}

	return account, nil
}

func validateCreateAccount(req CreateAccountRequest) (name, balance string, creditLimit *string, err error) {
	name = strings.TrimSpace(req.Name)
	if name == "" || utf8.RuneCountInString(name) > 255 {
		return "", "", nil, fmt.Errorf("%w: name is required (max 255 characters)", ErrInvalidInput)
	}
	if req.AccountGroupID <= 0 {
		return "", "", nil, fmt.Errorf("%w: account group is required", ErrInvalidInput)
	}

	balance = "0.00"
	if strings.TrimSpace(req.InitialBalance) != "" {
		if balance, err = NormalizeAmount(req.InitialBalance); err != nil {
			return "", "", nil, err
		}
	}

	if strings.TrimSpace(req.CreditLimit) != "" {
		cl, err := NormalizeAmount(req.CreditLimit)
		if err != nil {
			return "", "", nil, err
		}
		if strings.HasPrefix(cl, "-") {
			return "", "", nil, fmt.Errorf("%w: credit limit cannot be negative", ErrInvalidInput)
		}
		creditLimit = &cl
	}
	return name, balance, creditLimit, nil
}

func (s *Service) CreateAccount(ctx context.Context, req CreateAccountRequest) (*Account, error) {
	name, balance, creditLimit, err := validateCreateAccount(req)
	if req.OwnerID <= 0 {
		return nil, fmt.Errorf("%w: owner is required", ErrInvalidInput)
	}
	if err != nil {
		return nil, err
	}
	currency := strings.ToUpper(strings.TrimSpace(req.Currency))
	if currency == "" {
		currency = CurrencyIDR
	}
	if !currencyPattern.MatchString(currency) {
		return nil, fmt.Errorf("%w: currency must be a 3-letter code such as IDR or USD", ErrInvalidInput)
	}
	number, err := normalizeAccountNumber(req.AccountNumber)
	if err != nil {
		return nil, err
	}

	tx, err := s.repository.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to start transaction: %w", err)
	}
	defer tx.Rollback() // no-op after a successful Commit

	ok, err := s.repository.AccountGroupExists(tx, req.AccountGroupID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%w: account group %d does not exist", ErrInvalidInput, req.AccountGroupID)
	}

	taken, err := s.repository.AccountNameExists(tx, name, req.OwnerID, 0)
	if err != nil {
		return nil, err
	}
	if taken {
		return nil, fmt.Errorf("%w: an account named %q already exists", ErrInvalidInput, name)
	}

	if err := s.checkAccountNumber(tx, number, currency, req.OwnerID, 0); err != nil {
		return nil, err
	}
	account, err := s.repository.CreateAccount(tx, name, req.AccountGroupID, balance, creditLimit, req.OwnerID, currency, number)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("failed to commit account: %w", err)
	}
	return account, nil
}

var (
	currencyPattern      = regexp.MustCompile(`^[A-Z]{3}$`)
	accountNumberPattern = regexp.MustCompile(`^[0-9A-Za-z]{1,20}$`)
)

// normalizeAccountNumber drops spaces and dashes; the Gmail import compares plain numbers.
func normalizeAccountNumber(s string) (string, error) {
	s = strings.NewReplacer(" ", "", "-", "").Replace(s)
	if s != "" && !accountNumberPattern.MatchString(s) {
		return "", fmt.Errorf("%w: account number must be at most 20 digits or letters", ErrInvalidInput)
	}
	return s, nil
}

// checkAccountNumber rejects a number the owner already uses in this currency, because the Gmail
// import matches transfers by number.
func (s *Service) checkAccountNumber(tx *sql.Tx, number, currency string, ownerID, exceptID int) error {
	if number == "" {
		return nil
	}
	taken, err := s.repository.AccountNumberExists(tx, number, currency, ownerID, exceptID)
	if err != nil {
		return err
	}
	if taken {
		return fmt.Errorf("%w: another %s account of this owner already has this account number", ErrInvalidInput, currency)
	}
	return nil
}

func (s *Service) ListAccountConfig(ownerID *int) ([]AccountConfigRow, error) {
	return s.repository.ListAccountConfig(ownerID)
}

// UpdateAccount changes an account's details. Balance, owner and currency stay as they are.
func (s *Service) UpdateAccount(ctx context.Context, id int, req UpdateAccountRequest) error {
	if id <= 0 {
		return fmt.Errorf("%w: invalid account id", ErrInvalidInput)
	}
	name, _, creditLimit, err := validateCreateAccount(CreateAccountRequest{
		Name: req.Name, AccountGroupID: req.AccountGroupID, CreditLimit: req.CreditLimit,
	})
	if err != nil {
		return err
	}
	if req.Status != StatusOpen && req.Status != StatusClosed {
		return fmt.Errorf("%w: status must be open or closed", ErrInvalidInput)
	}
	number, err := normalizeAccountNumber(req.AccountNumber)
	if err != nil {
		return err
	}

	tx, err := s.repository.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to start transaction: %w", err)
	}
	defer tx.Rollback() // no-op after a successful Commit

	old, err := s.repository.LockAccountConfig(tx, id)
	if err != nil {
		return err
	}
	if name != old.Name {
		if IsImportName(old.Name) {
			return fmt.Errorf("%w: %q cannot be renamed because the Gmail import finds it by name", ErrInvalidInput, old.Name)
		}
		taken, err := s.repository.AccountNameExists(tx, name, old.OwnerID, id)
		if err != nil {
			return err
		}
		if taken {
			return fmt.Errorf("%w: an account named %q already exists", ErrInvalidInput, name)
		}
	}
	if number != old.AccountNumber {
		if err := s.checkAccountNumber(tx, number, old.Currency, old.OwnerID, id); err != nil {
			return err
		}
	}
	ok, err := s.repository.AccountGroupExists(tx, req.AccountGroupID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: account group %d does not exist", ErrInvalidInput, req.AccountGroupID)
	}

	if err := s.repository.UpdateAccount(tx, id, name, req.AccountGroupID, number, creditLimit, req.Status); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit account update: %w", err)
	}
	return nil
}
