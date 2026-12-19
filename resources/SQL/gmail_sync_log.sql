-- Gmail sync history. Run once, after the other scripts.
CREATE TABLE IF NOT EXISTS public.gmail_sync_runs (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    owner_id        integer NOT NULL REFERENCES public.users(id),
    gmail_address   varchar(320),
    started_at      timestamptz NOT NULL DEFAULT now(),
    finished_at     timestamptz,
    status          varchar(20) NOT NULL DEFAULT 'running'
                    CHECK (status IN ('running','success','failed')),
    found           integer NOT NULL DEFAULT 0,
    imported        integer NOT NULL DEFAULT 0,
    skipped         integer NOT NULL DEFAULT 0,
    failed          integer NOT NULL DEFAULT 0,
    error_message   text,
    discovery_error text
);
CREATE INDEX IF NOT EXISTS idx_gmail_sync_runs_owner
    ON public.gmail_sync_runs (owner_id, started_at DESC);

CREATE TABLE IF NOT EXISTS public.gmail_sync_run_emails (
    id                bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    run_id            bigint NOT NULL REFERENCES public.gmail_sync_runs(id) ON DELETE CASCADE,
    gmail_message_id  varchar(200) NOT NULL,
    rfc822_message_id text,
    sender            text,
    subject           text,
    internal_date     bigint NOT NULL DEFAULT 0,
    outcome           varchar(20) NOT NULL
                      CHECK (outcome IN ('imported','failed','unsupported','candidate')),
    error_message     text,
    transaction_id    bigint
);
CREATE INDEX IF NOT EXISTS idx_gmail_sync_run_emails_run
    ON public.gmail_sync_run_emails (run_id);
