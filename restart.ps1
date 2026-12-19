# Restarts the dev server: "go run ." in its own cmd window.

# Close the window opened by a previous run, together with go and the app.
Get-CimInstance Win32_Process -Filter "Name='cmd.exe'" |
    Where-Object { $_.CommandLine -like '*title drfin-server*' } |
    ForEach-Object { taskkill /T /F /PID $_.ProcessId | Out-Null }

# Stop a drfin started by hand. Anything else on the port is left alone.
$listener = Get-NetTCPConnection -LocalPort 8080 -State Listen -ErrorAction SilentlyContinue | Select-Object -First 1
if ($listener) {
    $owner = Get-Process -Id $listener.OwningProcess
    if ($owner.ProcessName -ne 'drfin') {
        Write-Output "Port 8080 is used by $($owner.ProcessName) (PID $($owner.Id)). Not restarting."
        exit 1
    }
    Stop-Process -Id $owner.Id -Force
    Start-Sleep -Seconds 1
}

# lib/pq reads PGOPTIONS; an inherited read-only setting would block every write.
Remove-Item Env:PGOPTIONS -ErrorAction SilentlyContinue
$window = Start-Process cmd.exe -ArgumentList '/k', 'title drfin-server && go run .' -WorkingDirectory $PSScriptRoot -PassThru

for ($i = 0; $i -lt 90; $i++) {
    Start-Sleep -Seconds 1
    if (Get-NetTCPConnection -LocalPort 8080 -State Listen -ErrorAction SilentlyContinue) {
        Write-Output 'drfin is running on localhost:8080'
        exit 0
    }
    # go.exe gone without a listener means the compile or startup failed.
    if ($i -ge 3 -and -not (Get-CimInstance Win32_Process -Filter "ParentProcessId=$($window.Id) AND Name='go.exe'")) {
        break
    }
}
Write-Output 'drfin did not start. See the drfin-server window for the error.'
exit 1
