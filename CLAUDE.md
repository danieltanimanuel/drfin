# drfin — Claude Code Instructions

## Project
drfin is a personal finance tracker built with Go. It tracks accounts and transactions and imports supported bank notifications from Gmail.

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

## Financial Logic
- Trace the complete transaction and balance flow before making changes.
- Verify Expense, Income, and Transfer behavior separately.
- Use database transactions when multiple records or balances must change together.
- Understand existing numeric types and database precision before modifying monetary calculations.
- Avoid floating-point conversions. Do not assume `math/big.Float` is suitable for monetary arithmetic.
- `Adjustment` (looked up by name; Expense, Income and Transfer use hardcoded IDs 1, 2, 3) is a signed delta on one account with no destination. It is handled in `CreateTransaction`, `UpdateTransaction` and `reverseBalanceForCancel`. Do not add it to `applyBalance` or `reverseBalance`.
- `SplitTransaction` turns an Expense into a smaller Expense plus a negative Adjustment child (`parent_id` = the Expense, 0 everywhere else). `parent_id` is only used in the `transactions` module. The two amounts sum to the original, so no account balance is touched. Keep it that way.
- Trade dates are wall-clock: the forms send the typed time labelled UTC (`wallClockISO` in `dashboard.html`). Never convert with `toISOString()` or the browser's time zone.

## Testing
- Do not create, edit or hand over test files (`*_test.go`) for now. This pause overrides any "add tests" guidance in this file or in `docs/`. Say which new behavior is untested instead.
- Never claim tests passed unless they were executed successfully.
- Run focused tests first, followed by `go test ./...` and `go vet ./...` when feasible.
- Report executed commands, results, and unverified behavior.

## Project References
Read these only when relevant to the task:

- `docs/ARCHITECTURE.md` — project structure and request flow.
- `docs/FEATURES.md` — implemented features and what is not implemented.
- `docs/RISKS.md` — known correctness/reliability risks (read when touching Gmail sync, parsers, or balance logic).
- `docs/DATABASE.md` — PostgreSQL schema.
- `docs/DEVELOPMENT.md` — setup, commands, and safety notes.
- `docs/GMAIL_SETUP.md` — Gmail OAuth credential setup (only for auth/credential problems).
- `docs/MULTI_OWNER.md` — owner model, owner-scoped tables, per-owner Gmail sync and tokens, dashboard owner selection. Read when touching accounts, transactions, Gmail sync, or dashboard queries.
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

1. Never output an entire file if only part of it changed, regardless of file size.
   - If 1 line of a 1,000-line file changes, output only that line with minimal anchor context.
   - Never re-print unchanged imports, unchanged functions, or large boilerplate blocks.
2. Use anchor-based snippets:
   - Always state the target file path and the function/type/handler name.
   - Mark unchanged areas with `// ... existing code ...`.
   - Never use unified diff format or `+` / `-` line markers. Show the changed lines exactly as they should appear in the file, so they can be copied and pasted directly.
   - Do not add `// UPDATED` or similar marker comments to changed lines. Show the changed lines exactly as they should appear in the file. Add a short prose explanation of a line only if it is needed to understand the change. When a line is removed, say so in prose instead of showing it.
3. Full-file output is allowed only for a brand-new file that does not exist yet, and even then keep boilerplate minimal and relevant to the request. (New `*_test.go` files remain blocked by the test pause in "Testing".)
4. When editing files directly, make the changes in place and report only the affected files and a concise change summary.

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