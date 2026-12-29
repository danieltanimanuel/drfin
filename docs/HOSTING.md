# Hosting on the home PC (Tailscale)

drfin listens on `localhost:8080` and has no login. `tailscale serve --bg 8080` shares it with the tailnet only. Never enable `tailscale funnel`.

| Script | Purpose |
|---|---|
| `scripts/setup-tasks.ps1` | One-time setup: sleep after 5 idle minutes, no wake timers, Tailscale unattended mode, the tasks below. Rerun after moving the repo. |
| `scripts/keep-awake.ps1` | Task `drfin-awake`, at logon: holds off sleep while drfin has an open connection or a sync/backup is running. |
| `scripts/tailscale.ps1 on\|off\|status` | Connect or disconnect Tailscale. |
| `scripts/startup.ps1` | Task `drfin-start`, at logon: connect Tailscale and run `restart.ps1`. |
| `scripts/drfin.ps1 status\|update\|rollback` | Show, update or roll back the installed version. Starts task `drfin-update` or `drfin-rollback` (`scripts/update.ps1`, no trigger) and shows its log. |
| `scripts/backup.ps1` | Task `drfin-backup`, daily 21:30: dump to `D:\drfin-backups`, keep 30; then an `age`-encrypted copy to `G:\My Drive\drfin-backups` (Google Drive for desktop), keeping 7 daily plus 12 monthly. Skipped, local dump kept, when `age`, `~\.drfin\backup-recipient.txt` (public key) or the folder is missing. The private key lives only in the password manager. |

Task `drfin-sync` posts to `/scan-email` at 07:00, 13:00 and 21:00. Task `drfin-bond-calendar` posts to `/assets/bond-calendar/sync` at 07:15. Missed runs start when the PC is available again.

## Update

Run at the PC, with everything committed and pushed:

- `.\scripts\drfin.ps1 status`: current version and new commits on `origin/main`.
- `.\scripts\drfin.ps1 update`: compile the new version in a temporary folder, back up, switch, restart, open the dashboard. If it does not start, the previous version is restored and the failed commit is refused until a newer one is pushed.
- `.\scripts\drfin.ps1 rollback`: return to the version before the last update. Code only; data stays.

Both refuse when `resources/SQL/` differs between the versions: apply the SQL by hand (see `CLAUDE.md`), then `git pull --ff-only` and `.\restart.ps1`. After a rollback the repo is on a detached commit; the next `update` returns it to `main`.

State and log are in `~\.drfin` (`update.log`, `update-previous.txt`, `update-failed.txt`). Running it from the phone over SSH is not built: `docs/todo/phone-update.md`.

## Remote wake

Sleep the PC, do not shut it down: drfin starts only after sign-in. Only `wake` (and the keyboard or mouse) should turn it on.

From the phone, connect with Termius over Tailscale to the TV box (port 8022) and run `wake`, a small Python script in Termux that sends a Wake-on-LAN packet to the PC. Termux:Boot starts `sshd` after the box reboots.

## Restore

Restore a dump into an empty database: `pg_restore -h localhost -U postgres -d <database> <file>`.

A Drive copy must be decrypted first: `age -d -i <private-key-file> -o <file>.dump <file>.dump.age`. Delete the key file afterwards.
