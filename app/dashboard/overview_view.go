package dashboard

import (
	"fmt"
	"html/template"
	"math"
	"math/big"
	"slices"
	"sort"
	"strings"
	"time"

	"drfin/app/accounts"
	"drfin/app/categories"
	"drfin/app/transactions"
)

// Account group IDs. They match the seeded account_groups rows and the
// group list already hard-coded in the create-account form and in
// accounts.Repository.CreateReceivableAccount (Loan = 7).
const (
	groupCash    = 1
	groupDebit   = 2
	groupCredit  = 3
	groupEMoney  = 4
	groupEWallet = 5
	groupDebt    = 6
	groupLoan    = 7
	groupSaving  = 8
)

const (
	kindAvailable = iota
	kindOwedToYou
	kindYouOwe
	kindOther
)

// groupDisplayOrder is the order of group sections on the dashboard.
var groupDisplayOrder = []int{
	groupCash, groupDebit, groupEMoney, groupEWallet, groupSaving,
	groupLoan, groupCredit, groupDebt,
}

// ----------------------
// View models
// ----------------------

type OverviewView struct {
	MonthLabel string
	Income     *big.Float
	Expense    *big.Float
	Net        *big.Float
	Blocks     []BalanceBlock
}

type BalanceBlock struct {
	Title    string
	Hint     string
	Currency string // label before the total: "Rp." or a currency code
	Total    *big.Float
	Groups   []GroupSubtotalView
}

type GroupSubtotalView struct {
	Name  string
	Total *big.Float
}

type AccountSectionView struct {
	GroupID int
	Name    string
	Class   string
	Total   *big.Float
	Cards   []AccountCardView
}

type AccountCardView struct {
	ID              int
	Name            string
	GroupName       string
	Class           string
	Currency        string // code shown before the balance; empty for IDR
	Balance         *big.Float
	ShowCredit      bool
	CreditLimit     *big.Float
	AvailableCredit *big.Float
}

type CashflowView struct {
	Months []CashflowMonthView
}

type CashflowMonthView struct {
	Label      string // short, e.g. "Nov"
	FullLabel  string // e.g. "Nov 2026"
	Income     *big.Float
	Expense    *big.Float
	IncomePct  float64 // bar height, 0-100, relative to the largest value shown
	ExpensePct float64
	Saved      *big.Float // absolute value of income minus expenses, see SavedNeg
	SavedNeg   bool
	Rate       string // saved / income, "" without income
}

type SavingsView struct {
	UsualSalary *big.Float // of the selected month, nil when there is too little history
	Periods     []SavingsPeriodView
}

// SavingsPeriodView is one period of the Savings card. The rates are "" when
// there is no income to compare with.
type SavingsPeriodView struct {
	Label         string
	SoFar         bool // the period includes today, so its bills may be incomplete
	Income        *big.Float
	Expense       *big.Float
	Saved         *big.Float // absolute value, see SavedNeg
	SavedNeg      bool
	Rate          string
	HasBonus      bool
	Bonus         *big.Float // estimated, see estimateBonus
	RateLessBonus string     // the bonus is left out of income, all expenses stay in
}

type CategoryBreakdownView struct {
	CurrentMonthStart string
	CurrentMonthEnd   string
	Total             *big.Float
	Items             []CategoryRowView
	Unused            []UnusedBudgetView  // budgeted categories with no spend in the period
	Categories        []categories.Category // for the "set budget" picker
	Slices            []ShareSliceView      // pie legend, share of total spend
	PieStyle          template.CSS          // conic-gradient for the pie
}

type CategoryRowView struct {
	ID       int
	Name     string
	Amount   *big.Float

	HasBudget      bool
	Budget         *big.Float
	BudgetPlain    string  // "1500000.00", for the edit prompt
	BudgetPctLabel string  // spent / budget, can exceed 100
	BudgetBar      float64 // capped at 100
	BudgetOver     bool
}

type ShareSliceView struct {
	Name     string
	Pct      float64
	PctLabel string
	Color    string
}

const maxShareSlices = 6

var sliceColors = []string{"#2f5bea", "#0e8a8a", "#d17a22", "#8a5cc2", "#c62828", "#16794c"}

const otherSliceColor = "#9ca3af"

type UnusedBudgetView struct {
	ID          int
	Name        string
	Budget      *big.Float
	BudgetPlain string
}

type AccountsView struct {
	Blocks   []BalanceBlock
	Sections []AccountSectionView

	ShowSwitcher bool
	OwnerName    string
	PrevOwnerID  int
	NextOwnerID  int
}

// monthTotal is the exact income/expense of one month.
type monthTotal struct {
	Start   time.Time
	Income  *big.Rat
	Expense *big.Rat
}

const (
	salaryCategory    = "Salary" // seeded in populate_table.sql
	usualSalaryMonths = 6        // months the usual salary is taken from, the month itself included
	minSalaryMonths   = 3        // fewer months with a salary give no estimate
)

// savingsMonth is the exact totals of one month. Salary is part of Income.
type savingsMonth struct {
	Start   time.Time
	Income  *big.Rat
	Salary  *big.Rat
	Expense *big.Rat
}

// ----------------------
// Money helpers
// ----------------------

// moneyRat converts a *big.Float holding a 2-decimal amount into an exact
// *big.Rat, so sums and differences have no binary rounding error.
func moneyRat(f *big.Float) *big.Rat {
	r := new(big.Rat)
	if f == nil {
		return r
	}
	if _, ok := r.SetString(f.Text('f', 2)); !ok {
		return new(big.Rat)
	}
	return r
}

// ratFloat converts an exact amount back to *big.Float for display only.
func ratFloat(r *big.Rat) *big.Float {
	return new(big.Float).SetRat(r)
}

func sumAggregates(aggs []transactions.CategoryAggregate) *big.Rat {
	total := new(big.Rat)
	for _, a := range aggs {
		total.Add(total, moneyRat(a.TotalAmount))
	}
	return total
}

func salaryIncome(aggs []transactions.CategoryAggregate) *big.Rat {
	total := new(big.Rat)
	for _, a := range aggs {
		if a.CategoryName == salaryCategory {
			total.Add(total, moneyRat(a.TotalAmount))
		}
	}
	return total
}

// savingsRate returns (income - expense) / income as a percentage with one
// decimal, or "" when there is no income.
func savingsRate(income, expense *big.Rat) string {
	if income.Sign() <= 0 {
		return ""
	}
	rate := new(big.Rat).Sub(income, expense)
	rate.Quo(rate, income).Mul(rate, big.NewRat(100, 1))
	return strings.Replace(rate.FloatString(1), "-", "\u2212", 1)
}

// monthRange returns the first and last day of the month containing t.
func monthRange(t time.Time) (time.Time, time.Time) {
	first := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, t.Location())
	return first, first.AddDate(0, 1, -1)
}

// ----------------------
// Account grouping
// ----------------------

type accountGroup struct {
	ID       int
	Name     string
	Total    *big.Rat
	Accounts []accounts.AccountDTO
}

func groupRank(id int) int {
	for i, g := range groupDisplayOrder {
		if g == id {
			return i
		}
	}
	return len(groupDisplayOrder) + id
}

func groupKind(id int) int {
	switch id {
	case groupCash, groupDebit, groupEMoney, groupEWallet, groupSaving:
		return kindAvailable
	case groupLoan:
		return kindOwedToYou
	case groupCredit, groupDebt:
		return kindYouOwe
	default:
		return kindOther
	}
}

func groupClass(id int) string {
	switch id {
	case groupCash:
		return "cash"
	case groupDebit:
		return "debit"
	case groupCredit:
		return "credit"
	case groupEMoney:
		return "emoney"
	case groupEWallet:
		return "ewallet"
	case groupDebt:
		return "debt"
	case groupLoan:
		return "loan"
	case groupSaving:
		return "saving"
	default:
		return "other"
	}
}

// groupAccounts totals only the IDR accounts of each group; foreign ones are listed, not added.
func groupAccounts(accs []accounts.AccountDTO) []*accountGroup {
	byID := make(map[int]*accountGroup)
	var list []*accountGroup
	for _, a := range accs {
		g, ok := byID[a.AccountGroup.ID]
		if !ok {
			name := a.AccountGroup.Name
			if name == "" {
				name = "Other"
			}
			g = &accountGroup{ID: a.AccountGroup.ID, Name: name, Total: new(big.Rat)}
			byID[g.ID] = g
			list = append(list, g)
		}
		if a.Currency == accounts.CurrencyIDR {
			g.Total.Add(g.Total, moneyRat(a.Balance))
		}
		g.Accounts = append(g.Accounts, a)
	}
	sort.SliceStable(list, func(i, j int) bool {
		return groupRank(list[i].ID) < groupRank(list[j].ID)
	})
	return list
}

// ----------------------
// Builders
// ----------------------

// foreignBlocks returns one block per foreign currency, ordered by code. Nothing is converted.
func foreignBlocks(accs []accounts.AccountDTO) []BalanceBlock {
	totals := map[string]*big.Rat{}
	var codes []string
	for _, a := range accs {
		if a.Currency == accounts.CurrencyIDR {
			continue
		}
		if totals[a.Currency] == nil {
			totals[a.Currency] = new(big.Rat)
			codes = append(codes, a.Currency)
		}
		totals[a.Currency].Add(totals[a.Currency], moneyRat(a.Balance))
	}
	sort.Strings(codes)

	var blocks []BalanceBlock
	for _, code := range codes {
		blocks = append(blocks, BalanceBlock{
			Title:    code + " holdings",
			Hint:     "Foreign currency, not included in the Rp. totals",
			Currency: code,
			Total:    ratFloat(totals[code]),
		})
	}
	return blocks
}

// buildOverview never adds balances of different kinds together: available
// funds, money owed to you (Loan) and money you owe (Credit, Debt) are
// separate blocks. "You owe" is shown as a positive amount owed.
func buildOverview(now time.Time, income, expense *big.Rat, accs []accounts.AccountDTO) OverviewView {
	type blockAcc struct {
		block BalanceBlock
		total *big.Rat
	}
	blocks := map[int]*blockAcc{
		kindAvailable: {block: BalanceBlock{Title: "Available funds", Hint: "Cash, debit, e-money, e-wallet and savings"}, total: new(big.Rat)},
		kindOwedToYou: {block: BalanceBlock{Title: "Owed to you", Hint: "Loan accounts"}, total: new(big.Rat)},
		kindYouOwe:    {block: BalanceBlock{Title: "You owe", Hint: "Credit and debt accounts, shown as amount owed"}, total: new(big.Rat)},
		kindOther:     {block: BalanceBlock{Title: "Other accounts", Hint: "Not included in the blocks above"}, total: new(big.Rat)},
	}

	for _, g := range groupAccounts(accs) {
		kind := groupKind(g.ID)
		b := blocks[kind]
		v := new(big.Rat).Set(g.Total)
		if kind == kindYouOwe {
			v.Neg(v)
		}
		b.total.Add(b.total, v)
		b.block.Groups = append(b.block.Groups, GroupSubtotalView{Name: g.Name, Total: ratFloat(v)})
	}

	view := OverviewView{
		MonthLabel: now.Format("January 2006"),
		Income:     ratFloat(income),
		Expense:    ratFloat(expense),
		Net:        ratFloat(new(big.Rat).Sub(income, expense)),
	}
	for _, kind := range []int{kindAvailable, kindOwedToYou, kindYouOwe, kindOther} {
		b := blocks[kind]
		if len(b.block.Groups) == 0 && kind != kindAvailable {
			continue
		}
		b.block.Currency = "Rp."
		b.block.Total = ratFloat(b.total)
		view.Blocks = append(view.Blocks, b.block)
	}
	view.Blocks = append(view.Blocks, foreignBlocks(accs)...)
	return view
}

func buildAccountSections(accs []accounts.AccountDTO) []AccountSectionView {
	groups := groupAccounts(accs)
	sections := make([]AccountSectionView, 0, len(groups))
	for _, g := range groups {
		sec := AccountSectionView{
			GroupID: g.ID,
			Name:    g.Name,
			Class:   groupClass(g.ID),
			Total:   ratFloat(g.Total),
		}
		for _, a := range g.Accounts {
			card := AccountCardView{
				ID:        a.ID,
				Name:      a.Name,
				GroupName: g.Name,
				Class:     sec.Class,
				Balance:   a.Balance,
			}
			if a.Currency != accounts.CurrencyIDR {
				card.Currency = a.Currency
			}
			// Credit balances are stored negative (amount owed), so the
			// available credit is limit + balance.
			if g.ID == groupCredit && a.CreditLimit != nil {
				limit := moneyRat(a.CreditLimit)
				if limit.Sign() > 0 {
					card.ShowCredit = true
					card.CreditLimit = a.CreditLimit
					card.AvailableCredit = ratFloat(new(big.Rat).Add(limit, moneyRat(a.Balance)))
				}
			}
			sec.Cards = append(sec.Cards, card)
		}
		sections = append(sections, sec)
	}
	return sections
}

func barPct(v, max *big.Rat) float64 {
	if max.Sign() == 0 || v.Sign() <= 0 {
		return 0
	}
	f, _ := new(big.Rat).Quo(v, max).Float64()
	p := math.Round(f*1000) / 10
	if p < 2 {
		p = 2 // keep a non-zero bar visible
	}
	return p
}

// savingsStart returns the first month the Savings card adds up: January, or
// earlier when the last 3 months reach into the year before.
func savingsStart(month time.Time) time.Time {
	start := month.AddDate(0, -2, 0)
	if january := time.Date(month.Year(), 1, 1, 0, 0, 0, 0, month.Location()); january.Before(start) {
		return january
	}
	return start
}

// usualSalary returns the median salary of the last usualSalaryMonths months in
// months, skipping months without one. An even count takes the lower of the two
// middle values, so a bonus never raises it. It is nil with too little history.
func usualSalary(months []savingsMonth) *big.Rat {
	if len(months) > usualSalaryMonths {
		months = months[len(months)-usualSalaryMonths:]
	}
	var paid []*big.Rat
	for _, m := range months {
		if m.Salary.Sign() > 0 {
			paid = append(paid, m.Salary)
		}
	}
	if len(paid) < minSalaryMonths {
		return nil
	}
	slices.SortFunc(paid, func(a, b *big.Rat) int { return a.Cmp(b) })
	return paid[(len(paid)-1)/2]
}

// estimateBonus returns the bonus inside a month's salary, which is paid as one
// amount: everything above the usual salary, once the salary is more than 25%
// above it. Smaller differences are a raise or overtime, not a bonus.
func estimateBonus(salary, usual *big.Rat) *big.Rat {
	if usual == nil || salary.Cmp(new(big.Rat).Mul(usual, big.NewRat(5, 4))) <= 0 {
		return new(big.Rat)
	}
	return new(big.Rat).Sub(salary, usual)
}

// buildSavings expects consecutive months ending with the selected month.
func buildSavings(months []savingsMonth, month, now time.Time) SavingsView {
	bonuses := make([]*big.Rat, len(months))
	var view SavingsView
	for i, m := range months {
		usual := usualSalary(months[:i+1])
		bonuses[i] = estimateBonus(m.Salary, usual)
		if usual != nil && i == len(months)-1 {
			view.UsualSalary = ratFloat(usual)
		}
	}

	january := time.Date(month.Year(), 1, 1, 0, 0, 0, 0, month.Location())
	current := now.Year() == month.Year() && now.Month() == month.Month()
	for _, p := range []struct {
		label string
		from  time.Time
	}{
		{month.Format("January 2006"), month},
		{"Last 3 months", month.AddDate(0, -2, 0)},
		{"Year to " + month.Format("Jan 2006"), january},
	} {
		income, expense, bonus := new(big.Rat), new(big.Rat), new(big.Rat)
		for i, m := range months {
			if m.Start.Before(p.from) {
				continue
			}
			income.Add(income, m.Income)
			expense.Add(expense, m.Expense)
			bonus.Add(bonus, bonuses[i])
		}
		saved := new(big.Rat).Sub(income, expense)
		view.Periods = append(view.Periods, SavingsPeriodView{
			Label:         p.label,
			SoFar:         current,
			Income:        ratFloat(income),
			Expense:       ratFloat(expense),
			Saved:         ratFloat(new(big.Rat).Abs(saved)),
			SavedNeg:      saved.Sign() < 0,
			Rate:          savingsRate(income, expense),
			HasBonus:      bonus.Sign() > 0,
			Bonus:         ratFloat(bonus),
			RateLessBonus: savingsRate(new(big.Rat).Sub(income, bonus), expense),
		})
	}
	return view
}

func buildCashflow(months []monthTotal) CashflowView {
	max := new(big.Rat)
	for _, m := range months {
		if m.Income.Cmp(max) > 0 {
			max.Set(m.Income)
		}
		if m.Expense.Cmp(max) > 0 {
			max.Set(m.Expense)
		}
	}
	view := CashflowView{Months: make([]CashflowMonthView, 0, len(months))}
	for _, m := range months {
		saved := new(big.Rat).Sub(m.Income, m.Expense)
		view.Months = append(view.Months, CashflowMonthView{
			Label:      m.Start.Format("Jan"),
			FullLabel:  m.Start.Format("Jan 2006"),
			Income:     ratFloat(m.Income),
			Expense:    ratFloat(m.Expense),
			IncomePct:  barPct(m.Income, max),
			ExpensePct: barPct(m.Expense, max),
			Saved:      ratFloat(new(big.Rat).Abs(saved)),
			SavedNeg:   saved.Sign() < 0,
			Rate:       savingsRate(m.Income, m.Expense),
		})
	}
	return view
}

func buildCategoryBreakdown(
	from, to time.Time,
	aggs []transactions.CategoryAggregate,
	cats []categories.Category,
	budgets []categories.Budget,
) CategoryBreakdownView {
	idByName := make(map[string]int, len(cats))
	for _, c := range cats {
		idByName[c.Name] = c.ID
	}
	budgetByID := make(map[int]*big.Rat, len(budgets))
	for _, b := range budgets {
		if v, ok := new(big.Rat).SetString(b.Amount); ok && v.Sign() > 0 {
			budgetByID[b.CategoryID] = v
		}
	}

	amounts := make([]*big.Rat, len(aggs))
	total := new(big.Rat)
	for i, a := range aggs {
		amounts[i] = moneyRat(a.TotalAmount)
		total.Add(total, amounts[i])
	}

	slices, pieStyle := buildShareSlices(aggs, amounts, total)

	spent := make(map[int]bool)
	rows := make([]CategoryRowView, 0, len(aggs))
	for i, a := range aggs {
		id := idByName[a.CategoryName]
		budget := budgetByID[id] // nil when the category has no budget
		if budget != nil && amounts[i].Sign() <= 0 {
			continue // no real spend: listed under Unused
		}

		row := CategoryRowView{
			ID:       id,
			Name:     a.CategoryName,
			Amount:   a.TotalAmount,
		}
		
		if budget != nil {
			f, _ := new(big.Rat).Quo(amounts[i], budget).Float64()
			used := f * 100
			row.HasBudget = true
			row.Budget = ratFloat(budget)
			row.BudgetPlain = budget.FloatString(2)
			row.BudgetPctLabel = fmt.Sprintf("%.1f", used)
			row.BudgetBar = math.Min(math.Round(used*10)/10, 100)
			row.BudgetOver = amounts[i].Cmp(budget) > 0
			spent[id] = true
		}
		rows = append(rows, row)
	}

	var unused []UnusedBudgetView
	for _, b := range budgets {
		v := budgetByID[b.CategoryID]
		if v == nil || spent[b.CategoryID] {
			continue
		}
		unused = append(unused, UnusedBudgetView{
			ID:          b.CategoryID,
			Name:        b.CategoryName,
			Budget:      ratFloat(v),
			BudgetPlain: v.FloatString(2),
		})
	}

	return CategoryBreakdownView{
		CurrentMonthStart: from.Format("2006-01-02"),
		CurrentMonthEnd:   to.Format("2006-01-02"),
		Total:             ratFloat(total),
		Items:             rows,
		Unused:            unused,
		Categories:        cats,
		Slices:            slices,
		PieStyle:          pieStyle,
	}
}

// buildShareSlices returns the pie slices (top categories plus "Other") and the
// CSS gradient that draws them. Percentages are for display only.
func buildShareSlices(aggs []transactions.CategoryAggregate, amounts []*big.Rat, total *big.Rat) ([]ShareSliceView, template.CSS) {
	if total.Sign() <= 0 {
		return nil, ""
	}
	pctOf := func(v *big.Rat) float64 {
		f, _ := new(big.Rat).Quo(v, total).Float64()
		return f * 100
	}

	var slices []ShareSliceView
	other := new(big.Rat)
	for i, a := range aggs {
		if amounts[i].Sign() <= 0 {
			continue
		}
		if len(slices) < maxShareSlices {
			p := pctOf(amounts[i])
			slices = append(slices, ShareSliceView{
				Name: a.CategoryName, Pct: p,
				PctLabel: fmt.Sprintf("%.1f", p), Color: sliceColors[len(slices)],
			})
		} else {
			other.Add(other, amounts[i])
		}
	}
	if other.Sign() > 0 {
		p := pctOf(other)
		slices = append(slices, ShareSliceView{
			Name: "Other", Pct: p, PctLabel: fmt.Sprintf("%.1f", p), Color: otherSliceColor,
		})
	}

	var sb strings.Builder
	sb.WriteString("conic-gradient(")
	start := 0.0
	for i, s := range slices {
		end := start + s.Pct
		if i == len(slices)-1 {
			end = 100
		}
		if i > 0 {
			sb.WriteString(", ")
		}
		fmt.Fprintf(&sb, "%s %.2f%% %.2f%%", s.Color, start, end)
		start = end
	}
	sb.WriteString(")")
	return slices, template.CSS(sb.String())
}