# Installs the newest origin/main: check, compile, back up, switch, restart. Goes
# back to the previous version when the new one does not start. -Rollback returns
# to the version before the last update. Code only: the database is never changed.
# Run by the "drfin-update" and "drfin-rollback" tasks; see scripts\drfin.ps1.
param(
    [switch]$Rollback,
    [string]$Repo = (Split-Path $PSScriptRoot),
    [string]$State = (Join-Path $HOME '.drfin'),
    [int]$Port = 8080
)

# git writes progress to stderr, which must not stop the script; exit codes decide.
$ErrorActionPreference = 'Continue'
# An expired GitHub sign-in must fail, not wait for a prompt nobody sees.
$env:GIT_TERMINAL_PROMPT = '0'
$env:GCM_INTERACTIVE = 'never'

$log = Join-Path $State 'update.log'
$previousFile = Join-Path $State 'update-previous.txt'   # line 1: version before, line 2: version installed
$failedFile = Join-Path $State 'update-failed.txt'

function Write-Log($Text) {
    $line = '{0:HH:mm:ss} {1}' -f (Get-Date), $Text
    Write-Host $line
    [IO.File]::AppendAllText($log, "$line`r`n")
}

function Stop-Update($Text) { throw "STOPPED: $Text" }

# Runs git in the repo, logs its output and stops on failure.
function Invoke-Git {
    & git -C $Repo @args 2>&1 | ForEach-Object { Write-Log "  $_" }
    if ($LASTEXITCODE -ne 0) { Stop-Update "git $($args[0]) failed." }
}

function Get-Commit($Name) {
    $sha = & git -C $Repo rev-parse --verify --quiet "$Name^{commit}"
    if ($LASTEXITCODE -ne 0) { Stop-Update "Commit $Name not found." }
    $sha
}

function Get-Short($Sha) { & git -C $Repo log -1 --format='%h %s' $Sha }

function Assert-SameSchema($From, $To) {
    $sql = @(& git -C $Repo diff --name-only $From $To -- resources/SQL)
    if ($LASTEXITCODE -ne 0) { Stop-Update 'Could not compare the SQL files.' }
    if ($sql) { Stop-Update "The database files differ ($($sql -join ', ')). Do this one by hand at the PC." }
}

# Compiles a commit in its own folder, so a compile error leaves the server alone.
function Assert-Compiles($Sha) {
    $folder = Join-Path ([IO.Path]::GetTempPath()) "drfin-check-$PID"
    try {
        Invoke-Git worktree add --quiet --detach $folder $Sha
        Push-Location $folder
        try {
            & go build -buildvcs=false -o (Join-Path $folder 'check.exe') . 2>&1 | ForEach-Object { Write-Log "  $_" }
            $code = $LASTEXITCODE
        } finally { Pop-Location }
        if ($code -ne 0) { Stop-Update 'The new version does not compile.' }
    } finally {
        & git -C $Repo worktree remove --force $folder 2>&1 | Out-Null
        if (Test-Path $folder) { Write-Log "WARNING: could not remove $folder" }
    }
}

# Restarts drfin and reports whether the dashboard answers.
function Test-Restart {
    & (Join-Path $Repo 'restart.ps1') 2>&1 | ForEach-Object { Write-Log "  $_" }
    if ($LASTEXITCODE -ne 0) { return $false }
    for ($i = 0; $i -lt 3; $i++) {
        try {
            $r = Invoke-WebRequest "http://localhost:$Port/dashboard" -UseBasicParsing -TimeoutSec 30
            if ($r.StatusCode -eq 200) { return $true }
        } catch { Write-Log "  Dashboard: $($_.Exception.Message)" }
        Start-Sleep -Seconds 2
    }
    $false
}

New-Item -ItemType Directory -Force $State | Out-Null
# Held until this process ends, so an update and a rollback never overlap.
try { $lock = [IO.File]::Open((Join-Path $State 'update.lock'), 'OpenOrCreate', 'ReadWrite', 'None') }
catch { Write-Host 'STOPPED: Another update is running.'; exit 1 }
[IO.File]::WriteAllText($log, '')

try {
    $busy = Get-ScheduledTask -TaskName drfin-sync, drfin-backup -ErrorAction SilentlyContinue |
        Where-Object State -eq 'Running'
    if ($busy) { Stop-Update "$($busy.TaskName -join ' and ') is running. Try again in a minute." }

    $changes = @(& git -C $Repo status --porcelain)
    if ($LASTEXITCODE -ne 0) { Stop-Update 'git status failed.' }
    if ($changes) { Stop-Update "There are uncommitted changes ($($changes.Count) files)." }

    $current = Get-Commit HEAD
    $branch = & git -C $Repo symbolic-ref --short --quiet HEAD
    $saved = @(if (Test-Path $previousFile) { Get-Content $previousFile })
    if ($branch -ne 'main' -and ($branch -or $current -ne $saved[0])) {
        Stop-Update 'The repo is not on main.'
    }
    Write-Log "Current version: $(Get-Short $current)"

    if ($Rollback) {
        if (-not $saved) { Stop-Update 'No earlier update to go back from.' }
        if ($current -eq $saved[0]) { Write-Log 'DONE: Already on the previous version.'; exit 0 }
        if ($current -ne $saved[1]) { Stop-Update 'The current version was not installed by an update.' }
        $target = Get-Commit $saved[0]
        Assert-SameSchema $current $target

        Write-Log "Going back to: $(Get-Short $target)"
        Invoke-Git switch --quiet --detach $target
        if (Test-Restart) { Write-Log 'DONE: Previous version is running. Data was not changed.'; exit 0 }
        Write-Log 'The previous version did not start. Returning to the current one.'
        Invoke-Git switch --quiet main
        if (Test-Restart) { Stop-Update 'Rollback failed; the version from before it is running.' }
        Stop-Update 'Rollback failed and drfin is NOT running. See the drfin-server window.'
    }

    Invoke-Git fetch --quiet origin main
    $target = Get-Commit origin/main
    if ($current -eq $target) { Write-Log 'DONE: Already up to date.'; exit 0 }
    & git -C $Repo merge-base --is-ancestor main $target
    if ($LASTEXITCODE -ne 0) { Stop-Update 'main has commits that are not on GitHub.' }
    if ((Test-Path $failedFile) -and (Get-Content $failedFile -TotalCount 1) -eq $target) {
        Stop-Update "This version failed to start before: $(Get-Short $target)"
    }
    Assert-SameSchema $current $target

    Write-Log "New version: $(Get-Short $target)"
    Write-Log 'Compiling...'
    Assert-Compiles $target

    Write-Log 'Backing up...'
    & (Join-Path $Repo 'scripts\backup.ps1') 2>&1 | ForEach-Object { Write-Log "  $_" }
    if ($LASTEXITCODE -eq 2) { Write-Log 'WARNING: The local backup is fine, the offsite copy failed.' }
    elseif ($LASTEXITCODE -ne 0) { Stop-Update 'The backup failed.' }

    Write-Log 'Installing...'
    [IO.File]::WriteAllLines($previousFile, [string[]]($current, $target))
    try {
        Invoke-Git switch --quiet main
        Invoke-Git merge --quiet --ff-only $target
        $started = Test-Restart
    } catch {
        Write-Log "  $($_.Exception.Message)"
        $started = $false
    }
    if ($started) {
        Remove-Item $failedFile -ErrorAction SilentlyContinue
        Write-Log 'DONE: The new version is running.'
        exit 0
    }

    Write-Log 'The new version did not start. Going back.'
    [IO.File]::WriteAllText($failedFile, "$target`r`n")
    Invoke-Git switch --quiet --detach $current
    if (Test-Restart) { Stop-Update 'Update failed; the previous version is running.' }
    Stop-Update 'Update failed and drfin is NOT running. See the drfin-server window.'
} catch {
    Write-Log $_.Exception.Message
    exit 1
} finally {
    $lock.Dispose()
}
