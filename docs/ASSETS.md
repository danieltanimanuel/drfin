# Assets

Bonds, mutual funds, deposits, stock, gold. Tables in `resources/SQL/assets.sql` then `assets_phase2.sql` (`assets`, `asset_entries`), then `assets_phase3.sql` (`goals`, `goal_targets`, `goal_accounts`, `asset_values`). Cost = `SUM(asset_entries.amount)`; current value is typed by the user.

## Code
- `app/assets/`: list, add an already-owned asset (Opening entry), set current value and maturity date.
- `app/transactions/assets.go`: `MoveToAsset` / `SellAsset` / `UndoAssetEntry` (`POST /transactions/{id}/to-asset`, `POST /transactions/{id}/sell-asset`, `POST /asset-entries/{id}/undo`).
- Dashboard: its own page, `/dashboard?view=assets` (sidebar menu), markup and JS in `dashboard.html`, forms inline; "Move to asset" on the edit form of an Expense, "Sell from asset" on an Income.

## Rules
- Moving never changes an account balance. Whole amount: Expense → negative `Adjustment`. With a fee kept: the Expense keeps the fee.
- One asset per transaction. A linked transaction cannot be cancelled or have its amount, account or type changed until undone.
- Undo removes the entry, and the asset when it has no entries left.
- Selling: Sell entry stores -cost, -units and `proceeds`. Profit stays as the Income; break-even or loss turns the Income into a positive `Adjustment` (a loss is not an Expense). A sale clears the current value.
- A purchase cannot be undone if sales would then exceed purchases. A fully sold asset is listed as Closed.
- Coupons, interest and dividends are normal Income.
- `PUT /assets/{id}/quantity` (Edit, "Units held now") corrects the total units, with no history of the old number. The difference goes on the newest Opening or Buy entry, which must stay above 0. Cost is unchanged; a Stock's current value is scaled to keep its price per share. A purchase or sale is not a correction: use the transaction.

## Bonds
- `assets_phase4.sql`: `coupon_rate` (% per year), `face_value` (empty = cost), `asset_coupons`.
- "Coupon from bond" on an Income links it (`POST /transactions/{id}/coupon`); unlink in the asset's History (`DELETE /asset-coupons/{transaction id}`). A linked coupon is locked like a buy or sale.
- Current yield = rate x face value / current value (cost if not set). Not yield to maturity.
- Capital gain = (current value - cost) + realized. Total return = coupons + capital gain; percent is of all Opening and Buy cost.
- A typed face value is not reduced by a partial sale.

## Coupon schedule and calendar reminders
- `assets_phase8.sql`: `coupon_months` (1, 3, 6, 12), `coupon_from` (earlier coupons are not tracked). `GET /assets/bond-schedule[?owner=<id>]` (`app/assets/coupons.go`): open bonds, 12 months ahead.
- Coupon dates are counted back from the maturity date. A weekend moves to Monday; public holidays are not known, so a coupon is "Not received" only after 3 working days.
- Expected = face value x rate x months / 12, less 10% final tax. A short first coupon is lower.
- An Income counts for the coupon whose period it falls in (from 3 days before the date). An unlinked rupiah Income of the same owner within 2% of the expected amount and 14 days is suggested; linking is always a click.
- `POST /assets/bond-calendar/sync` (`app/assets/calendar.go`; button, and task `drfin-bond-calendar` daily at 07:15) writes the coupons and maturity reminders (90 and 30 days before, and the day) of all owners to one shared calendar. All-day, "free", no amounts. It only touches events it created (private property `drfin=bond`) and never removes past ones.
- Setup: calendar id in `resources/bond-calendar-id.txt` (git-ignored), then `go run . -authorize-bond-calendar` with an account that can edit that calendar (`tokens/bond-calendar.json`, scope `calendar.events`; the schedule tokens stay read-only).
- Events are added without a notification.

## Stock prices
- `POST /stock-prices/sync` (`app/assets/prices.go`) values every open Stock of all owners at shares x latest price. The Assets page calls it once per load; "Refresh prices" calls it again. It replaces a typed value; `asset_values` gets a row only when the value changes.
- Source: a Google Sheet published to the web as CSV, link in `resources/stock-prices-url.txt` (git-ignored). Column A = ticker, column B = `=GOOGLEFINANCE("IDX:"&A1,"price")`. The published sheet is readable by anyone with the link: tickers only, no units. Google Finance pages refuse automated reads.
- The asset's name must be the 4-letter IDX ticker and its units must be shares, not lots. IDX only: prices are read as whole rupiah, so do not list foreign tickers.
- A missing price, or an entry without units, keeps the old value and shows a warning.

## Net worth and exchange rates
- `GET /assets/networth[?owner=<id>]` (`app/assets/networth*.go`), in rupiah: net worth = liquid + investments + owed to you - debt. Open accounts only.
- Liquid = every account not in Credit, Debt or Loan, including negative balances. Debt = negative balances of those three groups; a positive one (an overpaid card, a Loan) counts as owed to you, with unpaid split expenses.
- Investments count at current value, else cost. The allocation chart uses positive amounts only, so its total is higher when an account is overdrawn.
- Foreign balances use the BCA e-Rate buy price, else the market rate. Without any rate a currency is listed, flagged and left out of every total. Each account is rounded to the cent before adding.
- `POST /fx-rates/sync` (`app/assets/fx.go`) reads the e-Rate table of bca.co.id and open.er-api.com (attribution link required) for the currencies of open accounts, into `fx_rates` (`assets_phase7.sql`; latest rate only). The page calls it when a rate is missing or older than 6 hours. A failing source keeps its old rates. A BCA rate more than 10% from the market is ignored (changed page or unit).
- Google has no rate API; the page only links to Google Finance.
- Runway = liquid / average monthly rupiah Expense of the last 3 full months that have any. Stale = no value set in 30 days (never a Deposit).

## Goals
- Goals are shared by all owners; each has one target for all owners (`goals.target`, `assets_phase5.sql`; `goal_targets` is no longer read). An owner view counts only that owner's money against it. An asset has at most one goal.
- A goal counts its assets (current value, else cost) plus linked bank accounts (not Credit, Debt or Loan). An account counts at most its positive balance: fixed amounts first, then "rest of balance", in goal order.
- Optional target date (`goals.target_date`, `assets_phase6.sql`). With a target and a date: monthly saving = (target - all owners' total) / calendar months from this month to the target month (at least 1), rounded up to the cent. Same in every owner view. Nothing monthly once reached or past the date.
- Linked accounts can be in any currency. The amount is in the account's own currency and is converted like the net worth (BCA buy, else market); without a rate it adds nothing and is flagged.
- `DELETE /goals/{id}` removes a goal for all owners and unlinks its holdings and accounts in one SQL transaction; nothing else changes. `GET /goals/{id}/links` lists them for the confirmation.

## Trend
Month-end cost and value, last 12 months. Buys and sales are dated by their transaction, Opening entries by when they were added. Value history (`asset_values`) starts when phase 3 is run; without a value an asset counts at cost.

## Not implemented
Renaming a goal.
Automatic posting at maturity, price fetching for assets other than IDX stocks, exchange rate history, net worth history.
