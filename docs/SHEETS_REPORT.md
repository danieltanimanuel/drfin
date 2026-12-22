# Expense report in Google Sheets

Dashboard → Expense Breakdown → **Export to Sheets** writes every expense to one Google spreadsheet, "drfin expense report", and shows an **Open sheet** link. The first export creates the spreadsheet; later exports update it. It is a report, not a backup (backups are the encrypted dumps in `docs/HOSTING.md`). The rows are readable in the Google account.

## Code

`app/reports`: `repository.go` (read-only query), `sheets.go` (token, create or update, errors), `layout.go` (tabs, formulas, dropdowns, formats, charts), `handler.go` (`POST /reports/sheets/export`). Same pattern as the bond calendar in `app/assets/calendar.go`. Untested: no automated tests.

- Token `tokens/sheets-report.json`, scope `drive.file`: drfin can open only files it created. Spreadsheet id in `resources/sheets-report-id.txt` (gitignored). A deleted spreadsheet (404) is recreated and the id replaced.
- Rows follow the dashboard's expense totals: type `Expense`, `status <> 'Cancelled'` (Waiting counts), IDR accounts only, all owners. `account_number` is not exported.
- The Expenses tab is written RAW: text never becomes a formula or date, dates are serial day numbers, amounts are the database's decimal text sent as JSON numbers (no float).
- The spreadsheet is created with locale `en_US` and time zone Asia/Jakarta, so the formulas parse.

## Tabs

| Tab | Shows |
|---|---|
| Period | Owner, kind (Week, Month, Semester, Year, All time) and which one: total, breakdown by category, 20 largest expenses. `D1` shows the last export time. |
| Weekly / Monthly | Last 12 weeks (from Monday) / 12 months: total and one column per category, with a chart. |
| Semester / Yearly | Every semester (`2026-H1` = Jan to Jun) / year, same layout. |
| All time | Total and breakdown by category. |
| Expenses | The rows. Protected (warning only); replaced at each export. |
| Lists | Hidden helper: dropdown values and each tab's QUERY filter. |

Each export rewrites formulas, dropdowns and formats, and keeps the owner and period picks. Charts and protection are added only when a tab is created. Own charts or pivots belong on new tabs.

## Setup (once)

1. Google Cloud Console, the project of `resources/drfin-secret.json`: enable the **Google Sheets API**.
2. `go run . -authorize-sheets` and sign in with the Google account that should own the report.

## Errors

- "not authorized yet" / "Google access expired": run `go run . -authorize-sheets` again.
- "Google refused access": the Sheets API is not enabled, or the token belongs to another account than the one that created the spreadsheet. Delete `resources/sheets-report-id.txt` to create a new one.
- A spreadsheet moved to the Drive trash is still updated; restore it or delete it forever (the next export then creates a new one).
