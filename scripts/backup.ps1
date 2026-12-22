# Dumps the database to $Folder and keeps the newest $Keep dumps.
# The password comes from pgpass.conf.
# Then encrypts the dump with age to $OffsiteFolder (a synced Google Drive folder).
# $Recipient holds the age public key; the private key is never on this PC.
param(
    [string]$Folder = 'D:\drfin-backups',
    [int]$Keep = 30,
    [string]$OffsiteFolder = 'G:\My Drive\drfin-backups',
    [string]$Recipient = (Join-Path $HOME '.drfin\backup-recipient.txt'),
    [int]$KeepDaily = 7,
    [int]$KeepMonthly = 12
)

New-Item -ItemType Directory -Force $Folder | Out-Null
$file = Join-Path $Folder ("drfin-{0:yyyyMMdd-HHmmss}.dump" -f (Get-Date))

& "$env:ProgramFiles\PostgreSQL\16\bin\pg_dump.exe" -w -h localhost -U postgres -d postgres -Fc -f $file
if ($LASTEXITCODE -ne 0) {
    Remove-Item $file -ErrorAction SilentlyContinue
    Write-Output 'Backup failed.'
    exit 1
}

# Old dumps are removed only after a new one succeeded.
Get-ChildItem $Folder -Filter 'drfin-*.dump' |
    Sort-Object Name -Descending |
    Select-Object -Skip $Keep |
    Remove-Item
Write-Output "Backup written to $file"

# A missing piece skips the offsite copy; the local backup above still counts.
$age = Get-Command age -ErrorAction SilentlyContinue
$reason = if (-not $age) { 'age is not installed' }
    elseif (-not (Test-Path $Recipient)) { "no recipient file $Recipient" }
    elseif (-not (Test-Path $OffsiteFolder)) { "no folder $OffsiteFolder" }
if ($reason) {
    Write-Output "Offsite copy skipped: $reason"
    exit 0
}

$copy = Join-Path $OffsiteFolder ((Split-Path $file -Leaf) + '.age')
& $age.Source -R $Recipient -o $copy $file
if ($LASTEXITCODE -ne 0) {
    Remove-Item $copy -ErrorAction SilentlyContinue
    Write-Output 'Offsite copy failed.'
    exit 2
}

# Keep the newest $KeepDaily copies and the newest copy of each of the last $KeepMonthly months.
# Any error stops the script before something is removed.
$ErrorActionPreference = 'Stop'
$copies = @(Get-ChildItem $OffsiteFolder -Filter 'drfin-*.dump.age' | Sort-Object Name -Descending)
$months = $copies | Group-Object { $_.Name.Substring(6, 6) } | Select-Object -First $KeepMonthly
$retain = @($copies | Select-Object -First $KeepDaily) + @($months | ForEach-Object { $_.Group[0] })
$copies | Where-Object { $retain.FullName -notcontains $_.FullName } | Remove-Item
Write-Output "Offsite copy written to $copy"
