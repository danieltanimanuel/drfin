# Connects or disconnects Tailscale: .\scripts\tailscale.ps1 on | off | status
# "tailscale serve" settings are kept while disconnected.
param(
    [Parameter(Mandatory)]
    [ValidateSet('on', 'off', 'status')]
    [string]$Action
)

$tailscale = "$env:ProgramFiles\Tailscale\tailscale.exe"
switch ($Action) {
    'on'     { & $tailscale up }
    'off'    { & $tailscale down }
    'status' { & $tailscale status; & $tailscale serve status }
}
exit $LASTEXITCODE
