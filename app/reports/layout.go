package reports

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"google.golang.org/api/sheets/v4"
)

// Tabs in display order. Lists is a hidden helper with dropdown values and
// each report tab's QUERY "where" clause.
var tabs = []string{"Period", "Weekly", "Monthly", "Semester", "Yearly", "All time", "Expenses", "Lists"}

var headers = []interface{}{"id", "date", "week_start", "month", "semester", "year",
	"owner", "category", "account", "amount", "description"}

var kinds = []string{"Week", "Month", "Semester", "Year", "All time"}

// Expenses columns: B date, C week_start, D month, E semester, F year,
// G owner, H category, I account, J amount, K description.
// row is the Lists!E row that holds the tab's "where" clause.
type trend struct {
	name, col, label, extra string
	row                     int
}

var trends = []trend{
	{"Weekly", "C", "Week starting", `LET(x, TODAY()-WEEKDAY(TODAY(),3)-77, "C >= '"&YEAR(x)&"-"&RIGHT("0"&MONTH(x),2)&"-"&RIGHT("0"&DAY(x),2)&"'")`, 2},
	{"Monthly", "D", "Month", `LET(x, EDATE(TODAY(),-11), "D >= '"&YEAR(x)&"-"&RIGHT("0"&MONTH(x),2)&"'")`, 3},
	{"Semester", "E", "Semester", `""`, 4},
	{"Yearly", "F", "Year", `""`, 5},
}

const (
	allTimeRow = 6
	periodRow  = 7
	periodCond = `IF(Period!$B$2="All time", "", INDEX({"C","D","E","F"}, MATCH(Period!$B$2, {"Week","Month","Semester","Year"}, 0))&" = '"&Period!$B$3&"'")`
)

// where returns the formula for a tab's QUERY "where" clause: its owner picker
// in B1 plus an extra condition. It ends with a space, or is empty.
func where(tab, extra string) string {
	return fmt.Sprintf(`=LET(w, TEXTJOIN(" and ", TRUE, IF('%[1]s'!$B$1="All", "", "G = '"&'%[1]s'!$B$1&"'"), %[2]s), IF(w="", "", "where "&w&" "))`, tab, extra)
}

// ensureTabs adds missing tabs and removes the default Sheet1. It returns
// every tab's sheet id and which tabs were just added.
func ensureTabs(ctx context.Context, srv *sheets.Service, ss *sheets.Spreadsheet) (map[string]int64, map[string]bool, error) {
	ids := map[string]int64{}
	for _, sh := range ss.Sheets {
		ids[sh.Properties.Title] = sh.Properties.SheetId
	}
	added := map[string]bool{}
	var reqs []*sheets.Request
	for _, t := range tabs {
		if _, ok := ids[t]; ok {
			continue
		}
		props := &sheets.SheetProperties{Title: t, Hidden: t == "Lists"}
		switch t {
		case "Expenses":
			props.GridProperties = &sheets.GridProperties{FrozenRowCount: 1}
		case "Weekly", "Monthly", "Semester", "Yearly":
			// One column per category, so leave room past Z.
			props.GridProperties = &sheets.GridProperties{FrozenRowCount: 3, FrozenColumnCount: 2, ColumnCount: 80, RowCount: 1000}
		}
		reqs = append(reqs, &sheets.Request{AddSheet: &sheets.AddSheetRequest{Properties: props}})
		added[t] = true
	}
	if blank, ok := ids["Sheet1"]; ok && len(ids) == 1 {
		reqs = append(reqs, &sheets.Request{DeleteSheet: &sheets.DeleteSheetRequest{SheetId: blank, ForceSendFields: []string{"SheetId"}}})
	}
	if len(reqs) == 0 {
		return ids, added, nil
	}
	resp, err := srv.Spreadsheets.BatchUpdate(ss.SpreadsheetId, &sheets.BatchUpdateSpreadsheetRequest{Requests: reqs}).Context(ctx).Do()
	if err != nil {
		return nil, nil, err
	}
	for _, r := range resp.Replies {
		if r.AddSheet != nil {
			ids[r.AddSheet.Properties.Title] = r.AddSheet.Properties.SheetId
		}
	}
	return ids, added, nil
}

// writeExpenses resizes the Expenses tab to the rows and writes them RAW, so
// text is never read as a formula or a date. Dates are serial day numbers and
// amounts are the database's decimal text sent as JSON numbers (no float).
func writeExpenses(ctx context.Context, srv *sheets.Service, id string, sheetID int64, rows []ExpenseRow) error {
	resize := &sheets.Request{UpdateSheetProperties: &sheets.UpdateSheetPropertiesRequest{
		Properties: &sheets.SheetProperties{SheetId: sheetID, ForceSendFields: []string{"SheetId"},
			GridProperties: &sheets.GridProperties{RowCount: int64(max(len(rows), 1) + 1), ColumnCount: int64(len(headers))}},
		Fields: "gridProperties.rowCount,gridProperties.columnCount",
	}}
	if _, err := srv.Spreadsheets.BatchUpdate(id, &sheets.BatchUpdateSpreadsheetRequest{Requests: []*sheets.Request{resize}}).Context(ctx).Do(); err != nil {
		return err
	}

	epoch := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	values := [][]interface{}{headers}
	for _, e := range rows {
		day := time.Date(e.Date.Year(), e.Date.Month(), e.Date.Day(), 0, 0, 0, 0, time.UTC)
		values = append(values, []interface{}{e.ID, int64(day.Sub(epoch) / (24 * time.Hour)),
			e.WeekStart, e.Month, e.Semester, e.Year, e.Owner, e.Category, e.Account,
			json.Number(e.Amount), e.Description})
	}
	if len(rows) == 0 {
		values = append(values, make([]interface{}, len(headers)))
	}
	_, err := srv.Spreadsheets.Values.Update(id, "Expenses!A1", &sheets.ValueRange{Values: values}).
		ValueInputOption("RAW").Context(ctx).Do()
	return err
}

// writeReport writes the formulas, dropdowns and formats. Picker values,
// protection and charts are set only on tabs that were just added.
func writeReport(ctx context.Context, srv *sheets.Service, id string, ids map[string]int64, added map[string]bool) error {
	cell := func(rng string, v ...interface{}) *sheets.ValueRange {
		return &sheets.ValueRange{Range: rng, Values: [][]interface{}{v}}
	}
	col := func(rng string, v ...interface{}) *sheets.ValueRange {
		return &sheets.ValueRange{Range: rng, MajorDimension: "COLUMNS", Values: [][]interface{}{v}}
	}

	kindValues := make([]interface{}, len(kinds))
	for i, k := range kinds {
		kindValues[i] = k
	}
	formulas := []*sheets.ValueRange{
		cell("Lists!A1:E1", "Owners", "Period kinds", "Period values", "Tab", "Where"),
		cell("Lists!A2", `={"All"; IFERROR(SORT(UNIQUE(FILTER(Expenses!G2:G, Expenses!G2:G<>""))), "")}`),
		col("Lists!B2:B6", kindValues...),
		cell("Lists!C2", `=IF(Period!$B$2="All time", "", IFERROR(SORT(UNIQUE(FILTER(INDEX(Expenses!C2:F, 0, MATCH(Period!$B$2, {"Week","Month","Semester","Year"}, 0)), Expenses!A2:A<>"")), 1, FALSE), ""))`),
		cell(fmt.Sprintf("Lists!D%d:E%d", allTimeRow, allTimeRow), "All time", where("All time", `""`)),
		cell(fmt.Sprintf("Lists!D%d:E%d", periodRow, periodRow), "Period", where("Period", periodCond)),

		col("Period!A1:A4", "Owner", "Period", "Which", "Total"),
		cell("Period!B4", fmt.Sprintf(`=IFERROR(QUERY(Expenses!A2:K, "select sum(J) "&Lists!$E$%d&"label sum(J) ''", 0), 0)`, periodRow)),
		cell("Period!A6", fmt.Sprintf(`=IFERROR(QUERY(Expenses!A2:K, "select H, sum(J) "&Lists!$E$%d&"group by H order by sum(J) desc label H 'Category', sum(J) 'Amount'", 0), "No data")`, periodRow)),
		cell("Period!D6", fmt.Sprintf(`=IFERROR(QUERY(Expenses!A2:K, "select B, H, I, K, J "&Lists!$E$%d&"order by J desc limit 20 label B 'Date', H 'Category', I 'Account', K 'Description', J 'Amount'", 0), "")`, periodRow)),

		cell("'All time'!A1", "Owner"),
		cell("'All time'!D1:E1", "Total", fmt.Sprintf(`=IFERROR(QUERY(Expenses!A2:K, "select sum(J) "&Lists!$E$%d&"label sum(J) ''", 0), 0)`, allTimeRow)),
		cell("'All time'!A3", fmt.Sprintf(`=IFERROR(QUERY(Expenses!A2:K, "select H, sum(J) "&Lists!$E$%d&"group by H order by sum(J) desc label H 'Category', sum(J) 'Total'", 0), "No data")`, allTimeRow)),
	}
	for _, t := range trends {
		w := fmt.Sprintf("Lists!$E$%d", t.row)
		formulas = append(formulas,
			cell(fmt.Sprintf("Lists!D%d:E%d", t.row, t.row), t.name, where(t.name, t.extra)),
			cell(t.name+"!A1", "Owner"),
			cell(t.name+"!A3", fmt.Sprintf(`=IFERROR(QUERY(Expenses!A2:K, "select %[1]s, sum(J) "&%[2]s&"group by %[1]s order by %[1]s label %[1]s '%[3]s', sum(J) 'Total'", 0), "No data")`, t.col, w, t.label)),
			cell(t.name+"!C3", fmt.Sprintf(`=IFERROR(LET(q, QUERY(Expenses!A2:K, "select %[1]s, sum(J) "&%[2]s&"group by %[1]s pivot H order by %[1]s", 0), CHOOSECOLS(q, SEQUENCE(1, COLUMNS(q)-1, 2))), "")`, t.col, w)),
		)
	}
	if _, err := srv.Spreadsheets.Values.BatchUpdate(id, &sheets.BatchUpdateValuesRequest{
		ValueInputOption: "USER_ENTERED", Data: formulas,
	}).Context(ctx).Do(); err != nil {
		return err
	}

	// RAW keeps "2026-12" as text. Pickers get a value only when new.
	raw := []*sheets.ValueRange{cell("Period!D1", "Last export "+time.Now().Format("2006-01-02 15:04"))}
	for _, t := range []string{"Period", "Weekly", "Monthly", "Semester", "Yearly", "All time"} {
		if added[t] {
			raw = append(raw, cell(quote(t)+"!B1", "All"))
		}
	}
	if added["Period"] {
		raw = append(raw, col("Period!B2:B3", "Month", time.Now().Format("2006-01")))
	}
	if _, err := srv.Spreadsheets.Values.BatchUpdate(id, &sheets.BatchUpdateValuesRequest{
		ValueInputOption: "RAW", Data: raw,
	}).Context(ctx).Do(); err != nil {
		return err
	}

	var reqs []*sheets.Request
	exp := ids["Expenses"]
	reqs = append(reqs,
		numberFormat(grid(exp, 1, 0, 1, 2), "DATE", "yyyy-mm-dd"),
		numberFormat(grid(exp, 1, 0, 9, 10), "NUMBER", moneyFormat),
		bold(grid(exp, 0, 1, 0, 0)),
	)
	if added["Expenses"] {
		reqs = append(reqs, &sheets.Request{AddProtectedRange: &sheets.AddProtectedRangeRequest{ProtectedRange: &sheets.ProtectedRange{
			Range: grid(exp, 0, 0, 0, 0), Description: "Replaced by each export from drfin", WarningOnly: true,
		}}})
	}

	period := ids["Period"]
	reqs = append(reqs,
		pickOwner(period),
		&sheets.Request{SetDataValidation: &sheets.SetDataValidationRequest{Range: grid(period, 1, 2, 1, 2), Rule: &sheets.DataValidationRule{
			Condition: &sheets.BooleanCondition{Type: "ONE_OF_LIST", Values: conditionValues(kinds...)}, ShowCustomUi: true, Strict: true,
		}}},
		&sheets.Request{SetDataValidation: &sheets.SetDataValidationRequest{Range: grid(period, 2, 3, 1, 2), Rule: &sheets.DataValidationRule{
			Condition: &sheets.BooleanCondition{Type: "ONE_OF_RANGE", Values: conditionValues("=Lists!C2:C")}, ShowCustomUi: true,
		}}},
		numberFormat(grid(period, 2, 3, 1, 2), "TEXT", "@"),
		numberFormat(grid(period, 3, 0, 1, 2), "NUMBER", moneyFormat),
		numberFormat(grid(period, 6, 0, 3, 4), "DATE", "yyyy-mm-dd"),
		numberFormat(grid(period, 5, 0, 7, 8), "NUMBER", moneyFormat),
		bold(grid(period, 0, 4, 0, 1)),
		bold(grid(period, 5, 6, 0, 8)),
	)

	all := ids["All time"]
	reqs = append(reqs,
		pickOwner(all),
		numberFormat(grid(all, 0, 1, 4, 5), "NUMBER", moneyFormat),
		numberFormat(grid(all, 3, 0, 1, 2), "NUMBER", moneyFormat),
		bold(grid(all, 2, 3, 0, 0)),
	)

	for _, t := range trends {
		sid := ids[t.name]
		reqs = append(reqs,
			pickOwner(sid),
			numberFormat(grid(sid, 3, 0, 1, 0), "NUMBER", moneyFormat),
			bold(grid(sid, 2, 3, 0, 0)),
		)
		if added[t.name] {
			reqs = append(reqs, totalChart(sid, "Expenses by "+t.label))
		}
	}
	_, err := srv.Spreadsheets.BatchUpdate(id, &sheets.BatchUpdateSpreadsheetRequest{Requests: reqs}).Context(ctx).Do()
	return err
}

func quote(tab string) string {
	return "'" + tab + "'"
}

// grid is a zero-based, end-exclusive range; an end of 0 means "to the end".
func grid(sheetID, r1, r2, c1, c2 int64) *sheets.GridRange {
	return &sheets.GridRange{SheetId: sheetID, StartRowIndex: r1, EndRowIndex: r2,
		StartColumnIndex: c1, EndColumnIndex: c2, ForceSendFields: []string{"SheetId"}}
}

func numberFormat(r *sheets.GridRange, kind, pattern string) *sheets.Request {
	return &sheets.Request{RepeatCell: &sheets.RepeatCellRequest{Range: r,
		Cell:   &sheets.CellData{UserEnteredFormat: &sheets.CellFormat{NumberFormat: &sheets.NumberFormat{Type: kind, Pattern: pattern}}},
		Fields: "userEnteredFormat.numberFormat"}}
}

func bold(r *sheets.GridRange) *sheets.Request {
	return &sheets.Request{RepeatCell: &sheets.RepeatCellRequest{Range: r,
		Cell:   &sheets.CellData{UserEnteredFormat: &sheets.CellFormat{TextFormat: &sheets.TextFormat{Bold: true}}},
		Fields: "userEnteredFormat.textFormat.bold"}}
}

func conditionValues(v ...string) []*sheets.ConditionValue {
	out := make([]*sheets.ConditionValue, len(v))
	for i, s := range v {
		out[i] = &sheets.ConditionValue{UserEnteredValue: s}
	}
	return out
}

// pickOwner puts the owner dropdown (All or one owner) in B1.
func pickOwner(sheetID int64) *sheets.Request {
	return &sheets.Request{SetDataValidation: &sheets.SetDataValidationRequest{Range: grid(sheetID, 0, 1, 1, 2), Rule: &sheets.DataValidationRule{
		Condition: &sheets.BooleanCondition{Type: "ONE_OF_RANGE", Values: conditionValues("=Lists!A2:A")}, ShowCustomUi: true, Strict: true,
	}}}
}

// totalChart is a column chart of the Total column (A3:B40), below the table.
func totalChart(sheetID int64, title string) *sheets.Request {
	data := func(c int64) *sheets.ChartData {
		return &sheets.ChartData{SourceRange: &sheets.ChartSourceRange{Sources: []*sheets.GridRange{grid(sheetID, 2, 40, c, c+1)}}}
	}
	return &sheets.Request{AddChart: &sheets.AddChartRequest{Chart: &sheets.EmbeddedChart{
		Spec: &sheets.ChartSpec{Title: title, BasicChart: &sheets.BasicChartSpec{
			ChartType: "COLUMN", LegendPosition: "NO_LEGEND", HeaderCount: 1,
			Domains: []*sheets.BasicChartDomain{{Domain: data(0)}},
			Series:  []*sheets.BasicChartSeries{{Series: data(1), TargetAxis: "LEFT_AXIS"}},
		}},
		Position: &sheets.EmbeddedObjectPosition{OverlayPosition: &sheets.OverlayPosition{
			AnchorCell: &sheets.GridCoordinate{SheetId: sheetID, RowIndex: 17, ForceSendFields: []string{"SheetId"}},
		}},
	}}}
}
