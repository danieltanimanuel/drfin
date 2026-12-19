# Dumps the database to $Folder and keeps the newest $Keep dumps.
# The password comes from pgpass.conf.
param(
    [string]$Folder = 'D:\drfin-backups',
    [int]$Keep = 30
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
