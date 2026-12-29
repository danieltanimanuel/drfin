# Update drfin from the phone (not implemented)

Built: steps 1 and 2 of "Order of work" (`scripts/drfin.ps1`, `scripts/update.ps1`, the two tasks; see `docs/HOSTING.md`). Not built: the `menu` action, SSH and Termius.

Goal: from Termius, install the newest `main` on the home PC, with a backup first and an automatic return to the previous version if drfin does not start.

Not in scope: running SQL files, updating to another branch, waking the PC (see `docs/HOSTING.md`), restoring a database.

## Use

Connect to the PC in Termius. The login opens this menu and nothing else:

```
drfin 761f665, running. 2 new commits:
  abc1234 Fix sorting card
  def5678 Add yearly chart
Type update, rollback, or Enter to quit:
```

On the PC the same actions are `.\scripts\drfin.ps1 status|update|rollback`.

## Design

```
Termius --SSH over Tailscale--> drfin.ps1 menu --starts--> task drfin-update --> update.ps1
                                      ^------------ shows ~\.drfin\update.log ------'
```

The SSH login only starts a scheduled task and shows its log. The work runs in the signed-in desktop session, because an SSH login:

- may not be able to use the GitHub sign-in stored by Git Credential Manager;
- does not normally see the Google Drive `G:` drive, so the off-site copy would be skipped;
- can take the server down with it when it closes.

It also means a dropped phone connection does not interrupt an update. The user must be signed in to Windows (locked is fine); otherwise the menu says so and stops.

## `update` steps

Each step stops the update on failure. Until step 7 the running version is untouched.

1. Refuse if another update, `drfin-sync` or `drfin-backup` is running.
2. Refuse if `git status --porcelain` shows anything, or if HEAD is neither `main` nor the commit left by a rollback.
3. `git fetch`, with prompts disabled so an expired GitHub sign-in fails instead of waiting. Stop with "already up to date" when there is nothing new.
4. Refuse if:
   - `main` cannot fast-forward to `origin/main`;
   - `origin/main` is the commit that failed last time (`~\.drfin\update-failed.txt`);
   - anything under `resources/SQL/` changed. Schema changes are done at the PC, with approval, as CLAUDE.md requires.
5. Compile the new commit in a temporary git worktree, then remove the worktree. `restart.ps1` stops the old server before compiling, so without this a compile error means downtime.
6. Run `scripts/backup.ps1`. Exit 1 (no local dump) stops the update. Exit 2 (off-site copy failed) is a warning.
7. Save the current commit to `~\.drfin\update-previous.txt`, switch to `main`, and `git merge --ff-only` to the commit checked above.
8. Run `restart.ps1`, then require HTTP 200 from `http://localhost:8080/dashboard`.
9. If step 8 fails: record the failed commit, `git switch --detach` to the previous one, restart, check again, and report both results.

## `rollback` steps

Same checks as 1 and 2, then switch to the commit in `update-previous.txt`, restart and check. Refuse if `resources/SQL/` differs between the two commits.

It changes code only. Transactions synced or edited by the newer version stay. Never restore a dump automatically: that would delete everything recorded since.

## Files

| File | Change |
|---|---|
| `scripts/drfin.ps1` | New. Menu, `status`, starts the tasks, shows the log. |
| `scripts/update.ps1` | New. The steps above; `-Rollback` for the other direction. |
| `scripts/setup-tasks.ps1` | Tasks `drfin-update` and `drfin-rollback`, without a trigger. |
| `scripts/keep-awake.ps1` | Add both tasks to the list that holds off sleep (the PC sleeps after 5 idle minutes). |
| `docs/HOSTING.md` | Usage, SSH setup, how to revoke a key. |

No Go code, database or dependency changes. `restart.ps1` and `backup.ps1` stay as they are.

The compile check uses `go build` into a temporary folder. CLAUDE.md says not to run `go build` after code changes; this is a script step, not that workflow, and needs the user's OK.

## Security

drfin has no login and this PC holds the financial data, so SSH is limited in four ways:

1. **Network:** disable the firewall rule that Windows creates for OpenSSH (it is not limited to Tailscale). Add one that allows port 22 only on the Tailscale interface, from `100.64.0.0/10`. No router port forwarding.
2. **Login:** keys only (`PasswordAuthentication no`, `KbdInteractiveAuthentication no`), one allowed user. A separate key made in Termius, protected by the phone's biometric lock.
3. **Command:** the key is entered as `restrict,pty,command="powershell -NoProfile -ExecutionPolicy Bypass -File <repo>\scripts\drfin.ps1 menu"`. It gives the menu, never a shell or port forwarding.
4. **Input:** the menu compares the typed word with the fixed list. It never runs or evaluates typed text, nor `SSH_ORIGINAL_COMMAND`.

The Windows account is an administrator, so sshd reads keys from `C:\ProgramData\ssh\administrators_authorized_keys` (writable by Administrators and SYSTEM only), not from `~\.ssh`.

Remaining risk: `update` runs whatever is on `main`. Anyone who can push there can run code on this PC. Keep two-factor sign-in on for GitHub, and read the commit list before typing `update`.

## Order of work

1. **Scripts, at the PC.** Write both scripts and the task changes. No SSH yet. Useful on its own: one command replaces the manual steps.
2. **Test at the PC** (below).
3. **SSH, in an administrator PowerShell, by the user.** Install OpenSSH Server, apply the four limits, and only then set the service to start automatically.
4. **Termius.** Add the PC as a second host with the new key. Test on mobile data, not home Wi-Fi.
5. **Docs.** Move the usage to `HOSTING.md` and delete this file.

Stop after 2 if updating at the PC turns out to be enough.

## Tests

By hand; there are no automated tests for scripts. The failure cases use a throwaway clone with its own local remote, a different port, stub backup and restart scripts, and its own state folder, so real data and `main` are not touched. `update.ps1` therefore takes the repo path, state folder and port as parameters.

| Case | Expected |
|---|---|
| Nothing new | "Already up to date", no restart |
| Uncommitted file | Refused, server untouched |
| Changed file in `resources/SQL/` | Refused, server untouched |
| Compile error | Stopped at step 5, server untouched |
| Backup fails | Stopped at step 6, server untouched |
| Compiles but exits at startup | Returned to the previous version, commit recorded |
| Same failed commit again | Refused |
| Phone disconnects during an update | Update finishes, log shows the result |
| Other text typed in the menu | Refused, nothing runs |
| SSH from home Wi-Fi without Tailscale | No connection |
| SSH with a password | Refused |

One real update and one real rollback at the end.

## Undo

Remove the key line to block the phone at once. To remove the feature: uninstall OpenSSH Server, delete the firewall rule, and unregister `drfin-update` and `drfin-rollback`. drfin keeps running throughout.
