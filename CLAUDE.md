# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project
drfin is a personal finance tracker built with Go. It tracks accounts and transactions and imports supported bank notifications from Gmail.

## Commands
- After changing Go code or templates, do not run `go build`. Restart the app with `.\restart.ps1` (PowerShell): it replaces the previous `drfin-server` cmd window with a new one running `go run .`, and reports whether port 8080 came up.
- Run: `go run .` (serves `localhost:8080`; PostgreSQL DSN is hard-coded in `app/db/db.go`; schema from `resources/SQL/` in order `initial_table.sql`, `initial_table_config.sql`, `populate_table.sql`; then `category_rule_runs.sql` for the rule run history and `assets.sql`, `assets_phase2.sql`, `assets_phase3.sql`, `assets_phase4.sql`, `assets_phase5.sql`, `assets_phase6.sql` for assets; `gmail_sync_log.sql` for the sync history; `schedule.sql`, `schedule_calendars.sql` for the calendar schedule; `pocket_valas.sql` for account currencies; `assets_phase7.sql` for exchange rates; `assets_phase8.sql` for bond coupon dates; `bucket_list.sql` for the bucket list).
- Authorize an owner's Gmail: `go run . -authorize-owner <id>` (writes `tokens/<id>.json`). Sync: `POST /scan-email[?owner=<id>]`.
- Authorize the Google Sheets expense report: `go run . -authorize-sheets` (writes `tokens/sheets-report.json`). Export: `POST /reports/sheets/export`.
- Authorize an owner's Google Calendar (read-only): `go run . -authorize-calendar <id>` (writes `tokens/<id>-calendar.json`). Sync: `POST /schedule/sync[?owner=<id>]`.
- Single package / single test: `go test ./app/gmail/ -v`, `go test ./app/accounts/ -run TestNormalizeAmount -v`.
- Full checks: `gofmt -w <changed-go-files>`, `go test ./...`, `go vet ./...`. No DB test setup exists; SQL paths are untested.

## Architecture
- Single Go monolith. Each `app/<area>` package follows handler → service → repository (SQL lives only in repositories). All wiring and routes are in `app/api/api.go`.
- UI is server-rendered Go templates (`app/dashboard/templates`). Grid fragments are loaded via `innerHTML`, so all JavaScript lives in `dashboard.html` with document-level event delegation.
- Gmail import (`app/gmail`): query by subject + `last_email` checkpoint → skip messages in `processedgmail` → `extractor.go`/`parse.go` → bank handlers (`bca.go`, `blu.go`, `credit_card_bca.go`) → transaction service persists and updates balances → record result and advance checkpoint. Per owner.
- `transactions` imports `accounts` (never the reverse); that is why the adjust-balance route is registered by the `transactions` handler.

## Working Rules
- Read this file first. Inspect only documentation and source files relevant to the task.
- Investigate the existing implementation before proposing changes.
- Before editing, explain the smallest safe change and identify affected files.
- For multi-file, database, Gmail, or financial-logic changes, present a plan and wait for approval.
- Keep changes minimal. Follow existing patterns and prefer the Go standard library.
- Avoid unrelated refactoring, new abstractions, dependencies, or architectural changes unless necessary or requested.
- Preserve existing behavior. Do not implement features mentioned only in future requirements.
- Never expose, print, or commit secrets, OAuth tokens, real email contents, or personal financial data. Treat `token.json` and `resources/drfin-secret.json` as sensitive. Do not read their contents.
- Explain compatibility and data-loss risks before changing database schemas or SQL migrations.

## Database access
- Query with `psql -w`. Connection (localhost:5432, user and database `postgres`, schema `public`) is set by `PG*` variables in `.claude/settings.local.json`; the password comes from the user's `pgpass.conf`. Never put a password in a command or a repo file.
- Sessions are read-only by default. Before any DDL or DML (including running a file from `resources/SQL/`), show the exact SQL and the rows it affects, and wait for the user's confirmation. Each confirmation covers only that statement.
- After confirmation, run it with `PGOPTIONS="-c search_path=public"` and `-v ON_ERROR_STOP=1 -1`.
- Query only what the task needs; these are real financial records.

## Financial Logic
- Trace the complete transaction and balance flow before making changes.
- Verify Expense, Income, and Transfer behavior separately.
- Use database transactions when multiple records or balances must change together.
- Understand existing numeric types and database precision before modifying monetary calculations.
- Avoid floating-point conversions. Do not assume `math/big.Float` is suitable for monetary arithmetic.
- `Adjustment` (looked up by name; Expense, Income and Transfer use hardcoded IDs 1, 2, 3) is a signed delta on one account with no destination. It is handled in `CreateTransaction`, `UpdateTransaction` and `reverseBalanceForCancel`. Do not add it to `applyBalance` or `reverseBalance`.
- `SplitTransaction` reduces an Expense and records the rest as a receivable entry; no child transaction. The two parts sum to the original, so no account balance is touched. Keep it that way. The same holds for `MoveToAsset` and `SellAsset`.
- Trade dates are wall-clock: the forms send the typed time labelled UTC (`wallClockISO` in `dashboard.html`). Never convert with `toISOString()` or the browser's time zone.

## Testing
- Do not create, edit or hand over test files (`*_test.go`) for now. This pause overrides any "add tests" guidance in this file or in `docs/`. Say which new behavior is untested instead.
- Never claim tests passed unless they were executed successfully.
- Run focused tests first, followed by `go test ./...` and `go vet ./...` when feasible.
- Report executed commands, results, and unverified behavior.

## UI
For any UI work, strictly follow DESIGN.md.

## Project References
Read these only when relevant to the task:

- `docs/FILE_MAP.md` — task → files to start from. Check it before searching.
- `docs/ARCHITECTURE.md` — project structure and request flow.
- `docs/FEATURES.md` — implemented features and what is not implemented.
- `docs/RISKS.md` — known correctness/reliability risks (read when touching Gmail sync, parsers, or balance logic).
- `docs/DATABASE.md` — PostgreSQL schema.
- `docs/DASHBOARD.md` — dashboard fragments, routes, and calculation rules.
- `docs/ASSETS.md` — assets and moving an Expense to an asset.
- `docs/DEVELOPMENT.md` — setup, commands, and safety notes.
- `docs/HOSTING.md` — running on the home PC with Tailscale: scripts, scheduled tasks, backups.
- `docs/GMAIL_SETUP.md` — Gmail OAuth credential setup (only for auth/credential problems).
- `docs/MULTI_OWNER.md` — owner model, owner-scoped tables, per-owner Gmail sync and tokens, dashboard owner selection. Read when touching accounts, transactions, Gmail sync, or dashboard queries.
- `docs/GMAIL_SYNC_LOG.md` — sync history and unhandled transaction-like emails.
- `docs/GMAIL_RESYNC.md` — importing one old or missed email again by hand.
- `docs/SCHEDULE.md` — Google Calendar schedule: setup, sync, overlap and free-time rules.
- `docs/SHEETS_REPORT.md` — "Export to Sheets" expense report (`app/reports`): token, tabs, formulas, setup.
- `docs/BUCKET_LIST.md` — bucket list: categories, sections, savings plan, routes.
- `docs/todo/` — one file per unimplemented feature design. Read only the file for the task at hand.

## Token Efficiency

- Never scan or read the entire repository unless explicitly requested.
- Start with relevant entry points, targeted searches, and task-specific files.
- Follow direct dependencies only as needed to understand the implementation.
- Read documentation only when it answers a task-specific question.
- Do not reread files already inspected unless they may have changed.
- Keep command output targeted. Avoid dumping entire files, directory trees, or large logs.
- Do not repeat established project context or generate unsolicited documentation and summaries.
- Keep progress updates concise. Report findings, decisions, and blockers.

### File Output Efficiency

1. Never output an entire file if only part of it changed, regardless of file size. Never re-print unchanged imports, functions, or boilerplate.
2. Code changes the person applies manually: deliver one unified-diff patch file covering every changed and new file, and nothing else (no full files).
   - Paths are relative to the repo root (`--- a/app/gmail/blu.go` / `+++ b/app/gmail/blu.go`). New files use `--- /dev/null`.
   - Keep each file's existing line endings (many files are CRLF).
   - Check that it applies (`git apply --check`) before handing it over, and give the command: `git apply <name>.patch`.
   - Do not add `// UPDATED` or similar marker comments to changed code. Explain in prose only if needed.
3. When editing files directly, make the changes in place and report only the affected files and a concise change summary.
4. New `*_test.go` files remain blocked by the test pause in "Testing".

### Documentation Organization

- Keep `CLAUDE.md` short.
- Put new topics in their own file under `docs/` (designs in `docs/todo/`) and add a one-line pointer here.
- Do not append large sections to existing docs.


## Definition of Done
A change is complete when it:
- Implements only the requested scope.
- Follows existing architecture and patterns.
- Includes no new test files while the test pause in "Testing" is active; lists new untested behavior under remaining risks.
- Has no unrelated modifications.
- Reports changed files, executed tests, and remaining risks or assumptions.