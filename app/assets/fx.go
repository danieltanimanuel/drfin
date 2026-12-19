package assets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"time"

	"drfin/app/accounts"
)

// Rate sources. Balances are valued at the BCA e-Rate buy price, which is what the bank
// pays for the currency; the mid-market rate is for comparison and the fallback.
const (
	SourceBCA    = "BCA"
	SourceMarket = "Market"

	bcaRatesURL    = "https://www.bca.co.id/id/informasi/kurs"
	marketRatesURL = "https://open.er-api.com/v6/latest/USD"
)

var ErrRatesUnavailable = errors.New("no exchange rate could be fetched")

var fxClient = &http.Client{Timeout: 15 * time.Second}

// Rate is the latest rate of one currency from one source, in rupiah per 1 unit.
type Rate struct {
	Currency string
	Source   string
	Buy      string // decimal string, at most 6 decimals
	Sell     string
	QuotedAt string // time as published by the source
	Old      bool   // fetched more than 6 hours ago
}

// SyncRatesResult lists the sources or currencies that failed; the others were saved.
type SyncRatesResult struct {
	Saved    int      `json:"saved"`
	Warnings []string `json:"warnings"`
}

var (
	bcaQuotedPattern = regexp.MustCompile(`(?s)<span>e-Rate</span>\s*<br\s*/?>\s*<span[^>]*>([^<]{1,50})</span>`)
	bcaRowPattern    = regexp.MustCompile(`(?s)<tr[^>]*\scode="([A-Z]{3})"[^>]*>(.*?)</tr>`)
	bcaBuyPattern    = regexp.MustCompile(`rate-type="eRate-buy"[^>]*>\s*<p>\s*([^<]*?)\s*</p>`)
	bcaSellPattern   = regexp.MustCompile(`rate-type="eRate-sell"[^>]*>\s*<p>\s*([^<]*?)\s*</p>`)
	bcaNumberPattern = regexp.MustCompile(`^\d{1,3}(\.\d{3})*(,\d{1,6})?$`) // 18.325,00
)

// SyncRates fetches both sources and saves the rates of the currencies held in open accounts.
// One failing source does not block the other, and old rates stay until replaced.
func (s *Service) SyncRates(ctx context.Context) (SyncRatesResult, error) {
	res := SyncRatesResult{Warnings: []string{}}
	held, err := s.repo.ListHeldCurrencies(ctx)
	if err != nil {
		return res, err
	}
	if len(held) == 0 {
		return res, nil
	}

	bca, bcaErr := fetchBCARates(ctx)
	if bcaErr != nil {
		log.Printf("BCA rates: %v", bcaErr)
		res.Warnings = append(res.Warnings, "BCA e-Rate could not be read")
	}
	market, marketErr := fetchMarketRates(ctx, held)
	if marketErr != nil {
		log.Printf("Market rates: %v", marketErr)
		res.Warnings = append(res.Warnings, "market rate could not be read")
	}
	if bcaErr != nil && marketErr != nil {
		return res, ErrRatesUnavailable
	}

	var rates []Rate
	for _, currency := range held {
		b, hasBCA := bca[currency]
		m, hasMarket := market[currency]
		if hasMarket {
			rates = append(rates, m)
		}
		if hasBCA && hasMarket && !closeRates(b.Buy, m.Buy) {
			// A changed page layout or unit (per 100 yen) must not distort the net worth.
			res.Warnings = append(res.Warnings, "BCA "+currency+" is far from the market rate and was ignored")
			hasBCA = false
		}
		if hasBCA {
			rates = append(rates, b)
		}
		if !hasBCA && !hasMarket {
			res.Warnings = append(res.Warnings, "no rate found for "+currency)
		}
	}
	if err := s.repo.SaveRates(ctx, rates); err != nil {
		return res, err
	}
	res.Saved = len(rates)
	return res, nil
}

// closeRates reports whether a is within 10% of b.
func closeRates(a, b string) bool {
	x, err := money(a)
	if err != nil {
		return false
	}
	y, err := money(b)
	if err != nil || y.Sign() <= 0 {
		return false
	}
	diff := new(big.Rat).Sub(x, y)
	return diff.Abs(diff).Cmp(new(big.Rat).Mul(y, big.NewRat(1, 10))) <= 0
}

func fetchRatesBody(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := fxClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %s", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 5<<20))
}

func fetchBCARates(ctx context.Context) (map[string]Rate, error) {
	body, err := fetchRatesBody(ctx, bcaRatesURL)
	if err != nil {
		return nil, err
	}
	return parseBCARates(string(body))
}

// parseBCARates reads the e-Rate columns of the BCA rate table.
func parseBCARates(page string) (map[string]Rate, error) {
	quoted := ""
	if m := bcaQuotedPattern.FindStringSubmatch(page); m != nil {
		quoted = strings.TrimSpace(m[1])
	}
	rates := map[string]Rate{}
	for _, row := range bcaRowPattern.FindAllStringSubmatch(page, -1) {
		if _, done := rates[row[1]]; done {
			continue
		}
		buy, okBuy := bcaNumber(bcaBuyPattern.FindStringSubmatch(row[2]))
		sell, okSell := bcaNumber(bcaSellPattern.FindStringSubmatch(row[2]))
		if okBuy && okSell {
			rates[row[1]] = Rate{Currency: row[1], Source: SourceBCA, Buy: buy, Sell: sell, QuotedAt: quoted}
		}
	}
	if len(rates) == 0 {
		return nil, errors.New("no e-Rate found on the page")
	}
	return rates, nil
}

// bcaNumber turns "18.325,00" into "18325.00"; anything else is refused, not guessed.
func bcaNumber(match []string) (string, bool) {
	if match == nil || !bcaNumberPattern.MatchString(match[1]) {
		return "", false
	}
	n := strings.ReplaceAll(strings.ReplaceAll(match[1], ".", ""), ",", ".")
	v, err := money(n)
	return n, err == nil && v.Sign() > 0
}

func fetchMarketRates(ctx context.Context, currencies []string) (map[string]Rate, error) {
	body, err := fetchRatesBody(ctx, marketRatesURL)
	if err != nil {
		return nil, err
	}
	return parseMarketRates(body, currencies)
}

func parseMarketRates(body []byte, currencies []string) (map[string]Rate, error) {
	var data struct {
		Result  string                 `json:"result"`
		Updated string                 `json:"time_last_update_utc"`
		Rates   map[string]json.Number `json:"rates"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, fmt.Errorf("could not read market rates: %w", err)
	}
	idr, ok := new(big.Rat).SetString(data.Rates[accounts.CurrencyIDR].String())
	if data.Result != "success" || !ok || idr.Sign() <= 0 {
		return nil, errors.New("market rates have no IDR")
	}
	quoted := data.Updated
	if t, err := time.Parse(time.RFC1123Z, data.Updated); err == nil {
		quoted = t.Format("2 Jan 2006 / 15.04") + " UTC"
	}
	rates := map[string]Rate{}
	for _, c := range currencies {
		v, ok := new(big.Rat).SetString(data.Rates[c].String())
		if !ok || v.Sign() <= 0 {
			continue
		}
		price := new(big.Rat).Quo(idr, v).FloatString(6)
		rates[c] = Rate{Currency: c, Source: SourceMarket, Buy: price, Sell: price, QuotedAt: quoted}
	}
	return rates, nil
}
