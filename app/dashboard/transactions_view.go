package dashboard

import (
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

type TransactionsView struct {
	Chips    []DayChipView                       // days of the month that have transactions, newest first
	Selected []transactions.DailyTransactionsDTO // days to show, newest first
	NewerDay string                              // only set when exactly one day is selected
	OlderDay string
}

// buildTransactionsView keeps the days of `month`, then selects the days listed
// in daysParam ("2026-11-30,2026-11-29"). Unknown keys are ignored; with no
// valid key the latest day is selected.
func buildTransactionsView(month time.Time, days []transactions.DailyTransactionsDTO, daysParam string) TransactionsView {
	prefix := month.Format("2006-01")
	var inMonth []transactions.DailyTransactionsDTO
	for _, d := range days {
		if d.Date.Format("2006-01") == prefix {
			inMonth = append(inMonth, d)
		}
	}

	wanted := make(map[string]bool)
	for _, k := range strings.Split(daysParam, ",") {
		wanted[strings.TrimSpace(k)] = true
	}

	var view TransactionsView
	for _, d := range inMonth {
		if wanted[d.Date.Format("2006-01-02")] {
			view.Selected = append(view.Selected, d)
		}
	}
	if len(view.Selected) == 0 && len(inMonth) > 0 {
		view.Selected = inMonth[:1]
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