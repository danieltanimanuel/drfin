-- Existing rows hold the placeholder 0 (or ids that no longer exist); they cannot be backfilled.
UPDATE processed_gmail_messages
SET transaction_id = NULL
WHERE transaction_id IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM transactions t WHERE t.id = processed_gmail_messages.transaction_id);

ALTER TABLE processed_gmail_messages
  ADD CONSTRAINT processed_gmail_transaction_id_fkey
  FOREIGN KEY (transaction_id) REFERENCES transactions (id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS idx_processed_gmail_transaction_id
  ON processed_gmail_messages (transaction_id);