# Schedule (Google Calendar, read-only)

`/dashboard?view=schedule` shows each owner's chosen Google calendars (the primary one by default): the next 7 days, a week or month summary, overlaps and shared free time. The schedule never writes to Google Calendar (bond reminders do: see ASSETS.md). Nothing here touches money or balances.

## Setup (once)

1. Google Cloud Console, the project of `resources/drfin-secret.json`: enable **Google Calendar API**, and add the scope `.../auth/calendar.readonly` on the OAuth consent screen.
2. Run `resources/SQL/schedule.sql`, then `resources/SQL/schedule_calendars.sql`.
3. Per owner: `go run . -authorize-calendar <id>` and sign in with that owner's Google account. The token goes to `tokens/<id>-calendar.json` (git-ignored with `tokens/`). It is separate from the Gmail token `tokens/<id>.json`.

## Choosing calendars

The "Calendars" popup lists each account's calendars live from Google and stores the choice in `calendar_sources`. A change takes effect on the next sync.

- **Off**: not imported; events already stored are removed on the next sync. If everything is Off, the primary calendar is used.
- **Mine** (`personal`): counts exactly like the primary calendar. The same event (iCalUID + start) in two of one owner's calendars is shown once.
- **Shared** (`household`): own lane and own summary. Blocks free time, but is not anyone's busy hours, double booking or both-busy. Counts as together only if at least two owners' `users.email` are invited. Not available for a primary calendar.
- A Shared calendar chosen by several owners is fetched once, by the lowest owner id. If that owner's sync fails, the calendar is not refreshed.
- A Shared event that is also on an owner's own calendar is shown only there. If both owners set the same calendar to Mine, its events count as together.

## Sync

- `POST /schedule/sync[?owner=<id>]` (the page's "Sync calendar" button syncs every owner). JSON result per owner, like `/scan-email`.
- Each sync re-reads the window from 13 months back to 3 months ahead (`syncWindow`), recurring events expanded, and makes `calendar_events` match it in one DB transaction: upsert by `(owner_id, calendar_id, google_event_id)`, delete rows Google no longer returns. Events outside the window are kept. If one calendar fails, nothing is written for that owner.
- Skipped: cancelled events, events the owner declined, working-location markers.
- Result per owner in `calendar_sync_state` (a failure keeps the last successful time).

## Activity categories

`activity_categories` (seeded) and `activity_rules` (keyword → category, priority). A rule matches when the normalized keyword (`categoryrules.Normalize`) is contained in the event's title + location; higher priority wins, then the longer keyword. Categories are only set by rules and are recomputed for every event after each sync and each rule change (`Service.ApplyRules`). Edit rules in the "Activity rules" popup.

## Calculations (`app/schedule/overlap.go`, `service.go`)

Times are WIB (UTC+7). Only timed, busy events (not all-day, not "free") count toward hours, overlaps and free time.

- **Double-booked**: two events of the same owner overlap. Shown for the selected owner, or all owners in the All view.
- **Both busy**: different events of two owners overlap. Always all owners.
- **Together**: an event that is on both calendars (same iCalUID) or lists the other owner's `users.email` as attendee. Not counted as a clash.
- **Busy hours**: union of busy intervals clipped to the period, so overlapping events are not counted twice. The delta compares with the previous week or month. Category hours are per event and may add up to more than busy hours.
- **Free together** (week view only): gaps of at least 1 hour in weekday 18:00–22:00 and weekend 08:00–22:00 (`freeWindow`) where no owner is busy, from now on.

## Not implemented

See `docs/todo/schedule-extras.md`. No incremental sync (syncToken); no manual per-event category.

## Verification status

No automated tests (test pause). Untested: overlap, union and free-slot logic, all-day and midnight-crossing events, deletion sync, Shared calendar de-duplication, removal of switched-off calendars, rule matching, the OAuth flow. Checked manually: pages render with no events; sync without a token reports the `-authorize-calendar` command.
