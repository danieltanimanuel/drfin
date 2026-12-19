package assets

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math/big"
	"net/url"
	"os"
	"regexp"
	"strings"
)

// TypeStock is priced from a Google Sheet published as CSV: column A the IDX ticker,
// column B =GOOGLEFINANCE("IDX:"&A1,"price"). Google Finance itself has no price API.
const (
	TypeStock = "Stock"

	stockPricesURLFile   = "resources/stock-prices-url.txt"
	stockPricesURLPrefix = "https://docs.google.com/spreadsheets/"
)

var ErrPricesUnavailable = errors.New("the stock price sheet could not be read")

// IDX prices are whole rupiah, so a separator before three digits always groups thousands,
// whatever the language of the sheet: 5700, 5,700, 5.700, 5700.00.
var (
	tickerPattern     = regexp.MustCompile(`^[A-Z]{4}$`)
	stockPricePattern = regexp.MustCompile(`^(\d{1,3}(?:[.,]\d{3})+|\d{1,9})(?:[.,]0{1,2})?$`)
)

// SyncPricesResult lists the stocks that kept their old value in Warnings.
type SyncPricesResult struct {
	Configured bool     `json:"configured"` // false = no sheet link saved yet
	Saved      int      `json:"saved"`
	Warnings   []string `json:"warnings"`
}

// SyncPrices sets the current value of every open stock, of all owners, to shares x latest price.
func (s *Service) SyncPrices(ctx context.Context) (SyncPricesResult, error) {
	res := SyncPricesResult{Warnings: []string{}}
	raw, err := os.ReadFile(stockPricesURLFile)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return res, fmt.Errorf("could not read %s: %w", stockPricesURLFile, err)
	}
	link := strings.TrimSpace(strings.TrimPrefix(string(raw), "\xef\xbb\xbf")) // Notepad may add a BOM
	if link == "" {
		return res, nil
	}
	res.Configured = true
	if !strings.HasPrefix(link, stockPricesURLPrefix) {
		log.Printf("Stock prices: the link in %s is not a Google Sheets link", stockPricesURLFile)
		return res, ErrPricesUnavailable
	}

	body, err := fetchRatesBody(ctx, link)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err // keep the sheet link out of the log
		}
		log.Printf("Stock prices: %v", err)
		return res, ErrPricesUnavailable
	}
	prices, err := parseStockPrices(string(body))
	if err != nil {
		log.Printf("Stock prices: %v", err)
		return res, ErrPricesUnavailable
	}
	res.Saved, res.Warnings, err = s.repo.ApplyStockPrices(ctx, prices)
	return res, err
}

// parseStockPrices returns the price per ticker. Rows without a ticker and a valid price
// (a header, #N/A, Loading...) are skipped, not guessed.
func parseStockPrices(body string) (map[string]string, error) {
	reader := csv.NewReader(strings.NewReader(body))
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("the sheet is not CSV: %w", err)
	}
	prices := map[string]string{}
	for _, row := range rows {
		if len(row) < 2 {
			continue
		}
		ticker := strings.ToUpper(strings.TrimSpace(row[0]))
		match := stockPricePattern.FindStringSubmatch(strings.TrimSpace(row[1]))
		if !tickerPattern.MatchString(ticker) || match == nil {
			continue
		}
		price := strings.NewReplacer(".", "", ",", "").Replace(match[1])
		if v, err := money(price); err != nil || v.Sign() <= 0 {
			continue
		}
		prices[ticker] = price
	}
	if len(prices) == 0 {
		return nil, errors.New("no ticker with a price in the sheet")
	}
	return prices, nil
}

// setStockPrice fills the cost and value per share of an open stock with known units.
func setStockPrice(a *Summary) error {
	if a.Type != TypeStock || a.Closed || a.Quantity == "" {
		return nil
	}
	units, err := money(a.Quantity)
	if err != nil {
		return err
	}
	if units.Sign() <= 0 {
		return nil
	}
	cost, err := money(a.Cost)
	if err != nil {
		return err
	}
	a.AverageCost = new(big.Rat).Quo(cost, units).FloatString(2)
	if a.CurrentValue == "" {
		return nil
	}
	value, err := money(a.CurrentValue)
	if err != nil {
		return err
	}
	a.Price = new(big.Rat).Quo(value, units).FloatString(2)
	return nil
}
