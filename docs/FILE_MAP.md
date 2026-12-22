# File Map: task → where to start

Read the "Start" files first and open "Also" only if needed. Paths are under `app/` unless noted.

| Task | Start | Also | Doc |
|---|---|---|---|
| New route / wiring | `api/api.go` | `<area>/handlers.go` `RegisterHandler` | ARCHITECTURE |
| Balance wrong after create/edit/cancel | `transactions/services.go`: `CreateTransaction`, `UpdateTransaction`, `CancelTransaction`, `applyBalance`, `reverseBalance`, `reverseBalanceForCancel` | `transactions/repository.go` | RISKS |
| Adjustment / adjust balance | `transactions/services.go` `AdjustAccountBalance` | `transactions/handlers.go` (route lives here) | — |
| Split / undo split | `transactions/services.go` `SplitTransaction`, `UndoSplit` | `transactions/repository.go` | — |
| Receivables (WIP, uncommitted) | `receivables/` | `transactions/services.go` `RepayReceivable`, `accounts/service.go` `CreateReceivable`, `resources/SQL/receivables.sql` | — |
| Assets / move to asset | `assets/`, `transactions/assets.go` | `resources/SQL/assets.sql`, `dashboard.html` | ASSETS |
| Net worth / exchange rates | `assets/networth.go`, `assets/fx.go` | `assets/networth_repository.go`, `dashboard.html` | ASSETS |
| Bond coupon dates / calendar reminders | `assets/coupons.go`, `assets/calendar.go` | `assets/repository.go`, `dashboard.html` | ASSETS |
| Stock prices | `assets/prices.go` | `assets/repository.go`, `dashboard.html` | ASSETS |
| Transaction list/filter query | `transactions/query.go` | `transactions/repository.go` | DASHBOARD |
| Money parsing / amount format | `accounts/money.go` `NormalizeAmount` | — | — |
| Accounts CRUD / validation | `accounts/service.go` | `accounts/repository.go`, `accountgroups/` | DATABASE |
| Categories / transaction types | `categories/`, `transactiontypes/` | — | — |
| Gmail sync flow / checkpoint | `gmail/services.go` `syncMail`, `processMessage`, `failMessage` | `gmail/sync_owner.go`, `lastemail/`, `processedgmail/` | RISKS, MULTI_OWNER |
| New bank email / parser bug | `gmail/extractor.go`, `gmail/parse.go` | bank file: `bca.go`, `bca_pocket.go`, `bca_valas.go` (foreign currency), `bca_blu.go` (BCA to blu), `blu.go`, `credit_card_bca.go`; sample in `resources/sample_html/` | RISKS |
| Gmail → transaction save | `gmail/save.go` `saveTransaction` | `gmail/services.go` `createTransactionFromGmail` | — |
| Shop email → Expense description | `gmail/shopee.go`, `gmail/tokopedia.go` | `transactions/query.go` `queryDescribeExpense`, `gmail/sync_owner.go` | FEATURES |
| Category list popup (add / rename) | `categories/service.go` | `categories/handlers.go`, `dashboard/category_config.go` | DASHBOARD |
| Auto-categorization rules | `categoryrules/matcher.go` `Match` | `gmail/categorize.go`, `resources/SQL/category_rules.sql` | — |
| Rule config popup / run on existing | `categoryrules/service.go` | `categoryrules/handlers.go`, `dashboard/category_rules.go`, `transactions/repository.go` `CategorizeUnknown` | DASHBOARD |
| Gmail auth / token | `gmail/auth.go` | `main.go` (`-authorize-owner`) | GMAIL_SETUP |
| Sync progress / scan endpoint | `gmail/handlers.go`, `gmail/progress.go` | — | — |
| Sync history / unhandled emails | `gmail/runlog.go`, `gmail/discover.go`, `synclog/` | `resources/SQL/gmail_sync_log.sql`, `dashboard.html` | GMAIL_SYNC_LOG |
| Google Sheets expense report (Export to Sheets) | `reports/sheets.go`, `reports/layout.go` | `reports/repository.go`, `reports/handler.go`, `dashboard.html` | SHEETS_REPORT |
| Schedule / Google Calendar | `schedule/service.go`, `schedule/overlap.go` | `schedule/google.go` (auth, fetch), `schedule/repository.go`, `dashboard/templates/schedule_*.html`, `resources/SQL/schedule.sql` | SCHEDULE |
| Bucket list | `bucketlist/service.go` | `bucketlist/repository.go`, `dashboard.html`, `resources/SQL/bucket_list.sql` | BUCKET_LIST |
| Dashboard page / fragment | `dashboard/handlers.go` | `dashboard/templates/<grid>.html`, `dashboard/*_view.go` | DASHBOARD |
| Dashboard JS / form behavior | `dashboard/templates/dashboard.html` (all JS here) | — | DASHBOARD |
| Overview / cashflow numbers | `dashboard/overview_handlers.go`, `overview_view.go` | `transactions/services.go` `Get*CategoryAggregates` | DASHBOARD |
| Owner / month selection | `dashboard/owner.go`, `dashboard/month.go` | `owners/` | MULTI_OWNER |
| Styling | `static/*.css` | — | — |
| Schema / migration | `resources/SQL/` (order in CLAUDE.md) | — | DATABASE |
| DB connection | `db/db.go` | — | DEVELOPMENT |

Docs are in `docs/<NAME>.md`. Feature designs are in `docs/todo/`.
