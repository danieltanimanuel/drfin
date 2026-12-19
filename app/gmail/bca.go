package gmail

import (
	"context"
	"database/sql"
	"drfin/app/accounts"
	"drfin/app/categoryrules"
	"drfin/app/transactions"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// accountFromSourceOfFund maps the BCA "Source of Fund" field to an owned account name.
// A missing (empty) value falls back to "Tahapan Gold" to preserve the previous behavior.
// A non-empty value that matches no known pattern returns false so the caller can fail
// instead of posting to the wrong account.
func accountFromSourceOfFund(sourceOfFund string) (string, bool) {
	sourceOfFund = strings.TrimSpace(sourceOfFund)
	switch {
	case sourceOfFund == "":
		return "Tahapan Gold", true
	case strings.Contains(sourceOfFund, "BCA KKI"):
		return "CC BCA", true
	case strings.Contains(sourceOfFund, "TAHAPAN -"):
		return "Tahapan Gold", true
	case strings.Contains(sourceOfFund, "TAHAPAN XPRESI"):
    	return "Tahapan Xpresi", true
	}
	return "", false
}

// maskedSourceRe matches a masked account number such as "2060xxxx25".
var maskedSourceRe = regexp.MustCompile(`^(\d{4})[xX*]+(\d{2})$`)

// accountForVirtualAccount resolves the paying account of a BCA Virtual Account payment.
// A masked number matches the owner's open accounts by first 4 and last 2 digits:
// none -> "Tahapan Gold", exactly one -> that account, several -> error (never guess).
// Any other value uses accountFromSourceOfFund, then falls back to "Tahapan Gold".
func (s *Service) accountForVirtualAccount(ownerID int, sourceOfFund string) (string, error) {
	sourceOfFund = strings.TrimSpace(sourceOfFund)
	if m := maskedSourceRe.FindStringSubmatch(sourceOfFund); m != nil {
		names, err := s.accountService.FindAccountNamesByNumberMask(ownerID, m[1], m[2], accounts.CurrencyIDR)
		if err != nil {
			return "", err
		}
		switch len(names) {
		case 0:
			return "Tahapan Gold", nil
		case 1:
			return names[0], nil
		default:
			return "", fmt.Errorf("source of fund matches %d accounts", len(names))
		}
	}
	if name, ok := accountFromSourceOfFund(sourceOfFund); ok {
		return name, nil
	}
	return "Tahapan Gold", nil
}

func (s *Service) handleTransaksiBCA(ctx context.Context, data *GmailExtractedData) error {
	mapData := toMap(data.DetailTransaction)
	// A failed transaction moved no money.
	if strings.EqualFold(strings.TrimSpace(mapData["Status"]), "Failed") {
		return fmt.Errorf("%w: transaction status is Failed", ErrSkipEmail)
	}
	tradeDate, err := ParseDate(mapData["Transaction Date"], EmailTitleTransaksiBCA)
	if err != nil {
		return err
	}

	transactionType := mapData["Transfer Type"]

	if value, exists := mapData["Transaction Type"]; exists {
		transactionType = value
	}

	switch transactionType {
	case "Transfer to BCA Account":
		return s.handleBCATransfer(ctx, data, mapData, tradeDate)

	case "Transfer to BLU BY BCA DIGITAL":
		return s.handleBCAToBlu(ctx, data, mapData, tradeDate)

	case "QRIS Payment":
		amount, ok := ParseAmount(mapData["Total Payment"], EmailTitleTransaksiBCA)
		if !ok {
			return fmt.Errorf("%f invalid number format", amount)
		}
		account, ok := accountFromSourceOfFund(mapData["Source of Fund"])
		if !ok {
			return fmt.Errorf("unrecognized source of fund for QRIS payment")
		}
		dto := &transactions.CreateTransactionDTO{
			TradeDate:   tradeDate,
			Type:        "Expense",
			Category:    "Unknown",
			Account:     account,
			Amount:      amount,
			Description: mapData["Payment to"],
			Status:      "Waiting",
			Source:      "Email",
		}
		s.applyCategory(ctx, dto, categoryrules.Keys{
			Description: dto.Description,
			MerchantPAN: mapData["Merchant PAN"],
		})
		return s.saveTransaction(ctx, data, dto)

	case "Transfer to BCA Virtual Account":
		amount, ok := ParseAmount(mapData["Total Payment"], EmailTitleTransaksiBCA)
		if !ok {
			return fmt.Errorf("invalid Total Payment number format")
		}
		account, err := s.accountForVirtualAccount(data.OwnerID, mapData["Source of Fund"])
		if err != nil {
			return err
		}
		dto := &transactions.CreateTransactionDTO{
			TradeDate:   tradeDate,
			Type:        "Expense",
			Category:    "Unknown",
			Account:     account,
			Amount:      amount,
			Description: mapData["Company/Product Name"],
			Status:      "Waiting",
			Source:      "Email",
		}
		s.applyCategory(ctx, dto, categoryrules.Keys{Description: dto.Description})
		return s.saveTransaction(ctx, data, dto)

	case "Credit Card & Paylater - BCA":
		amount, ok := ParseAmount(mapData["Total Payment"], EmailTitleTransaksiBCA)
		if !ok {
			return fmt.Errorf("%f invalid number format", amount)
		}
		dto := &transactions.CreateTransactionDTO{
			TradeDate:   tradeDate,
			Type:        "Transfer",
			Category:    "Unknown",
			Account:     "Tahapan Gold",
			AccountDest: "CC BCA",
			Amount:      amount,
			Description: mapData["Card No. / Customer No."] + " " + mapData["Name"],
			Status:      "Waiting",
			Source:      "Email",
		}
		// Paying another owner's card: credit that owner's card account, found by card number.
		cardNo := strings.TrimSpace(mapData["Card No. / Customer No."])
		if other, err := s.accountService.GetAccountByAccountNumberOtherOwner(cardNo, data.OwnerID); err == nil {
			dto.AccountDest = other.Name
			dto.AccountDestOwnerID = other.OwnerID
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		return s.saveTransaction(ctx, data, dto)
	
	case "Flazz Top Up":
		amount, ok := ParseAmount(mapData["Top Up Amount"], EmailTitleTransaksiBCA)
		if !ok {
			return fmt.Errorf("%f invalid number format", amount)
		}
		dto := &transactions.CreateTransactionDTO{
			TradeDate:   tradeDate,
			Type:        "Expense",
			Category:    "Transport",
			Account:     "Tahapan Gold",
			Amount:      amount,
			Description: mapData["Transaction Type"] + " " + mapData["Flazz Card Number"],
			Status:      "Waiting",
			Source:      "Email",
		}
		return s.saveTransaction(ctx, data, dto)

	case "Pocket Transaction":
		if strings.EqualFold(strings.TrimSpace(mapData["Status"]), pocketCreatedStatus) {
			return s.handlePocketCreation(ctx, data, mapData, tradeDate)
		}
		dto, err := buildPocketTransferDTO(mapData, tradeDate)
		if err != nil {
			return err
		}
		return s.saveTransaction(ctx, data, dto)
	}
	return fmt.Errorf("unrecognized BCA transaction type %q", transactionType)
}
