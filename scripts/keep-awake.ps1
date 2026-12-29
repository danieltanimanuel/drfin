# Holds off sleep while drfin is in use or a drfin job is running, so the short
# sleep timeout does not cut them off. It never wakes a sleeping PC.
Add-Type -Namespace Drfin -Name Power -MemberDefinition '[DllImport("kernel32.dll")] public static extern uint SetThreadExecutionState(uint flags);'
$release = [uint32]'0x80000000'   # ES_CONTINUOUS
$hold = [uint32]'0x80000001'      # ES_CONTINUOUS | ES_SYSTEM_REQUIRED

$held = $false
while ($true) {
    # A connection stays open for a while after each request, so polling sees it.
    $inUse = Get-NetTCPConnection -LocalPort 8080 -State Established -ErrorAction SilentlyContinue
    $job = Get-ScheduledTask -TaskName drfin-sync, drfin-backup, drfin-update, drfin-rollback -ErrorAction SilentlyContinue |
        Where-Object State -eq 'Running'
    $wanted = [bool]($inUse -or $job)
    # Call only on a change: calling every poll stopped the PC from sleeping.
    if ($wanted -ne $held) {
        $state = if ($wanted) { $hold } else { $release }
        [void][Drfin.Power]::SetThreadExecutionState($state)
        $held = $wanted
    }
    Start-Sleep -Seconds 30
}
