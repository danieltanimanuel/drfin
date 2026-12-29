package dashboard

import (
	"math/big"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"drfin/app/accounts"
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

type AccountOptionView struct {
	ID    int
	Label string // account name, with the owner's name in the All view
	Count int
}

type TransactionsView struct {
	Category   string               // active category filter, "" = all
	Categories []CategoryOptionView // categories used in the month, by name

	AccountID int                 // active account filter, 0 = all
	Accounts  []AccountOptionView // accounts used in the month, in the order given

	Chips    []DayChipView                       // days of the month that have transactions, newest first
	Selected []transactions.DailyTransactionsDTO // days to show, newest first
	NewerDay string                              // only set when exactly one day is selected
	OlderDay string

	MoreDays int // latest-days list: next value for the "Show more" button, 0 = no older days

	Calendar *CalendarView // nil = list view
}

// CalendarView is the month as a Monday-first grid with the totals of each day.
type CalendarView struct {
	Cells       []CalendarCellView // whole weeks; Day 0 = outside the month
	Income      *big.Float
	Expense     *big.Float
	Net         *big.Float // absolute value, see NetNegative
	NetNegative bool
}

type CalendarCellView struct {
	Day      int
	Key      string // 2006-01-02
	Label    string // e.g. "Monday 30 November 2026"
	Count    int    // transactions on the day, cancelled included
	Today    bool
	Selected bool
	Income   *CalendarAmountView // nil when zero
	Expense  *CalendarAmountView
}

// CalendarAmountView holds a day total as exact value and as rounded cell text.
type CalendarAmountView struct {
	Exact *big.Float
	Full  string // "1.250.000"
	Short string // "1,3"
	Unit  string // "jt", "rb" or ""
}

// buildTransactionsView keeps the days of `month`, then selects the days listed
// in daysParam ("2026-11-30,2026-11-29"). Unknown keys are ignored; with no
// valid key the latest day is selected, or every day when a filter is set. With
// calendar, the month grid is added and only the newest selected day is kept.
// accountList holds the accounts that can be filtered on; an accountID outside it
// is ignored.
func buildTransactionsView(month time.Time, days []transactions.DailyTransactionsDTO, daysParam, category string, accountID int, accountList []AccountOptionView, calendar bool) TransactionsView {
	prefix := month.Format("2006-01")
	var inMonth []transactions.DailyTransactionsDTO
	for _, d := range days {
		if d.Date.Format("2006-01") == prefix {
			inMonth = append(inMonth, d)
		}
	}

	if !slices.ContainsFunc(accountList, func(a AccountOptionView) bool { return a.ID == accountID }) {
		accountID = 0
	}
	if n, ok := latestDays(daysParam); ok && category == "" && accountID == 0 && !calendar {
		return buildLatestView(month, days, accountList, n)
	}

	// Each dropdown counts what the other filter leaves.
	byAccount, byCategory := inMonth, inMonth
	if accountID != 0 {
		byAccount = filterDays(inMonth, func(t transactions.TransactionDTO) bool { return usesAccount(t, accountID) })
	}
	if category != "" {
		inCategory := func(t transactions.TransactionDTO) bool { return hasCategory(t) && t.Category.Name == category }
		byCategory = filterDays(inMonth, inCategory)
		inMonth = filterDays(byAccount, inCategory)
	} else {
		inMonth = byAccount
	}
	view := TransactionsView{
		Category:   category,
		Categories: categoryOptions(byAccount, category),
		AccountID:  accountID,
		Accounts:   accountOptions(byCategory, accountList, accountID),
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
		if category != "" || accountID != 0 {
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
	if calendar {
		view.useCalendar(month, time.Now(), inMonth)
	}
	return view
}

const latestDaysStep = 7

// latestDays reads "latest<N>" (the phone list), N from 1 to 9999.
func latestDays(daysParam string) (int, bool) {
	v, found := strings.CutPrefix(daysParam, "latest")
	if !found {
		return 0, false
	}
	n, err := strconv.Atoi(v)
	return n, err == nil && n > 0 && n < 10000
}

// buildLatestView keeps the n newest days that have transactions, up to the end of
// `month`. It continues into earlier months, so the list is not empty on the 1st.
func buildLatestView(month time.Time, days []transactions.DailyTransactionsDTO, accountList []AccountOptionView, n int) TransactionsView {
	prefix := month.Format("2006-01")
	var upTo, inMonth []transactions.DailyTransactionsDTO
	for _, d := range days {
		key := d.Date.Format("2006-01")
		if key <= prefix {
			upTo = append(upTo, d)
		}
		if key == prefix {
			inMonth = append(inMonth, d)
		}
	}
	view := TransactionsView{Categories: categoryOptions(inMonth, ""), Accounts: accountOptions(inMonth, accountList, 0)}
	if len(upTo) > n {
		upTo = upTo[:n]
		view.MoreDays = n + latestDaysStep
	}
	view.Selected = upTo
	return view
}

// SortCardView is the phone card that categorizes one Unknown expense at a time.
type SortCardView struct {
	Pending    []transactions.TransactionDTO // newest first
	Categories []string                      // most used on expenses first
	MaxID      int                           // highest transaction id, to spot rows added by a sync
}

// buildSortCard collects the Unknown expenses of every month. The query behind
// days already leaves cancelled rows out.
func buildSortCard(days []transactions.DailyTransactionsDTO, names []string) SortCardView {
	var view SortCardView
	used := make(map[string]int)
	for _, d := range days {
		for _, t := range d.Transactions {
			view.MaxID = max(view.MaxID, t.ID)
			if t.Type.Name != "Expense" {
				continue
			}
			used[t.Category.Name]++
			if t.Category.Name == "Unknown" {
				view.Pending = append(view.Pending, t)
			}
		}
	}
	for _, name := range names {
		if name != "Unknown" {
			view.Categories = append(view.Categories, name)
		}
	}
	sort.SliceStable(view.Categories, func(i, j int) bool {
		return used[view.Categories[i]] > used[view.Categories[j]]
	})
	return view
}

// useCalendar switches the view to the calendar, which shows one day at a time:
// the newest selected day. days must already match the active filters.
func (v *TransactionsView) useCalendar(month, now time.Time, days []transactions.DailyTransactionsDTO) {
	if len(v.Selected) > 1 {
		v.Selected = v.Selected[:1]
	}
	selected := ""
	if len(v.Selected) == 1 {
		selected = v.Selected[0].Date.Format("2006-01-02")
	}

	byKey := make(map[string]transactions.DailyTransactionsDTO, len(days))
	for _, d := range days {
		byKey[d.Date.Format("2006-01-02")] = d
	}

	cal := &CalendarView{}
	income, expense := new(big.Rat), new(big.Rat)
	first := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < (int(first.Weekday())+6)%7; i++ {
		cal.Cells = append(cal.Cells, CalendarCellView{})
	}
	today := now.Format("2006-01-02")
	for day := first; day.Month() == first.Month(); day = day.AddDate(0, 0, 1) {
		key := day.Format("2006-01-02")
		cell := CalendarCellView{
			Day:      day.Day(),
			Key:      key,
			Label:    day.Format("Monday 2 January 2006"),
			Today:    key == today,
			Selected: key == selected,
		}
		if d, ok := byKey[key]; ok {
			in, out := moneyRat(d.IncomeTotal), moneyRat(d.ExpenseTotal)
			income.Add(income, in)
			expense.Add(expense, out)
			cell.Count = len(d.Transactions)
			cell.Income = calendarAmount(in)
			cell.Expense = calendarAmount(out)
		}
		cal.Cells = append(cal.Cells, cell)
	}
	for len(cal.Cells)%7 != 0 {
		cal.Cells = append(cal.Cells, CalendarCellView{})
	}

	net := new(big.Rat).Sub(income, expense)
	cal.NetNegative = net.Sign() < 0
	cal.Income, cal.Expense, cal.Net = ratFloat(income), ratFloat(expense), ratFloat(net.Abs(net))
	v.Calendar = cal
}

// calendarAmount formats a day total for a calendar cell: whole rupiah, plus a
// short form in thousands (rb) or millions (jt). Display only.
func calendarAmount(r *big.Rat) *CalendarAmountView {
	if r.Sign() == 0 {
		return nil
	}
	a := &CalendarAmountView{Exact: ratFloat(r), Full: r.FloatString(0)}
	n, err := strconv.ParseInt(a.Full, 10, 64)
	if err != nil {
		a.Short = a.Full
		return a
	}
	for i := len(a.Full) - 3; i > 0; i -= 3 {
		a.Full = a.Full[:i] + "." + a.Full[i:]
	}

	switch {
	case n >= 99_950_000:
		a.Short, a.Unit = strconv.FormatInt((n+500_000)/1_000_000, 10), "jt"
	case n >= 999_500:
		tenths := (n + 50_000) / 100_000
		a.Short, a.Unit = strconv.FormatInt(tenths/10, 10), "jt"
		if tenths%10 != 0 {
			a.Short += "," + strconv.FormatInt(tenths%10, 10)
		}
	case n >= 1_000:
		a.Short, a.Unit = strconv.FormatInt((n+500)/1_000, 10), "rb"
	default:
		a.Short = a.Full
	}
	if n >= 1_000_000_000 { // too long for a cell at any width
		a.Full = a.Short + " " + a.Unit
	}
	return a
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

// usesAccount reports whether the transaction is on the account. The destination
// counts only for a Transfer: other types may store one that balances ignore.
func usesAccount(t transactions.TransactionDTO, id int) bool {
	return t.Account.ID == id || (t.Type.Name == "Transfer" && t.AccountDest != nil && t.AccountDest.ID == id)
}

// accountOptions counts the transactions of each listed account and drops the
// unused ones. The active filter is always kept, like in categoryOptions.
func accountOptions(days []transactions.DailyTransactionsDTO, list []AccountOptionView, active int) []AccountOptionView {
	var options []AccountOptionView
	for _, a := range list {
		for _, d := range days {
			for _, t := range d.Transactions {
				if usesAccount(t, a.ID) {
					a.Count++
				}
			}
		}
		if a.Count > 0 || a.ID == active {
			options = append(options, a)
		}
	}
	return options
}

// filterDays keeps the matching transactions and recomputes the day totals from
// them. Days without a match are dropped.
func filterDays(days []transactions.DailyTransactionsDTO, match func(transactions.TransactionDTO) bool) []transactions.DailyTransactionsDTO {
	var out []transactions.DailyTransactionsDTO
	for _, d := range days {
		var kept []transactions.TransactionDTO
		income, expense := new(big.Rat), new(big.Rat)
		for _, t := range d.Transactions {
			if !match(t) {
				continue
			}
			kept = append(kept, t)
			if t.Status == transactions.StatusCancelled || t.Currency != accounts.CurrencyIDR {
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
