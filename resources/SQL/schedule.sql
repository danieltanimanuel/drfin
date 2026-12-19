-- Schedule (Google Calendar import). Run once, after the other scripts.
-- Additive only: four new tables, no change to existing ones.
CREATE TABLE IF NOT EXISTS public.activity_categories (
    id   integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name varchar(50) NOT NULL UNIQUE
);
INSERT INTO public.activity_categories (name)
VALUES ('Work'), ('Family'), ('Sport'), ('Social'), ('Health'), ('Errand'), ('Other')
ON CONFLICT (name) DO NOTHING;

CREATE TABLE IF NOT EXISTS public.activity_rules (
    id          integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    keyword     varchar(100) NOT NULL,
    category_id integer NOT NULL REFERENCES public.activity_categories(id),
    priority    integer NOT NULL DEFAULT 0,
    UNIQUE (keyword)
);

CREATE TABLE IF NOT EXISTS public.calendar_events (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    owner_id        integer NOT NULL REFERENCES public.users(id),
    google_event_id varchar(1024) NOT NULL,
    ical_uid        varchar(1024),
    summary         text,
    location        text,
    start_at        timestamptz NOT NULL,
    end_at          timestamptz NOT NULL,
    all_day         boolean NOT NULL DEFAULT false,
    busy            boolean NOT NULL DEFAULT true,
    attendee_emails text[] NOT NULL DEFAULT '{}',
    category_id     integer REFERENCES public.activity_categories(id),
    synced_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (owner_id, google_event_id)
);
CREATE INDEX IF NOT EXISTS idx_calendar_events_owner_start
    ON public.calendar_events (owner_id, start_at);

CREATE TABLE IF NOT EXISTS public.calendar_sync_state (
    owner_id       integer PRIMARY KEY REFERENCES public.users(id),
    last_synced_at timestamptz,
    last_error     text
);
