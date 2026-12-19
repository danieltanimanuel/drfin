-- Schedule: choose calendars per owner (personal or household). Run once, after schedule.sql.
CREATE TABLE IF NOT EXISTS public.calendar_sources (
    id                 integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    owner_id           integer NOT NULL REFERENCES public.users(id),
    google_calendar_id varchar(1024) NOT NULL,   -- 'primary' for the primary calendar
    name               text NOT NULL DEFAULT '',
    role               varchar(20) NOT NULL CHECK (role IN ('personal','household')),
    UNIQUE (owner_id, google_calendar_id)
);
ALTER TABLE public.calendar_events ADD COLUMN calendar_id varchar(1024) NOT NULL DEFAULT 'primary';
ALTER TABLE public.calendar_events ADD COLUMN household boolean NOT NULL DEFAULT false;
ALTER TABLE public.calendar_events DROP CONSTRAINT calendar_events_owner_id_google_event_id_key;
ALTER TABLE public.calendar_events ADD CONSTRAINT calendar_events_owner_cal_event_key
    UNIQUE (owner_id, calendar_id, google_event_id);
