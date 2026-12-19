package gmail

import (
	"context"
	"database/sql"
	"drfin/app/accounts"
	"drfin/app/transactions"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"
)

const valasAccountPfx = "Pocket Valas "

// currencyRe matches the code in a value such as "USD - United States Dollar".
var currencyRe = regexp.MustCompile(`^([A-Z]{3})\b`)

// currencyCode returns the 3-letter code of a BCA currency field, or "" when there is none.
func currencyCode(field string) string {
	m := currencyRe.FindStringSubmatch(strings.TrimSpace(field))
	if m == nil {
		return ""
	}
	return m[1]
}

// transferCurrencies returns the currencies a "Transfer to BCA Account" email moves money from and
// to. The target is in "Target Currency" or "Transfer Currency", depending on the layout. Emails
// without currency fields are rupiah transfers.
func transferCurrencies(m map[string]string) (source, target string, err error) {
	source = accounts.CurrencyIDR
	if field := strings.TrimSpace(m["Source Currency"]); field != "" {
		if source = currencyCode(field); source == "" {
			return "", "", fmt.Errorf("unrecognized source currency")
		}
	}
	field := strings.TrimSpace(m["Target Currency"])
	if field == "" {
		field = strings.TrimSpace(m["Transfer Currency"])
	}
	if field == "" {
		return source, source, nil
	}
	if target = currencyCode(field); target == "" {
		return "", "", fmt.Errorf("unrecognized target currency")
	}
	return source, target, nil
}

// parseCurrencyAmount parses "USD 698.50" and requires the prefix to be currency.
func parseCurrencyAmount(text, currency string) (*big.Float, error) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, currency+" ") { // also guards ParseAmount, which slices the string
		return nil, fmt.Errorf("amount is missing or not in %s", currency)
	}
	amount, ok := ParseAmount(text, EmailTitleTransaksiBCA)
	if !ok || amount.Sign() <= 0 {
		return nil, fmt.Errorf("invalid %s amount", currency)
	}
	return amount, nil
}

// accountForValasSource resolves the paying account in currency. Unlike accountForVirtualAccount
// it never falls back to "Tahapan Gold": an unknown source is an error. A foreign pocket that is
// not listed yet is created at balance 0 when the number matches exactly one IDR account.
func (s *Service) accountForValasSource(ctx context.Context, ownerID int, sourceOfFund, currency string) (string, error) {
	sourceOfFund = strings.TrimSpace(sourceOfFund)
	if sourceOfFund == "" {
		return "", fmt.Errorf("missing source of fund")
	}
	if m := maskedSourceRe.FindStringSubmatch(sourceOfFund); m != nil {
		names, err := s.accountService.FindAccountNamesByNumberMask(ownerID, m[1], m[2], currency)
		if err != nil {
			return "", err
		}
		if len(names) == 0 && currency != accounts.CurrencyIDR {
			return s.createSourcePocket(ctx, ownerID, m[1], m[2], currency)
		}
		if len(names) != 1 {
			return "", fmt.Errorf("source of fund matches %d %s accounts, expected 1", len(names), currency)
		}
		return names[0], nil
	}
	// Text labels such as "TAHAPAN XPRESI" name the rupiah account.
	if name, ok := accountFromSourceOfFund(sourceOfFund); ok && currency == accounts.CurrencyIDR {
		return name, nil
	}
	return "", fmt.Errorf("unrecognized source of fund")
}

// createSourcePocket creates the paying pocket of the IDR account that matches the masked number.
func (s *Service) createSourcePocket(ctx context.Context, ownerID int, prefix, suffix, currency string) (string, error) {
	names, err := s.accountService.FindAccountNamesByNumberMask(ownerID, prefix, suffix, accounts.CurrencyIDR)
	if err != nil {
		return "", err
	}
	if len(names) != 1 {
		return "", fmt.Errorf("source of fund matches no %s account and %d IDR accounts, expected 1", currency, len(names))
	}
	number, err := s.accountService.GetAccountNumberByName(names[0], ownerID)
	if err != nil {
		return "", err
	}
	return s.valasPocket(ctx, ownerID, number, currency)
}

// valasPocket returns the owner's account for this number and currency. When there is none but
// the number is one of the owner's IDR accounts, it creates the pocket of that account at balance 0.
func (s *Service) valasPocket(ctx context.Context, ownerID int, number, currency string) (string, error) {
	name, err := s.accountService.FindAccountNameByNumberCurrency(ownerID, number, currency)
	if err == nil {
		return name, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if _, err := s.accountService.GetAccountByAccountNumber(number, ownerID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", fmt.Errorf("beneficiary account is not one of this owner's accounts")
		}
		return "", err
	}
	created, err := s.accountService.CreateAccount(ctx, accounts.CreateAccountRequest{
		Name:           valasAccountPfx + currency,
		AccountGroupID: pocketAccountGroupID,
		OwnerID:        ownerID,
		Currency:       currency,
		AccountNumber:  number,
	})
	if err != nil {
		return "", fmt.Errorf("create pocket: %w", err)
	}
	return created.Name, nil
}

// handleBCATransfer imports a "Transfer to BCA Account" email in any currency. A beneficiary
// number listed in accounts, of any owner, makes it a Transfer; any other number an Expense.
func (s *Service) handleBCATransfer(ctx context.Context, data *GmailExtractedData, m map[string]string, tradeDate time.Time) error {
	// Validate everything before writing.
	source, target, err := transferCurrencies(m)
	if err != nil {
		return fmt.Errorf("BCA transfer: %w", err)
	}
	received := strings.TrimSpace(m["Transfer Amount"])
	var amount, destAmount *big.Float
	if source == target {
		amount, err = parseCurrencyAmount(received, source)
	} else {
		if value := strings.TrimSpace(m["Target Amount"]); value != "" {
			received = value
		}
		if amount, err = parseCurrencyAmount(m["Amount"], source); err == nil {
			destAmount, err = parseCurrencyAmount(received, target)
		}
	}
	if err != nil {
		return fmt.Errorf("BCA transfer %s to %s: %w", source, target, err)
	}

	rupiahOnly := source == accounts.CurrencyIDR && target == accounts.CurrencyIDR
	number := strings.TrimSpace(m["Beneficiary Account"])
	if number == "" && !rupiahOnly {
		return fmt.Errorf("BCA transfer %s to %s: missing beneficiary account", source, target)
	}
	listed, err := s.accountService.FindListedAccount(number, target, data.OwnerID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	var account string
	if rupiahOnly {
		account, err = s.accountForVirtualAccount(data.OwnerID, m["Source of Fund"])
	} else {
		account, err = s.accountForValasSource(ctx, data.OwnerID, m["Source of Fund"], source)
	}
	if err != nil {
		return fmt.Errorf("BCA transfer %s to %s: %w", source, target, err)
	}

	dto := &transactions.CreateTransactionDTO{
		TradeDate:   tradeDate,
		Type:        "Expense",
		Category:    "Unknown",
		Account:     account,
		Amount:      amount,
		Description: "Transfer ke " + strings.TrimSpace(m["Beneficiary Name"]),
		Status:      "Waiting",
		Source:      "Email",
	}
	if source != target {
		dto.Description += ": " + received
		if rate := strings.TrimSpace(m["Exchange Rate"]); rate != "" {
			dto.Description += " (" + rate + ")"
		}
	}
	if listed == nil {
		return s.saveTransaction(ctx, data, dto)
	}

	dest := listed.Name
	if listed.Currency != target {
		if dest, err = s.valasPocket(ctx, listed.OwnerID, number, target); err != nil {
			return fmt.Errorf("BCA transfer %s to %s: %w", source, target, err)
		}
	}
	if listed.OwnerID == data.OwnerID && dest == account {
		return fmt.Errorf("BCA transfer %s to %s: source and destination are the same", source, target)
	}
	dto.Type = "Transfer"
	dto.AccountDest = dest
	dto.AccountDestOwnerID = listed.OwnerID
	dto.DestAmount = destAmount
	return s.saveTransaction(ctx, data, dto)
}
