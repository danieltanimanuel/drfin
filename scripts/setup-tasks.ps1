# One-time PC setup; safe to run again. Sleeps the PC after 5 idle minutes, lets
# Tailscale stay connected without a login, and registers the drfin tasks.
$tailscale = "$env:ProgramFiles\Tailscale\tailscale.exe"
$user = "$env:USERDOMAIN\$env:USERNAME"

powercfg /change standby-timeout-ac 5
# Also 5 minutes after a remote wake (hidden setting, default about 2), and no
# wake timers, so no scheduled task or update turns the PC on.
powercfg /setacvalueindex SCHEME_CURRENT SUB_SLEEP 7bc4a2f9-d8fc-4469-b07b-33eb785aaca0 300
powercfg /setacvalueindex SCHEME_CURRENT SUB_SLEEP RTCWAKE 0
powercfg /setactive SCHEME_CURRENT
& $tailscale set --unattended=true

function Register-DrfinTask($Name, $Execute, $Argument, $Trigger) {
    $action = New-ScheduledTaskAction -Execute $Execute -Argument $Argument
    $settings = New-ScheduledTaskSettingsSet -StartWhenAvailable -AllowStartIfOnBatteries `
        -DontStopIfGoingOnBatteries -ExecutionTimeLimit ([TimeSpan]::Zero)
    $when = if ($Trigger) { @{ Trigger = $Trigger } } else { @{} }
    Register-ScheduledTask -TaskName $Name -Action $action @when -Settings $settings -Force |
        Format-Table TaskName, State -AutoSize
}

$run = '-NoProfile -ExecutionPolicy Bypass -File "{0}"'

Register-DrfinTask 'drfin-start' 'powershell.exe' ($run -f "$PSScriptRoot\startup.ps1") `
    (New-ScheduledTaskTrigger -AtLogOn -User $user)

Register-DrfinTask 'drfin-awake' 'powershell.exe' ('-WindowStyle Hidden ' + ($run -f "$PSScriptRoot\keep-awake.ps1")) `
    (New-ScheduledTaskTrigger -AtLogOn -User $user)

Register-DrfinTask 'drfin-sync' 'curl.exe' '-s -X POST http://localhost:8080/scan-email' `
    ('07:00', '13:00', '21:00' | ForEach-Object { New-ScheduledTaskTrigger -Daily -At $_ })

Register-DrfinTask 'drfin-bond-calendar' 'curl.exe' '-s -X POST http://localhost:8080/assets/bond-calendar/sync' `
    (New-ScheduledTaskTrigger -Daily -At '07:15')

Register-DrfinTask 'drfin-backup' 'powershell.exe' ($run -f "$PSScriptRoot\backup.ps1") `
    (New-ScheduledTaskTrigger -Daily -At '21:30')

# No trigger: started by scripts\drfin.ps1.
Register-DrfinTask 'drfin-update' 'powershell.exe' ($run -f "$PSScriptRoot\update.ps1")
Register-DrfinTask 'drfin-rollback' 'powershell.exe' (($run -f "$PSScriptRoot\update.ps1") + ' -Rollback')
