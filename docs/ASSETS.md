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

## Goals
- Goals are shared by all owners; each owner sets their own target. An asset has at most one goal.
- A goal counts its assets (current value, else cost) plus linked bank accounts (not Credit, Debt or Loan). An account counts at most its positive balance: fixed amounts first, then "rest of balance", in goal order.

## Trend
Month-end cost and value, last 12 months. Buys and sales are dated by their transaction, Opening entries by when they were added. Value history (`asset_values`) starts when phase 3 is run; without a value an asset counts at cost.

## Not implemented
Renaming or deleting a goal.
Automatic posting at maturity, price fetching.
