# Dashboard

`/dashboard` renders only the shell (`dashboard.html`). JavaScript then loads each section as an HTML fragment into a placeholder element. All JavaScript stays in `dashboard.html` (see `docs/ARCHITECTURE.md`).

## Sections and fragments

| Section | Element ID | Route | Template | Data source |
|---|---|---|---|---|
| Financial Overview | `overview-grid` | `/dashboard/overview` | `overview_grid.html` | Month Income/Expense aggregates + `GetAllAccounts` |
| My Accounts | `accounts-grid` | `/dashboard/accounts` | `accounts_grid.html` | `GetOpenAccounts`, grouped by account group |
| Income vs Expenses (6 months) | `cashflow-grid` | `/dashboard/cashflow` | `cashflow_grid.html` | Income/Expense aggregates, one pair of queries per month |
| Savings | `savings-grid` | `/dashboard/savings` | `savings_grid.html` | Income/Expense aggregates per month, for the selected month, last 3 months and year to date |
| Expense Breakdown | `categories-grid` | `/dashboard/categories?from=&to=` | `categories_grid.html` | `GetExpenseCategoryAggregates` |
| Recent Transactions | `recent-grid` | `/dashboard/recent` | `recent_grid.html` | `GetAllTransactions`, flattened (latest 8, cancelled excluded) |
| All Transactions | `transactions-grid` | `/dashboard/transactions` | `transactions_grid.html` | `GetAllTransactions` |
| Categorize popup | `modal-content` | `/dashboard/uncategorized` | `uncategorized_list.html` | `GetAllTransactions`, Expenses with category `Unknown`, all months; saves with `PATCH /transactions/{id}` |
| Sorting card (phones) | `sort-card` | `/dashboard/sort-card` | `sort_card.html` | `GetAllTransactions`, Expenses with category `Unknown`, all months; saves with `PATCH /transactions/{id}` |
| Add Account modal | `modal-content` | `/dashboard/accounts/new` | `account_create.html` | Static form |

`/dashboard/pie` still exists but the dashboard no longer uses it.

## Owner selection

- `/dashboard?owner=<id>` selects the owner (default 1; unknown id → 404). The sidebar lists every row of `users`. The shell renders the id into `<body data-owner-id>` and the JavaScript adds `owner=<id>` to every fragment and create request.
- Every fragment route above accepts `?owner=<id>`. The transaction edit form takes its owner from the transaction being edited, not from the URL.
- Account groups are shared across owners. Overview blocks, month totals and breakdowns are per owner.

Handlers are in `app/dashboard/handlers.go` (existing) and `app/dashboard/overview_handlers.go` (new fragments). Owner parsing and the shell view are in `app/dashboard/owner.go`. View models and pure builders are in `app/dashboard/overview_view.go`. Styles load in this order: `tokens.css` (design tokens, light and dark), `style.css`, `transaction-grid.css`, `base.css` (shared components), `dashboard.css`, `mobile.css` (phones only). Rules: `DESIGN.md`.

## Calculation rules

- Month income/expenses reuse `GetCategoryAggregatesByType`: only types named `Income` / `Expense`, `status <> 'Cancelled'`. Transfers, Adjustments, Lend and Borrow are excluded. `Waiting` (email-imported) rows are counted, consistent with balances, which are applied at creation.
- Net cash flow = Income − Expense.
- The month's expense total equals the sum of the breakdown rows for the same date range.
- Sums use `big.Rat` built from 2-decimal strings (`moneyRat`). `big.Float` is used only to hand values to `formatNumber` for display. Percentages and bar heights are display-only.
- Savings rate = (Income − Expense) ÷ Income, from the period's totals (not an average of monthly rates). No income shows "–".
- The bonus is an estimate, because it is paid together with the salary. Usual salary = median monthly Income in category `Salary` over 6 months ending with that month (at least 3 with a salary). A month more than 25% above it counts the excess as bonus (`estimateBonus` in `overview_view.go`). "Rate without bonus" takes it out of Income; all expenses stay in.
- The estimate is wrong when two salaries land in one month or a raise is above 25% (until it is the median). It is less reliable in the All view, where owners' salaries are added together. The first 2 salary months get no estimate.
- "This month" uses the server's local time zone.
- The Overview always shows the current month. The breakdown's date filter affects only the breakdown.

## Account groups

Group IDs are the seeded `account_groups` IDs, as already hard-coded in the create-account form and `CreateReceivableAccount` (Loan = 7).

| ID | Group | Overview block |
|---|---|---|
| 1, 2, 4, 5, 8 | Cash, Debit, E-Money, E-Wallet, Saving | Available funds |
| 7 | Loan (money owed to you) | Owed to you |
| 3, 6 | Credit, Debt (stored negative) | You owe (shown as a positive amount owed) |
| other | — | Other accounts |

Blocks are never added together. Available credit on a Credit account = `credit_limit + balance`, shown only when a limit above zero is set.

## Recent Transactions display

- Income is green with `+`, Expense is red with `-`. Transfer, Adjustment, Lend and Borrow are neutral.
- Adjustment amounts are stored as signed deltas and displayed as sign plus magnitude.
- A destination account is shown only for Transfers (other types may store one that balance logic ignores).
- Category is hidden for Transfers and Adjustments.

## Transactions calendar

The Transactions card opens as a calendar; the List | Calendar switch sends `view=list` or `view=calendar` (default) to `/dashboard/transactions`. The choice is not stored, so a page reload returns to the calendar.

- Weeks start on Monday. Each day shows its Income and Expense totals (non-cancelled only). A day with only other types or cancelled rows shows its transaction count.
- Cell amounts are rounded for display (`rb` thousand, `jt` million; whole rupiah when the column is at least 640px wide). Month totals and the day detail are exact.
- One day's transactions are shown below, by default the latest day. With a category filter, days and totals come from the matches.
- Built by `useCalendar` in `app/dashboard/transactions_view.go`. Untested.

## Phone layout

Below 768px (`mobile.css`, `PHONE` in `dashboard.html`) a bottom bar replaces the sidebar. Rules: `DESIGN.md` §6.

- The dashboard page is split by URL hash: `#tab-home` (sorting card, transactions), `#tab-accounts`, `#tab-reports` (summary, breakdown, cash flow). All fragments are still loaded.
- Transactions open as a list with `days=latest7`: the 7 newest days that have transactions up to the end of the selected month, continuing into earlier months. "Show more" adds 7. Built by `buildLatestView`.
- Sync starts at once for the selected owner, or for every owner in the All view. "New" marks rows with a higher id than the highest one before the sync.
- The sync runs inside the browser's request, so closing the page or locking the phone can stop it.

## Category filter

The Transactions list has a category dropdown (`/dashboard/transactions?category=<name>`). It filters the selected month only, shows all matching days by default (list view), recomputes the day totals from the matches and hides Transfers and Adjustments. Other sections are not filtered. Untested.

## Account filter

Clicking an account name in the Accounts card, or the Account dropdown, filters the Transactions list (`/dashboard/transactions?account=<id>`); clicking the name again clears it. It combines with the category filter and stays on when the month or view changes; a page reload clears it.

- Transfers match on either side and show `−` when the money leaves the account, `+` when it arrives (a transfer between currencies shows the received amount).
- Income, Expense and Net cover the matches only. They still leave out Transfers and non-IDR amounts, so Net is not the change in balance.
- The dropdown lists accounts used in the month, closed ones included, with the owner's name in the All view. An id outside the selected owner's accounts is ignored.
- Built by `buildTransactionsView`. Untested.

## Categories popup

Sidebar → Config → Categories (`GET /dashboard/category-config`; add/rename go to `POST /categories`, `PUT /categories/{id}`). `Unknown` cannot be renamed; the popup has no delete. Untested.

## Accounts popup

Sidebar → Config → Accounts (`GET /dashboard/account-config[?owner=<id>]`, form at `/dashboard/account-config/form[?id=<id>]`). Lists open and closed accounts. Add goes to `POST /accounts`, edit to `PUT /accounts/{id}`.

- Owner and currency are fixed after creation. The balance changes only through Adjust balance.
- Accounts the Gmail import finds by name (`IsImportName` in `app/accounts/model.go`) cannot be renamed. Keep that list in step with `app/gmail`.
- An account number must be unique per owner and currency. Closing sets `closed_at`, reopening clears it.
- Closed accounts are hidden from My Accounts, the transaction forms and the repayment account list (`GetOpenAccounts`). The edit form keeps a closed account that the transaction already uses.
- Untested.

## Category rules popup

Sidebar → Config → Category rules (`GET /dashboard/category-rules`; writes go to `/category-rules`). "Run on Unknown expenses" previews, then applies, matches for non-cancelled Unknown Expenses of the selected owner across all months. Only `description` rules can match stored transactions. Applying changes the category only, never balances, and logs the run (shown as a summary and under Run history) in the same database transaction. Untested.

## Known limitations

- The accounts grid, Add Account form, and group classification depend on fixed group IDs 1–8.
- Adjust balance still uses `prompt()`; after create/adjust/cancel the page reloads or reloads every section.
- No combined view across owners yet (see `docs/MULTI_OWNER.md`).

## Untested behavior

No `*_test.go` files exist for the dashboard (test pause in `CLAUDE.md`). Untested: owner scoping and the owner sidebar, month totals, the 6-month series, group subtotals and block classification, available credit, category percentages, recent-transaction flattening and the `formatNumber` negative-number fix.