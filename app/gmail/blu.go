package gmail

import (
	"context"
	"database/sql"
	"drfin/app/categoryrules"
	"drfin/app/shared/logdr"
	"drfin/app/transactions"
	"fmt"
	"math/big"
	"strings"
	"time"
)

func toMap(details []GmailDetailTransaction) map[string]string {
	m := make(map[string]string, len(details))
	for _, d := range details {
		m[d.Key] = d.Value
	}
	return m
}

// parseBluAmountField parses a blu amount field such as "Rp1.000,00". A leading
// "-" (bluRewards) is dropped and the magnitude returned; the caller decides
// whether to add or subtract. An absent optional field is zero.
func parseBluAmountField(mapData map[string]string, key string, required bool) (*big.Float, error) {
	v := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(mapData[key]), "-"))
	if v == "" {
		if required {
			return nil, fmt.Errorf("%s not found in email", key)
		}
		return new(big.Float), nil
	}
	if len(v) < 3 {
		return nil, fmt.Errorf("%s invalid number format", key)
	}
	v = "Rp" + strings.TrimSpace(v[2:]) // "RP 503.000" (PLN) -> "Rp503.000"
	amount, ok := ParseAmount(v, EmailTitleTransaksiBlu)
	if !ok {
		return nil, fmt.Errorf("%s invalid number format", key)
	}
	return amount, nil
}

// checkBluTotalBayar rejects a computed amount that differs from the email's
// own "Total Bayar", so a layout or formula change cannot post a wrong amount.
func checkBluTotalBayar(mapData map[string]string, amount *big.Float) error {
	total, err := parseBluAmountField(mapData, "Total Bayar", true)
	if err != nil {
		return err
	}
	if amount.Cmp(total) != 0 {
		return fmt.Errorf("computed amount %s does not match Total Bayar %s", amount.Text('f', 2), total.Text('f', 2))
	}
	return nil
}

// handleListrikBlu records a blu PLN electricity payment. The email has no
// "Tipe Transaksi" or transaction date, so the received date is the trade date.
func (s *Service) handleListrikBlu(ctx context.Context, data *GmailExtractedData, mapData map[string]string) error {
	amount, err := parseBluAmountField(mapData, "Total Bayar", true)
	if err != nil {
		return err
	}
	if mapData["Email Date"] == "" {
		return fmt.Errorf("Email Date not found in email")
	}
	tradeDate, err := time.Parse("2006-01-02 15:04:05", mapData["Email Date"])
	if err != nil {
		return fmt.Errorf("error parsing email date: %v", err)
	}
	dto := &transactions.CreateTransactionDTO{
		TradeDate:   tradeDate,
		Type:        "Expense",
		Category:    "Tagihan",
		Account:     "Blu",
		Amount:      amount,
		Description: strings.Join([]string{"Listrik PLN", mapData["JML KWH"], "kWh", mapData["NO METER"], mapData["NAMA"]}, " "),
		Status:      "Waiting",
		Source:      "Email",
	}
	return s.saveTransaction(ctx, data, dto)
}

func (s *Service) handleTransaksiBlu(ctx context.Context, data *GmailExtractedData) error {
	logdr.Info("log detail transactions", "detailTransactions", data)
	mapData := toMap(data.DetailTransaction)
	if _, ok := mapData["JML KWH"]; ok {
		return s.handleListrikBlu(ctx, data, mapData)
	}
	account, err := s.accountService.GetAccountByAccountNumber(mapData["Beneficiary"],data.OwnerID)
	var transactionType string
	switch {
	case err == sql.ErrNoRows:
		transactionType = "Expense"
		err = nil
	case err != nil: //Technical Error
		return err
	default:
		transactionType = "Transfer"
	}
	tradeDate, err := ParseDate(mapData["Tgl & Jam Transaksi"], EmailTitleTransaksiBlu)
	if err != nil {
		return err
	}

	switch mapData["Tipe Transaksi"] {
	case "Top Up Flazz":
		amount, ok := ParseAmount(mapData["Total Bayar"], EmailTitleTransaksiBlu)
		if !ok {
			return fmt.Errorf("%f invalid number format", amount)
		}
		dto := &transactions.CreateTransactionDTO{
			TradeDate:   tradeDate,
			Type:        "Expense",
			Category:    "Transport",
			Account:     "Blu",
			Amount:      amount,
			Description: mapData["Tipe Transaksi"] + " " + mapData["Flazz"],
			Status:      "Waiting",
			Source:      "Email",
		}
		return s.saveTransaction(ctx, data, dto)
	case "BI-FAST", "Antar blu":
		amount, ok := ParseAmount(mapData["Total"], EmailTitleTransaksiBlu)
		if !ok {
			return fmt.Errorf("%f invalid number format", amount)
		}
		accountName := ""
		if account != nil {
			accountName = account.Name
		}
		description := mapData["Beneficiary Full"]
		if mapData["Tipe Transaksi"] == "Antar blu" {
			if mapData["Beneficiary Name"] == "" || mapData["Beneficiary"] == "" {
				return fmt.Errorf("destination account not found in email")
			}
			description = "Transfer to " + mapData["Beneficiary Name"]
		}
		destOwnerID := 0 // 0 = same owner as the sender
		if account == nil && mapData["Beneficiary"] != "" {
			other, lookupErr := s.accountService.GetAccountByAccountNumberOtherOwner(mapData["Beneficiary"], data.OwnerID)
			switch {
			case lookupErr == nil:
				transactionType = "Transfer"
				accountName = other.Name
				destOwnerID = other.OwnerID
			case lookupErr != sql.ErrNoRows:
				return lookupErr
			}
		}
		dto := &transactions.CreateTransactionDTO{
			TradeDate:          tradeDate,
			Type:               transactionType,
			Category:           "Unknown",
			Account:            "Blu",
			AccountDest:        accountName,
			AccountDestOwnerID: destOwnerID,
			Amount:             amount,
			Description:        description,
			Status:             "Waiting",
			Source:             "Email",
		}
		s.applyCategory(ctx, dto, categoryrules.Keys{
			Description: dto.Description,
			DestAccount: mapData["Beneficiary"], // already digits only
		})
		return s.saveTransaction(ctx, data, dto)
	case "Top Up E-Wallet":
		// Expense = Nominal E-Wallet + Biaya Admin - bluRewards (reward is a discount).
		nominal, err := parseBluAmountField(mapData, "Nominal E-Wallet", true)
		if err != nil {
			return err
		}
		admin, err := parseBluAmountField(mapData, "Biaya Admin", false)
		if err != nil {
			return err
		}
		rewards, err := parseBluAmountField(mapData, "bluRewards", false)
		if err != nil {
			return err
		}
		amount := new(big.Float).Add(nominal, admin)
		amount.Sub(amount, rewards)
		if err := checkBluTotalBayar(mapData, amount); err != nil {
			return err
		}
		dto := &transactions.CreateTransactionDTO{
			TradeDate:   tradeDate,
			Type:        "Expense",
			Category:    "Unknown",
			Account:     "Blu",
			Amount:      amount,
			Description: mapData["Tipe Transaksi"] + " " + mapData["Beneficiary Full"],
			Status:      "Waiting",
			Source:      "Email",
		}
		return s.saveTransaction(ctx, data, dto)
	case "Bayar Tagihan":
		// Expense = Nominal Tagihan + Biaya Admin.
		nominal, err := parseBluAmountField(mapData, "Nominal Tagihan", true)
		if err != nil {
			return err
		}
		admin, err := parseBluAmountField(mapData, "Biaya Admin", false)
		if err != nil {
			return err
		}
		amount := new(big.Float).Add(nominal, admin)
		if err := checkBluTotalBayar(mapData, amount); err != nil {
			return err
		}
		dto := &transactions.CreateTransactionDTO{
			TradeDate:   tradeDate,
			Type:        "Expense",
			Category:    "Tagihan",
			Account:     "Blu",
			Amount:      amount,
			Description: mapData["Tipe Transaksi"] + " " + mapData["Beneficiary Full"],
			Status:      "Waiting",
			Source:      "Email",
		}
		return s.saveTransaction(ctx, data, dto)
	case "QRIS":
		amount, ok := ParseAmount(mapData["Nominal Tagihan"], EmailTitleTransaksiBlu)
		if !ok {
			return fmt.Errorf("%f invalid number format", amount)
		}
		accountName := ""
		if account != nil {
			accountName = account.Name
		}
		dto := &transactions.CreateTransactionDTO{
			TradeDate:   tradeDate,
			Type:        transactionType,
			Category:    "Unknown",
			Account:     "Blu",
			AccountDest: accountName,
			Amount:      amount,
			Description: mapData["Beneficiary Full"],
			Status:      "Waiting",
			Source:      "Email",
		}
		s.applyCategory(ctx, dto, categoryrules.Keys{
			Description: dto.Description,
			MerchantPAN: mapData["MPAN"],
		})
		return s.saveTransaction(ctx, data, dto)
	}
	return nil
}
