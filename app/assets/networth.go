package assets

import (
	"context"
	"math/big"
	"sort"

	"drfin/app/accounts"
)

const (
	ClassLiquid = "Liquid"
	ClassOwed   = "Owed to you"
)

// classOrder is the fixed order of asset classes, so a class keeps its place and chart color.
var classOrder = []string{ClassLiquid, "Mutual Fund", "Bond", "Gold", "Stock", "Deposit", ClassOwed, "Other"}

// NetWorth is the balance sheet in rupiah: net worth = liquid + investments + owed to you - debt.
// Amounts are 2-decimal strings, percentages 1-decimal strings (empty when undefined).
type NetWorth struct {
	NetWorth    string `json:"net_worth"`
	TotalAssets string `json:"total_assets"`

	Liquid       []CurrencyGroup `json:"liquid"`
	LiquidTotal  string          `json:"liquid_total"`
	Investments  []InvestmentSum `json:"investments"`
	InvestValue  string          `json:"invest_value"`
	InvestCost   string          `json:"invest_cost"`
	InvestGain   string          `json:"invest_gain"`
	GainPercent  string          `json:"gain_percent"`
	OwedToYou    []BalanceLine   `json:"owed_to_you"`
	OwedTotal    string          `json:"owed_total"`
	Debts        []BalanceLine   `json:"debts"`
	DebtTotal    string          `json:"debt_total"`
	Classes      []Share         `json:"classes"`    // allocation; overdrawn accounts left out
	Currencies   []Share         `json:"currencies"` // same total as Classes
	Health       Health          `json:"health"`
	Rates        []RateView      `json:"rates"`
	RatesOld     bool            `json:"rates_old"`     // missing or older than 6 hours
	MissingRates []string        `json:"missing_rates"` // currencies left out of every total
	ClosedCount  int             `json:"closed_count"`  // closed accounts with a balance, left out
}

// CurrencyGroup is the available funds in one currency.
type CurrencyGroup struct {
	Currency  string        `json:"currency"`
	Balance   string        `json:"balance"` // in Currency
	Amount    string        `json:"amount"`  // in rupiah
	Converted bool          `json:"converted"`
	Accounts  []BalanceLine `json:"accounts"`
}

// BalanceLine is one account, or one person who owes money.
type BalanceLine struct {
	OwnerID     int    `json:"owner_id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"` // account group, or where the money owed comes from
	Currency    string `json:"currency"`
	Balance     string `json:"balance"`   // in Currency; a debt is positive here
	Amount      string `json:"amount"`    // in rupiah; empty without a rate
	Converted   bool   `json:"converted"` // false = no rate, not counted
	Limit       string `json:"limit"`     // credit accounts with a limit
	UsedPercent string `json:"used_percent"`
}

type InvestmentSum struct {
	Type    string `json:"type"`
	Count   int    `json:"count"`
	Value   string `json:"value"`
	Cost    string `json:"cost"`
	Gain    string `json:"gain"`
	Percent string `json:"percent"` // of all investments
}

type Share struct {
	Key     string `json:"key"`
	Amount  string `json:"amount"`
	Percent string `json:"percent"`
}

type Health struct {
	RunwayMonths   string `json:"runway_months"`   // liquid / monthly expense; empty without expenses
	MonthlyExpense string `json:"monthly_expense"` // average of ExpenseMonths
	ExpenseMonths  int    `json:"expense_months"`
	DebtPercent    string `json:"debt_percent"` // of total assets
	LargestName    string `json:"largest_name"`
	LargestPercent string `json:"largest_percent"` // of all investments
	StaleCount     int    `json:"stale_count"`     // holdings without a value set in the last 30 days
}

type RateView struct {
	Currency   string `json:"currency"`
	Buy        string `json:"buy"` // BCA e-Rate; empty = not available
	Sell       string `json:"sell"`
	QuotedAt   string `json:"quoted_at"`
	Market     string `json:"market"`
	MarketAt   string `json:"market_at"`
	Difference string `json:"difference"` // BCA buy against the market rate, %
	Used       string `json:"used"`       // source used for the totals; empty = none
}

func (s *Service) NetWorth(ctx context.Context, ownerID *int) (NetWorth, error) {
	accs, err := s.repo.ListMoneyAccounts(ctx, ownerID)
	if err != nil {
		return NetWorth{}, err
	}
	items, err := s.repo.List(ctx, ownerID)
	if err != nil {
		return NetWorth{}, err
	}
	people, err := s.repo.ListOutstandingReceivables(ctx, ownerID)
	if err != nil {
		return NetWorth{}, err
	}
	rates, err := s.repo.ListRates(ctx)
	if err != nil {
		return NetWorth{}, err
	}
	expense, months, err := s.repo.RecentExpense(ctx, ownerID)
	if err != nil {
		return NetWorth{}, err
	}
	view, err := buildNetWorth(accs, items, people, rates, expense, months)
	if err != nil {
		return NetWorth{}, err
	}
	view.ClosedCount, err = s.repo.CountClosedWithBalance(ctx, ownerID)
	return view, err
}

// percentOf returns part/whole as a 1-decimal percentage, or "" when whole is not positive.
func percentOf(part, whole *big.Rat) string {
	if whole.Sign() <= 0 {
		return ""
	}
	p := new(big.Rat).Quo(part, whole)
	return p.Mul(p, big.NewRat(100, 1)).FloatString(1)
}

// toRupiah converts a balance, rounded to the cent so that lines add up to their total.
func toRupiah(balance *big.Rat, currency string, prices map[string]*big.Rat) (*big.Rat, bool) {
	if currency == accounts.CurrencyIDR {
		return balance, true
	}
	price, ok := prices[currency]
	if !ok {
		return new(big.Rat), false
	}
	amount, err := money(new(big.Rat).Mul(balance, price).FloatString(2))
	return amount, err == nil
}

func buildNetWorth(accs []moneyAccount, items []Summary, people []BalanceLine, rates []Rate, expense string, months int) (NetWorth, error) {
	view := NetWorth{
		Liquid: []CurrencyGroup{}, Investments: []InvestmentSum{}, OwedToYou: []BalanceLine{}, Debts: []BalanceLine{},
		MissingRates: []string{},
	}
	currencies := heldCurrencies(accs)
	prices, err := view.setRates(currencies, rates)
	if err != nil {
		return view, err
	}

	// Positive amounts only: a donut cannot show an overdrawn account.
	byClass, byCurrency := map[string]*big.Rat{}, map[string]*big.Rat{}
	share := func(class, currency string, amount *big.Rat) {
		if amount.Sign() <= 0 {
			return
		}
		addTo(byClass, class, amount)
		addTo(byCurrency, currency, amount)
	}

	liquid, owed, debt := new(big.Rat), new(big.Rat), new(big.Rat)
	groups := map[string]*CurrencyGroup{}
	groupBalance, groupAmount := map[string]*big.Rat{}, map[string]*big.Rat{}
	for _, a := range accs {
		balance, err := money(a.Balance)
		if err != nil {
			return view, err
		}
		amount, converted := toRupiah(balance, a.Currency, prices)
		line := BalanceLine{OwnerID: a.OwnerID, Name: a.Name, Kind: a.GroupName, Currency: a.Currency,
			Balance: a.Balance, Converted: converted}
		if converted {
			line.Amount = amount.FloatString(2)
		}
		switch a.GroupName {
		case "Credit", "Debt", "Loan":
			// Debt is stored negative. A positive balance (an overpaid card) is money owed to the user.
			if balance.Sign() > 0 {
				owed.Add(owed, amount)
				share(ClassOwed, a.Currency, amount)
				view.OwedToYou = append(view.OwedToYou, line)
			} else if balance.Sign() < 0 {
				used := new(big.Rat).Neg(balance)
				line.Balance = used.FloatString(2)
				if converted {
					line.Amount = new(big.Rat).Neg(amount).FloatString(2)
				}
				if a.CreditLimit != "" {
					limit, err := money(a.CreditLimit)
					if err != nil {
						return view, err
					}
					if line.UsedPercent = percentOf(used, limit); line.UsedPercent != "" {
						line.Limit = a.CreditLimit
					}
				}
				debt.Sub(debt, amount)
				view.Debts = append(view.Debts, line)
			}
		default:
			g := groups[a.Currency]
			if g == nil {
				g = &CurrencyGroup{Currency: a.Currency, Converted: converted}
				groups[a.Currency] = g
			}
			g.Accounts = append(g.Accounts, line)
			addTo(groupBalance, a.Currency, balance)
			addTo(groupAmount, a.Currency, amount)
			liquid.Add(liquid, amount)
			share(ClassLiquid, a.Currency, amount)
		}
	}
	for _, c := range append([]string{accounts.CurrencyIDR}, currencies...) {
		g := groups[c]
		if g == nil {
			continue
		}
		g.Balance = groupBalance[c].FloatString(2)
		if g.Converted {
			g.Amount = groupAmount[c].FloatString(2)
		}
		view.Liquid = append(view.Liquid, *g)
	}

	for _, p := range people {
		v, err := money(p.Amount)
		if err != nil {
			return view, err
		}
		owed.Add(owed, v)
		share(ClassOwed, p.Currency, v)
		view.OwedToYou = append(view.OwedToYou, p)
	}

	value, cost := new(big.Rat), new(big.Rat)
	largest := new(big.Rat)
	typeValue, typeCost, typeCount := map[string]*big.Rat{}, map[string]*big.Rat{}, map[string]int{}
	for _, a := range items {
		if a.Closed {
			continue
		}
		c, err := money(a.Cost)
		if err != nil {
			return view, err
		}
		v := c
		if a.CurrentValue != "" {
			if v, err = money(a.CurrentValue); err != nil {
				return view, err
			}
		}
		value.Add(value, v)
		cost.Add(cost, c)
		addTo(typeValue, a.Type, v)
		addTo(typeCost, a.Type, c)
		typeCount[a.Type]++
		share(a.Type, accounts.CurrencyIDR, v)
		if v.Cmp(largest) > 0 {
			largest = v
			view.Health.LargestName = a.Name
		}
		if a.ValueStale {
			view.Health.StaleCount++
		}
	}
	for _, t := range classOrder {
		if typeCount[t] == 0 {
			continue
		}
		view.Investments = append(view.Investments, InvestmentSum{
			Type: t, Count: typeCount[t], Value: typeValue[t].FloatString(2), Cost: typeCost[t].FloatString(2),
			Gain: new(big.Rat).Sub(typeValue[t], typeCost[t]).FloatString(2), Percent: percentOf(typeValue[t], value),
		})
	}

	total := new(big.Rat).Add(liquid, value)
	total.Add(total, owed)
	gain := new(big.Rat).Sub(value, cost)
	view.LiquidTotal = liquid.FloatString(2)
	view.InvestValue, view.InvestCost, view.InvestGain = value.FloatString(2), cost.FloatString(2), gain.FloatString(2)
	view.GainPercent = percentOf(gain, cost)
	view.OwedTotal, view.DebtTotal = owed.FloatString(2), debt.FloatString(2)
	view.TotalAssets = total.FloatString(2)
	view.NetWorth = new(big.Rat).Sub(total, debt).FloatString(2)
	view.Classes = shares(byClass, classOrder)
	view.Currencies = shares(byCurrency, append([]string{accounts.CurrencyIDR}, currencies...))

	view.Health.DebtPercent = percentOf(debt, total)
	view.Health.LargestPercent = percentOf(largest, value)
	spent, err := money(expense)
	if err != nil {
		return view, err
	}
	if months > 0 && spent.Sign() > 0 {
		monthly := new(big.Rat).Quo(spent, big.NewRat(int64(months), 1))
		view.Health.ExpenseMonths = months
		view.Health.MonthlyExpense = monthly.FloatString(2)
		view.Health.RunwayMonths = new(big.Rat).Quo(liquid, monthly).FloatString(1)
	}
	return view, nil
}

func addTo(m map[string]*big.Rat, key string, v *big.Rat) {
	if m[key] == nil {
		m[key] = new(big.Rat)
	}
	m[key].Add(m[key], v)
}

func shares(amounts map[string]*big.Rat, order []string) []Share {
	total := new(big.Rat)
	for _, v := range amounts {
		total.Add(total, v)
	}
	list := []Share{}
	for _, key := range order {
		if v := amounts[key]; v != nil {
			list = append(list, Share{Key: key, Amount: v.FloatString(2), Percent: percentOf(v, total)})
		}
	}
	return list
}

func heldCurrencies(accs []moneyAccount) []string {
	seen := map[string]bool{accounts.CurrencyIDR: true}
	var list []string
	for _, a := range accs {
		if !seen[a.Currency] {
			seen[a.Currency] = true
			list = append(list, a.Currency)
		}
	}
	sort.Strings(list)
	return list
}

// setRates fills the rate table and returns the rupiah price used per currency.
func (n *NetWorth) setRates(currencies []string, rates []Rate) (map[string]*big.Rat, error) {
	prices := map[string]*big.Rat{}
	n.Rates = []RateView{}
	for _, c := range currencies {
		row := RateView{Currency: c}
		var bca, market *big.Rat
		for _, x := range rates {
			if x.Currency != c {
				continue
			}
			buy, err := money(x.Buy)
			if err != nil {
				return nil, err
			}
			if x.Old {
				n.RatesOld = true
			}
			if x.Source == SourceBCA {
				bca, row.Buy, row.Sell, row.QuotedAt = buy, x.Buy, x.Sell, x.QuotedAt
			} else {
				market, row.Market, row.MarketAt = buy, x.Buy, x.QuotedAt
			}
		}
		switch {
		case bca != nil:
			prices[c], row.Used = bca, SourceBCA
		case market != nil:
			prices[c], row.Used = market, SourceMarket
		default:
			n.MissingRates = append(n.MissingRates, c)
			n.RatesOld = true
		}
		if bca != nil && market != nil {
			row.Difference = percentOf(new(big.Rat).Sub(bca, market), market)
		}
		n.Rates = append(n.Rates, row)
	}
	return prices, nil
}
