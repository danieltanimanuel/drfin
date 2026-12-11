package dashboard

import (
	"math/big"
	"sort"
	"strings"
	"time"

	"drfin/app/transactions"
)

type DayChipView struct {
	Key      string // 2006-01-02
	Label    string // e.g. "Mon 30"
	Count    int
	Selected bool
}

type CategoryOptionView struct {
	Name  string
	Count int
}

type TransactionsView struct {
	Category   string               // active category filter, "" = all
	Categories []CategoryOptionView // categories used in the month, by name

	Chips    []DayChipView                       // days of the month that have transactions, newest first
	Selected []transactions.DailyTransactionsDTO // days to show, newest first
	NewerDay string                              // only set when exactly one day is selected
	OlderDay string
}

// buildTransactionsView keeps the days of `month`, then selects the days listed
// in daysParam ("2026-11-30,2026-11-29"). Unknown keys are ignored; with no
// valid key the latest day is selected, or every day when category is set.
func buildTransactionsView(month time.Time, days []transactions.DailyTransactionsDTO, daysParam, category string) TransactionsView {
	prefix := month.Format("2006-01")
	var inMonth []transactions.DailyTransactionsDTO
	for _, d := range days {
		if d.Date.Format("2006-01") == prefix {
			inMonth = append(inMonth, d)
		}
	}

	view := TransactionsView{Category: category, Categories: categoryOptions(inMonth, category)}
	if category != "" {
		inMonth = filterByCategory(inMonth, category)
	}

	wanted := make(map[string]bool)
	for _, k := range strings.Split(daysParam, ",") {
		wanted[strings.TrimSpace(k)] = true
	}

	for _, d := range inMonth {
		if wanted[d.Date.Format("2006-01-02")] {
			view.Selected = append(view.Selected, d)
		}
	}
	if len(view.Selected) == 0 && len(inMonth) > 0 {
		view.Selected = inMonth[:1]
		if category != "" {
			view.Selected = inMonth
		}
	}

	selected := make(map[string]bool, len(view.Selected))
	for _, d := range view.Selected {
		selected[d.Date.Format("2006-01-02")] = true
	}
	selectedIdx := -1
	for i, d := range inMonth {
		key := d.Date.Format("2006-01-02")
		if selected[key] {
			selectedIdx = i
		}
		view.Chips = append(view.Chips, DayChipView{
			Key:      key,
			Label:    d.Date.Format("Mon 2"),
			Count:    len(d.Transactions),
			Selected: selected[key],
		})
	}

	if len(view.Selected) == 1 {
		if selectedIdx > 0 {
			view.NewerDay = view.Chips[selectedIdx-1].Key
		}
		if selectedIdx+1 < len(view.Chips) {
			view.OlderDay = view.Chips[selectedIdx+1].Key
		}
	}
	return view
}

// hasCategory reports whether the grid shows a category for this transaction.
func hasCategory(t transactions.TransactionDTO) bool {
	return t.Type.Name != "Transfer" && t.Type.Name != "Adjustment" && t.Category.Name != ""
}

// categoryOptions counts the categories used in days. The active filter is
// always listed, so it stays visible in a month without matches.
func categoryOptions(days []transactions.DailyTransactionsDTO, active string) []CategoryOptionView {
	counts := make(map[string]int)
	if active != "" {
		counts[active] = 0
	}
	for _, d := range days {
		for _, t := range d.Transactions {
			if hasCategory(t) {
				counts[t.Category.Name]++
			}
		}
	}

	options := make([]CategoryOptionView, 0, len(counts))
	for name, count := range counts {
		options = append(options, CategoryOptionView{Name: name, Count: count})
	}
	sort.Slice(options, func(i, j int) bool { return options[i].Name < options[j].Name })
	return options
}

// filterByCategory keeps the matching transactions and recomputes the day
// totals from them. Days without a match are dropped.
func filterByCategory(days []transactions.DailyTransactionsDTO, category string) []transactions.DailyTransactionsDTO {
	var out []transactions.DailyTransactionsDTO
	for _, d := range days {
		var kept []transactions.TransactionDTO
		income, expense := new(big.Rat), new(big.Rat)
		for _, t := range d.Transactions {
			if !hasCategory(t) || t.Category.Name != category {
				continue
			}
			kept = append(kept, t)
			if t.Status == transactions.StatusCancelled {
				continue
			}
			switch t.Type.Name {
			case "Income":
				income.Add(income, moneyRat(t.Amount))
			case "Expense":
				expense.Add(expense, moneyRat(t.Amount))
			}
		}
		if len(kept) == 0 {
			continue
		}
		out = append(out, transactions.DailyTransactionsDTO{
			Date:         d.Date,
			IncomeTotal:  ratFloat(income),
			ExpenseTotal: ratFloat(expense),
			Transactions: kept,
		})
	}
	return out
}