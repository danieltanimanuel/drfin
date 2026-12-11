package gmail

import (
	"context"
	"drfin/app/categoryrules"
	"drfin/app/shared/logdr"
	"drfin/app/transactions"
	"fmt"
	"strings"
)

// isSkippedCurrency reports whether the amount's currency prefix
// (e.g. "MYR" in "MYR 99,47") is one we deliberately do not import yet.
// See "TODO: foreign-currency credit-card transactions" in docs/FEATURES.md.
func isSkippedCurrency(amountText string) bool {
	fields := strings.Fields(amountText)
	if len(fields) == 0 {
		return false
	}
	return strings.EqualFold(fields[0], "MYR")
}

func (s *Service) handleCreditCardBCA(ctx context.Context, data *GmailExtractedData) error {
	logdr.Info("log detail transactions", "detailTransactions", data)
	mapData := toMap(data.DetailTransaction)

	// Skip foreign-currency emails before any parsing so they are not treated as failures.
	if isSkippedCurrency(mapData["Sejumlah"]) {
		return ErrSkipEmail
	}

	tradeDate, err := ParseDate(mapData["Pada Tanggal"], EmailTitleCreditCardBCA)
	if err != nil {
		return err
	}
	amount, ok := ParseAmount(mapData["Sejumlah"], EmailTitleCreditCardBCA)
	if !ok {
		return fmt.Errorf("%f invalid number format", amount)
	}

	dto := &transactions.CreateTransactionDTO{
		TradeDate:   tradeDate,
		Type:        "Expense",
		Category:    "Unknown",
		Account:     "CC BCA",
		Amount:      amount,
		Description: mapData["Merchant / ATM"],
		Status:      "Waiting",
		Source:      "Email",
	}
	s.applyCategory(ctx, dto, categoryrules.Keys{Description: dto.Description})
	return s.saveTransaction(ctx, data, dto)
}

// handleCreditCardBCAReversal cancels the Expense that was reversed. When there is no
// matching Expense it adds a positive Adjustment, because card balances are stored negative.
func (s *Service) handleCreditCardBCAReversal(ctx context.Context, data *GmailExtractedData) error {
	mapData := toMap(data.DetailTransaction)

	if isSkippedCurrency(mapData["Sejumlah"]) {
		return ErrSkipEmail
	}

	reversalDate, err := ParseDate(mapData["Pada Tanggal"], EmailTitleCreditCardBCA)
	if err != nil {
		return err
	}
	amount, ok := ParseAmount(mapData["Sejumlah"], EmailTitleCreditCardBCA)
	if !ok || amount.Sign() <= 0 {
		return fmt.Errorf("invalid reversal amount %q", mapData["Sejumlah"])
	}
	merchant := mapData["Merchant / ATM"]

	id, err := s.transactionService.FindReversalTarget(ctx, data.OwnerID, "CC BCA", amount, reversalDate, merchant)
	if err != nil {
		return fmt.Errorf("find reversed transaction: %w", err)
	}
	if id > 0 {
		if err := s.transactionService.CancelTransaction(ctx, id); err != nil {
			return fmt.Errorf("cancel reversed transaction %d: %w", id, err)
		}
		cancelledID := int64(id)
		data.TransactionID = &cancelledID
		return nil
	}

	return s.saveTransaction(ctx, data, &transactions.CreateTransactionDTO{
		TradeDate:   reversalDate,
		Type:        "Adjustment",
		Category:    "Unknown",
		Account:     "CC BCA",
		Amount:      amount,
		Description: "Reversal: " + merchant,
		Source:      "Email",
	})
}
