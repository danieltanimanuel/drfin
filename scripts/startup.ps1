# Run at logon by the "drfin-start" task: connect Tailscale, then start drfin.
& "$PSScriptRoot\tailscale.ps1" on
& "$PSScriptRoot\..\restart.ps1"
