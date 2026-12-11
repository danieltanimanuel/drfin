-- Backup
BEGIN;
CREATE SCHEMA bak_20261128;
CREATE TABLE bak_20261128.accounts      AS TABLE accounts;
CREATE TABLE bak_20261128.transactions  AS TABLE transactions;
CREATE TABLE bak_20261128.processed_gmail_messages AS TABLE processed_gmail_messages; -- name assumed
CREATE TABLE bak_20261128.last_email    AS TABLE last_email;
COMMIT;

--Restore
BEGIN;
TRUNCATE accounts, transactions, processed_gmail_messages, last_email;
INSERT INTO accounts        SELECT * FROM bak_20261128.accounts;
INSERT INTO transactions    SELECT * FROM bak_20261128.transactions;
INSERT INTO processed_gmail_messages SELECT * FROM bak_20261128.processed_gmail_messages;
INSERT INTO last_email      SELECT * FROM bak_20261128.last_email;
COMMIT;

DROP SCHEMA IF EXISTS bak_20261128 CASCADE;