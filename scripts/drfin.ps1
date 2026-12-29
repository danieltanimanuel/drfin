# Shows, updates or rolls back the installed drfin version:
# .\scripts\drfin.ps1 status | update | rollback
# The work runs in a scheduled task (scripts\update.ps1); this only shows its log.
param(
    [ValidateSet('status', 'update', 'rollback')]
    [string]$Action = 'status'
)

$repo = Split-Path $PSScriptRoot
$log = Join-Path $HOME '.drfin\update.log'

if ($Action -eq 'status') {
    $running = Get-NetTCPConnection -LocalPort 8080 -State Listen -ErrorAction SilentlyContinue
    $state = if ($running) { 'running' } else { 'NOT running' }
    Write-Output "drfin $(git -C $repo log -1 --format='%h %s'), $state"
    git -C $repo fetch --quiet origin main
    if ($LASTEXITCODE -ne 0) { Write-Output 'Could not check GitHub for new commits.'; exit 1 }
    $new = @(git -C $repo log --format='  %h %s' HEAD..origin/main)
    Write-Output "$($new.Count) new commits"
    $new
    exit 0
}

$busy = Get-ScheduledTask -TaskName drfin-update, drfin-rollback -ErrorAction SilentlyContinue |
    Where-Object State -eq 'Running'
if ($busy) { Write-Output "$($busy.TaskName) is already running."; exit 1 }

$task = "drfin-$Action"
Remove-Item $log -ErrorAction SilentlyContinue
try { Start-ScheduledTask -TaskName $task -ErrorAction Stop }
catch { Write-Output "Could not start $task. Run .\scripts\setup-tasks.ps1 first."; exit 1 }

for ($i = 0; $i -lt 30 -and -not (Test-Path $log); $i++) { Start-Sleep -Milliseconds 500 }
if (-not (Test-Path $log)) { Write-Output "$task did not start. Is the user signed in to Windows?"; exit 1 }

$shown = 0
do {
    # Read the state before the log, so the last lines are not missed.
    $running = (Get-ScheduledTask -TaskName $task).State -eq 'Running'
    $lines = @(Get-Content $log)
    $lines | Select-Object -Skip $shown
    $shown = $lines.Count
    if ($running) { Start-Sleep -Seconds 1 }
} while ($running)
exit (Get-ScheduledTaskInfo -TaskName $task).LastTaskResult
