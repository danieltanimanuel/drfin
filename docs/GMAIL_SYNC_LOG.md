# Gmail sync log

History of every `POST /scan-email`, one row per owner, including scheduled and failed runs.

- Schema: `resources/SQL/gmail_sync_log.sql` (`gmail_sync_runs`, `gmail_sync_run_emails`).
- Code: `app/synclog/` (SQL), `app/gmail/runlog.go` (collect, save, routes), `app/gmail/discover.go`.
- Routes: `GET /scan-email/runs[?owner=<id>]` (newest 100), `GET /scan-email/runs/{id}`.
- UI: sidebar **Sync log** popup with a Close button.

A logging problem is written to the server log and never fails a sync. Only email metadata is stored; error messages can include parsed transaction details.

Stored email outcomes: `imported`, `failed`, `unsupported` (currency), `candidate`. Already-imported and older emails are only counted as skipped. A `running` row with no live sync is shown as interrupted.

## Unhandled transaction-like emails (`candidate`)

After each sync a read-only search looks for emails no parser handles. It never imports or moves the checkpoint.

- Window: since the checkpoint the run started with, and at least 7 days.
- Search: bank senders or transaction words in the subject, without Promotions and Social (`discoveryFilter`), newest 200.
- Kept only if the subject or body has a currency followed by a number.
- Limits: a heuristic. Amounts only in images or attachments are missed; the same email is listed again by later runs while it is inside the window.
