# Assets

Bonds, mutual funds, deposits, stock, gold. Tables in `resources/SQL/assets.sql` then `assets_phase2.sql` (`assets`, `asset_entries`). Cost = `SUM(asset_entries.amount)`; current value is typed by the user.

## Code
- `app/assets/`: list, add an already-owned asset (Opening entry), set current value and maturity date.
- `app/transactions/assets.go`: `MoveToAsset` / `SellAsset` / `UndoAssetEntry` (`POST /transactions/{id}/to-asset`, `POST /transactions/{id}/sell-asset`, `POST /asset-entries/{id}/undo`).
- Dashboard: Assets section and modals in `dashboard.html`; "Move to asset" on the edit form of an Expense, "Sell from asset" on an Income.

## Rules
- Moving never changes an account balance. Whole amount: Expense → negative `Adjustment`. With a fee kept: the Expense keeps the fee.
- One asset per transaction. A linked transaction cannot be cancelled or have its amount, account or type changed until undone.
- Undo removes the entry, and the asset when it has no entries left.
- Selling: Sell entry stores -cost, -units and `proceeds`. Profit stays as the Income; break-even or loss turns the Income into a positive `Adjustment` (a loss is not an Expense). A sale clears the current value.
- A purchase cannot be undone if sales would then exceed purchases. A fully sold asset is listed as Closed.
- Coupons, interest and dividends are normal Income.

## Not implemented
Automatic posting at maturity, price fetching.
