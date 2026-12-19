package gmail

import (
	"context"
	"database/sql"
	"drfin/app/accounts"
	"drfin/app/transactions"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
)

// handleBCAToBlu imports a "Transfer to BLU BY BCA DIGITAL" email. A beneficiary number listed in
// accounts, of any owner, makes it a Transfer plus an Expense for the fee: accounts in the same
// currency cannot send and receive different amounts. Any other number is one Expense with the fee.
func (s *Service) handleBCAToBlu(ctx context.Context, data *GmailExtractedData, m map[string]string, tradeDate time.Time) error {
	// Validate everything before writing.
	amount, err := parseCurrencyAmount(m["Amount"], accounts.CurrencyIDR)
	if err != nil {
		return fmt.Errorf("BCA transfer to blu: %w", err)
	}
	fee := new(big.Float)
	if text := strings.TrimSpace(m["Fee"]); text != "" && text != "-" && text != "IDR 0.00" {
		if fee, err = parseCurrencyAmount(text, accounts.CurrencyIDR); err != nil {
			return fmt.Errorf("BCA transfer to blu: fee: %w", err)
		}
	}
	number := strings.TrimSpace(m["Beneficiary Account No."])
	if number == "" {
		return fmt.Errorf("BCA transfer to blu: missing beneficiary account")
	}
	listed, err := s.accountService.FindListedAccount(number, accounts.CurrencyIDR, data.OwnerID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	account, err := s.accountForVirtualAccount(data.OwnerID, m["Source of Fund"])
	if err != nil {
		return fmt.Errorf("BCA transfer to blu: %w", err)
	}

	name := strings.TrimSpace(m["Beneficiary Name"])
	dto := &transactions.CreateTransactionDTO{
		TradeDate:   tradeDate,
		Type:        "Expense",
		Category:    "Unknown",
		Account:     account,
		Amount:      amount,
		Description: "Transfer ke " + name,
		Status:      "Waiting",
		Source:      "Email",
	}
	if listed == nil {
		dto.Amount = new(big.Float).Add(amount, fee)
		return s.saveTransaction(ctx, data, dto)
	}

	// The fee goes first so the email record ends up linked to the Transfer.
	if fee.Sign() > 0 {
		feeDTO := *dto
		feeDTO.Amount = fee
		feeDTO.Description = "Biaya transfer ke " + name
		if err := s.saveTransaction(ctx, data, &feeDTO); err != nil {
			return err
		}
	}
	dto.Type = "Transfer"
	dto.AccountDest = listed.Name
	dto.AccountDestOwnerID = listed.OwnerID
	return s.saveTransaction(ctx, data, dto)
}
