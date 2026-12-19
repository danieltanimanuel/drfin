package accounts

import (
	"database/sql"
	"drfin/app/accountgroups"
	"fmt"
	"log"
	"math/big"
)

type Repository struct {
	db *sql.DB
}

func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

func parseBigFloat(value interface{}) (*big.Float, error) {
	var str string

	switch v := value.(type) {
	case string:
		str = v
	case []byte:
		str = string(v)
	default:
		return nil, nil // or return an error if you prefer strict handling
	}

	f, _, err := big.ParseFloat(str, 10, 256, big.ToNearestEven)
	if err != nil {
		return nil, err
	}
	return f, nil
}

func (r *Repository) GetAllAccounts(ownerID *int) ([]AccountDTO, error) {
	rows, err := r.db.Query(`
		SELECT a.id, a.name, a.balance, a.account_group_id, a.status, a.inserted_at, a.closed_at, a.credit_limit, a.owner_id, a.currency,
				 ag.name
		FROM accounts a
		LEFT JOIN account_groups ag ON a.account_group_id = ag.id
		WHERE ($1::int IS NULL OR a.owner_id = $1)
		ORDER BY id ASC`, ownerID)
	if err != nil {
		log.Printf("Error fetching accounts: %v", err)
		return nil, fmt.Errorf("could not retrieve accounts: %v", err)
	}
	defer rows.Close()

	var accounts []AccountDTO
	for rows.Next() {
		var account AccountDTO
		var accountGroup accountgroups.AccountGroup
		var balance, creditLimit []byte
				if err := rows.Scan(&account.ID, &account.Name, &balance, &accountGroup.ID, &account.Status, &account.InsertedAt, &account.ClosedAt, &creditLimit, &account.OwnerID, &account.Currency, &accountGroup.Name); err != nil {
			log.Printf("Error scanning row: %v", err)
			return nil, fmt.Errorf("could not scan row: %v", err)
		}
		account.AccountGroup = accountGroup
		account.Balance, _, err = new(big.Float).Parse(string(balance), 10)
		if err != nil {
			return nil, fmt.Errorf("could not parse balance: %v", err)
		}

		if creditLimit != nil {
			account.CreditLimit, _, err = new(big.Float).Parse(string(creditLimit), 10)
			if err != nil {
				return nil, fmt.Errorf("could not parse credit limit: %v", err)
			}
		}
		accounts = append(accounts, account)
	}
	if err := rows.Err(); err != nil {
		log.Printf("Error iterating rows: %v", err)
		return nil, fmt.Errorf("error iterating rows: %v", err)
	}

	return accounts, nil
}

func (r *Repository) AddAccountBalance(tx *sql.Tx, accountID int, amount *big.Float) error {
	query := `
		UPDATE accounts
		SET balance = balance + $1
		WHERE id = $2
		RETURNING balance`

	return r.updateAccountBalance(tx, query, accountID, amount)
}

func (r *Repository) SubstractAccountBalance(tx *sql.Tx, accountID int, amount *big.Float) error {
	query := `
		UPDATE accounts
		SET balance = balance - $1
		WHERE id = $2
		RETURNING balance`

	return r.updateAccountBalance(tx, query, accountID, amount)
}

func (r *Repository) updateAccountBalance(tx *sql.Tx, query string, accountID int, amount *big.Float) error {
	var newBalance float64
	err := tx.QueryRow(query, amount.Text('f', 2), accountID).Scan(&newBalance)
	if err != nil {
		log.Printf("failed to update account balance: %v", err)
		return fmt.Errorf("failed to update account balance: %v", err)
	}
	return nil
}

func (r *Repository) GetAccountByName(name string, ownerID int) (*Account, error) {
	var c Account
	err := r.db.QueryRow(`SELECT id, name FROM accounts WHERE name = $1 AND owner_id = $2`, name, ownerID).
		Scan(&c.ID, &c.Name)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("accounts with name %s not found", name)
		}
		log.Printf("Error fetching Account by name: %v", err)
		return nil, fmt.Errorf("could not retrieve Account: %v", err)
	}
	return &c, nil
}

// GetAccountByAccountNumber finds the owner's IDR account with this number. A Pocket Valas
// shares the number of its main account, so every lookup by number alone is IDR only.
func (r *Repository) GetAccountByAccountNumber(accountNumber string, ownerID int) (*AccountDTO, error) {
	var account AccountDTO
	err := r.db.QueryRow(`SELECT name, account_number FROM accounts WHERE account_number = $1 AND owner_id = $2 AND currency = 'IDR'`, accountNumber, ownerID).
		Scan(&account.Name, &account.AccountNumber)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, err
		}
		log.Printf("Error fetching Account by account_number: %v", err)
		return nil, fmt.Errorf("could not retrieve account_number: %v", err)
	}
	return &account, nil
}

// FindAccountNameByNumberCurrency returns the name of the owner's account with this number
// and currency, or sql.ErrNoRows.
func (r *Repository) FindAccountNameByNumberCurrency(ownerID int, accountNumber, currency string) (string, error) {
	var name string
	err := r.db.QueryRow(`SELECT name FROM accounts
		WHERE owner_id = $1 AND account_number = $2 AND currency = $3
		ORDER BY id LIMIT 1`, ownerID, accountNumber, currency).Scan(&name)
	if err != nil {
		return "", fmt.Errorf("could not find account by number and currency: %w", err)
	}
	return name, nil
}

// FindListedAccount finds the account with this number among all owners, or sql.ErrNoRows when
// the number is not listed. The sender's own accounts come first, then the one in currency; the
// returned account can be in another currency when the number has none in the wanted one.
func (r *Repository) FindListedAccount(accountNumber, currency string, senderOwnerID int) (*AccountDTO, error) {
	var account AccountDTO
	err := r.db.QueryRow(`SELECT name, owner_id, currency FROM accounts
		WHERE account_number = $1 AND account_number <> ''
		ORDER BY (owner_id = $3) DESC, (currency = $2) DESC, id LIMIT 1`, accountNumber, currency, senderOwnerID).
		Scan(&account.Name, &account.OwnerID, &account.Currency)
	if err != nil {
		return nil, fmt.Errorf("could not find listed account: %w", err)
	}
	return &account, nil
}

// GetAccountNumberByName returns the account number of the owner's account with this name.
func (r *Repository) GetAccountNumberByName(name string, ownerID int) (string, error) {
	var number string
	err := r.db.QueryRow(`SELECT COALESCE(account_number, '') FROM accounts WHERE name = $1 AND owner_id = $2`, name, ownerID).Scan(&number)
	if err != nil {
		return "", fmt.Errorf("could not read account number: %w", err)
	}
	return number, nil
}

func (r *Repository) GetCurrency(tx *sql.Tx, accountID int) (string, error) {
	var currency string
	if err := tx.QueryRow(`SELECT currency FROM accounts WHERE id = $1`, accountID).Scan(&currency); err != nil {
		return "", fmt.Errorf("could not read account currency: %w", err)
	}
	return currency, nil
}

// FindAccountNamesByNumberMask returns the names of the owner's open accounts in currency whose
// account_number starts with prefix (4 digits) and ends with suffix (2 digits).
func (r *Repository) FindAccountNamesByNumberMask(ownerID int, prefix, suffix, currency string) ([]string, error) {
	rows, err := r.db.Query(`SELECT name FROM accounts
		WHERE owner_id = $1 AND status = 'O' AND currency = $4
		  AND LEFT(account_number, 4) = $2 AND RIGHT(account_number, 2) = $3
		ORDER BY id`, ownerID, prefix, suffix, currency)
	if err != nil {
		log.Printf("Error fetching accounts by number mask: %v", err)
		return nil, fmt.Errorf("could not retrieve accounts by number mask: %v", err)
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("could not scan account name: %v", err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating rows: %v", err)
	}
	return names, nil
}

// GetAccountByAccountNumberOtherOwner finds an account with this number that
// belongs to an owner other than ownerID. Used for cross-owner transfers.
func (r *Repository) GetAccountByAccountNumberOtherOwner(accountNumber string, ownerID int) (*AccountDTO, error) {
	var account AccountDTO
	err := r.db.QueryRow(`SELECT name, account_number, owner_id FROM accounts WHERE account_number = $1 AND owner_id <> $2 AND currency = 'IDR' ORDER BY id LIMIT 1`, accountNumber, ownerID).
		Scan(&account.Name, &account.AccountNumber, &account.OwnerID)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, err
		}
		log.Printf("Error fetching Account by account_number (other owner): %v", err)
		return nil, fmt.Errorf("could not retrieve account_number: %v", err)
	}
	return &account, nil
}

func (r *Repository) GetOwnerID(accountID int) (int, error) {
	var ownerID int
	err := r.db.QueryRow(`SELECT owner_id FROM accounts WHERE id = $1`, accountID).Scan(&ownerID)
	if err == sql.ErrNoRows {
		return 0, fmt.Errorf("%w: id %d", ErrAccountNotFound, accountID)
	}
	if err != nil {
		return 0, fmt.Errorf("could not read account owner: %w", err)
	}
	return ownerID, nil
}

func (r *Repository) CreateReceivableAccount(
    tx *sql.Tx,
    name string,
	ownerID int,
) (*Account, error) {

    const loanAccountGroupID = 7

    var account Account

    err := tx.QueryRow(`
        INSERT INTO accounts (
            name,
            balance,
            account_group_id,
            status,
            inserted_at,
			owner_id
        )
        VALUES ($1, 0, $2, 'O', NOW(), $3)
        RETURNING id, name
    `,
        name,
        loanAccountGroupID,
		ownerID,
    ).Scan(
        &account.ID,
        &account.Name,
		
    )

    if err != nil {
        return nil, fmt.Errorf(
            "could not create receivable account: %w",
            err,
        )
    }

    return &account, nil
}

func (r *Repository) AccountGroupExists(tx *sql.Tx, id int) (bool, error) {
	var exists bool
	err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM account_groups WHERE id = $1)`, id).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("could not check account group: %w", err)
	}
	return exists, nil
}

// AccountNameExists ignores the account exceptID (0 = none), so an account can keep its own name.
func (r *Repository) AccountNameExists(tx *sql.Tx, name string, ownerID, exceptID int) (bool, error) {
	var exists bool
	err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM accounts WHERE LOWER(name) = LOWER($1) AND owner_id = $2 AND id <> $3)`, name, ownerID, exceptID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("could not check account name: %w", err)
	}
	return exists, nil
}

func (r *Repository) CreateAccount(tx *sql.Tx, name string, groupID int, balance string, creditLimit *string, ownerID int, currency, accountNumber string) (*Account, error) {
	var account Account
	err := tx.QueryRow(`
		INSERT INTO accounts (name, balance, account_group_id, status, inserted_at, credit_limit, owner_id, currency, account_number)
		VALUES ($1, $2::numeric, $3, 'O', NOW(), $4::numeric, $5, $6, NULLIF($7, ''))
		RETURNING id, name`,
		name, balance, groupID, creditLimit, ownerID, currency, accountNumber,
	).Scan(&account.ID, &account.Name)
	if err != nil {
		return nil, fmt.Errorf("could not create account: %w", err)
	}
	return &account, nil
}

// LockAndDiffBalance locks the account row and returns its current balance and
// (newBalance - currentBalance), both computed by Postgres as numeric.
func (r *Repository) LockAndDiffBalance(tx *sql.Tx, accountID int, newBalance string) (oldBalance, delta string, err error) {
	err = tx.QueryRow(`
		SELECT balance::text, ($2::numeric - balance)::text
		FROM accounts
		WHERE id = $1
		FOR UPDATE`, accountID, newBalance).Scan(&oldBalance, &delta)
	if err == sql.ErrNoRows {
		return "", "", fmt.Errorf("%w: id %d", ErrAccountNotFound, accountID)
	}
	if err != nil {
		log.Printf("Error locking account balance: %v", err)
		return "", "", fmt.Errorf("could not read account balance: %w", err)
	}
	return oldBalance, delta, nil
}

func (r *Repository) SetAccountBalance(tx *sql.Tx, accountID int, balance string) error {
	_, err := tx.Exec(`UPDATE accounts SET balance = $1::numeric WHERE id = $2`, balance, accountID)
	if err != nil {
		return fmt.Errorf("could not set account balance: %w", err)
	}
	return nil
}

// ListAccountConfig returns every account, open and closed, of one owner (nil = all owners).
func (r *Repository) ListAccountConfig(ownerID *int) ([]AccountConfigRow, error) {
	rows, err := r.db.Query(`
		SELECT a.id, a.name, COALESCE(a.account_number, ''), a.balance::text, COALESCE(a.account_group_id, 0),
		       COALESCE(ag.name, ''), a.status, COALESCE(a.credit_limit::text, ''), a.owner_id, a.currency
		FROM accounts a
		LEFT JOIN account_groups ag ON ag.id = a.account_group_id
		WHERE ($1::int IS NULL OR a.owner_id = $1)
		ORDER BY a.owner_id, a.status DESC, a.account_group_id, LOWER(a.name)`, ownerID)
	if err != nil {
		return nil, fmt.Errorf("could not list accounts: %w", err)
	}
	defer rows.Close()

	var list []AccountConfigRow
	for rows.Next() {
		var a AccountConfigRow
		var balance string
		if err := rows.Scan(&a.ID, &a.Name, &a.AccountNumber, &balance, &a.AccountGroupID,
			&a.GroupName, &a.Status, &a.CreditLimitRaw, &a.OwnerID, &a.Currency); err != nil {
			return nil, fmt.Errorf("could not scan account: %w", err)
		}
		if a.Balance, err = parseBigFloat(balance); err != nil {
			return nil, fmt.Errorf("could not parse balance: %w", err)
		}
		if a.CreditLimitRaw != "" {
			if a.CreditLimit, err = parseBigFloat(a.CreditLimitRaw); err != nil {
				return nil, fmt.Errorf("could not parse credit limit: %w", err)
			}
		}
		list = append(list, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating accounts: %w", err)
	}
	return list, nil
}

// LockAccountConfig locks the account row and returns the fields an update is checked against.
func (r *Repository) LockAccountConfig(tx *sql.Tx, id int) (AccountConfigRow, error) {
	a := AccountConfigRow{ID: id}
	err := tx.QueryRow(`
		SELECT name, COALESCE(account_number, ''), owner_id, currency
		FROM accounts WHERE id = $1 FOR UPDATE`, id).Scan(&a.Name, &a.AccountNumber, &a.OwnerID, &a.Currency)
	if err == sql.ErrNoRows {
		return a, fmt.Errorf("%w: id %d", ErrAccountNotFound, id)
	}
	if err != nil {
		return a, fmt.Errorf("could not read account: %w", err)
	}
	return a, nil
}

// AccountNumberExists reports whether the owner has another account (id <> exceptID) with this
// number and currency. A Pocket Valas shares its main account's number in another currency.
func (r *Repository) AccountNumberExists(tx *sql.Tx, number, currency string, ownerID, exceptID int) (bool, error) {
	var exists bool
	err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM accounts
		WHERE account_number = $1 AND currency = $2 AND owner_id = $3 AND id <> $4)`,
		number, currency, ownerID, exceptID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("could not check account number: %w", err)
	}
	return exists, nil
}

// UpdateAccount writes the editable fields. It never touches balance, owner or currency.
func (r *Repository) UpdateAccount(tx *sql.Tx, id int, name string, groupID int, number string, creditLimit *string, status string) error {
	_, err := tx.Exec(`
		UPDATE accounts
		SET name = $2, account_group_id = $3, account_number = NULLIF($4, ''), credit_limit = $5::numeric,
		    status = $6::varchar,
		    closed_at = CASE WHEN $6::varchar = 'C' THEN COALESCE(closed_at, NOW()) END
		WHERE id = $1`, id, name, groupID, number, creditLimit, status)
	if err != nil {
		return fmt.Errorf("could not update account: %w", err)
	}
	return nil
}
