# Resync an old Gmail message

A sync skips an email when either is true:

- `processed_gmail_messages` has it as `success` for that owner.
- Its date is at or before the owner's checkpoint (`last_email.internal_date`).

To import it again, undo both for that email, then run a normal sync.

## Before you start

- **An empty `transaction_id` does not mean the email was missed.** Links were only saved from about 2 December 2026. Always do step 2, or you will import a duplicate and change balances twice.
- The parser must support the email. If it did nothing the first time, fix the parser and run `.\restart.ps1` first.
- Moving the checkpoint back is safe for `success` emails: they are still skipped. Any other supported email after the new checkpoint (`failed`, or never recorded) is imported too.
- Take a backup first (`docs/HOSTING.md`) if you resync more than a few emails.

Open `psql` in your own terminal (Claude's session is read-only) and keep it open for all steps:

```
psql -h localhost -U postgres -d postgres
```

## 1. Find the email

Set the owner and the day (WIB), then list that day's emails:

```sql
\set owner 2
\set day '2026-12-16'

SELECT gmail_message_id, status, transaction_id,
       to_timestamp(internal_date / 1000) AT TIME ZONE 'Asia/Jakarta' AS received
FROM processed_gmail_messages
WHERE owner_id = :owner
  AND (to_timestamp(internal_date / 1000) AT TIME ZONE 'Asia/Jakarta')::date = :'day'
ORDER BY internal_date;
```

Match `received` with the time shown in Gmail, then set the id:

```sql
\set msg 'PASTE_GMAIL_MESSAGE_ID'
```

Not listed? The email was never processed. Skip to "Email not in the list" below.

## 2. Check that it is not already imported

```sql
SELECT t.id, t.trade_date, t.amount, a.name AS account, d.name AS destination, t.description, t.status
FROM transactions t
JOIN accounts a ON a.id = t.account_id
LEFT JOIN accounts d ON d.id = t.account_dest_id
WHERE (a.owner_id = :owner OR d.owner_id = :owner)
  AND t.trade_date BETWEEN :'day'::date - 1 AND :'day'::date + 1
ORDER BY t.id;
```

- Already there and correct: stop.
- Already there but wrong: cancel it in the dashboard first. That reverses its balance change. Do not delete it with SQL.
- Not there: check that no manual entry or balance adjustment already covers it, then continue.

## 3. Allow the email to be imported again

```sql
BEGIN;

DELETE FROM processed_gmail_messages
WHERE owner_id = :owner AND gmail_message_id = :'msg'
RETURNING internal_date AS msg_date \gset

UPDATE last_email
SET internal_date = LEAST(internal_date, :msg_date - 1000)
WHERE owner_id = :owner;
```

The `UPDATE` must report `UPDATE 1`. Then run `COMMIT;`. If anything looks wrong, run `ROLLBACK;`.

## 4. Sync that owner

Use the sync button in the dashboard, or PowerShell:

```powershell
Invoke-RestMethod -Method Post "http://localhost:8080/scan-email?owner=2"
```

## 5. Check the result

```sql
SELECT status, transaction_id, error_message
FROM processed_gmail_messages
WHERE owner_id = :owner AND gmail_message_id = :'msg';
```

- `success` with a `transaction_id`: done. Check the account balances in the dashboard.
- `success` without one: the email needs no transaction (for example a pocket created with no deposit).
- `failed`: read `error_message`, fix the cause and sync again. Later emails of that owner wait until it succeeds. Any transaction saved before the error stays, so repeat step 2 before retrying.

To give up on a failed email so the later ones can continue:

```sql
UPDATE processed_gmail_messages SET status = 'success'
WHERE owner_id = :owner AND gmail_message_id = :'msg' AND status = 'failed';
```

The checkpoint can stay at the old date. It moves forward with the next new email, and emails already imported are skipped.

## Email not in the list

Only the checkpoint needs to move. Set it just before the time Gmail shows (WIB), then do steps 2, 4 and 5:

```sql
UPDATE last_email
SET internal_date = LEAST(internal_date,
    (extract(epoch FROM timestamptz '2026-12-16 07:19:00+07') * 1000)::bigint)
WHERE owner_id = :owner;
```

Every supported email after that time that was never processed is imported too. Do not go back further than needed.
