# Windows 10/11 installer for VSON WP9516 Go Print Studio & AppSocket daemon.
# Run in PowerShell (Run as Administrator to register the Windows TCP/IP printer port).

$ErrorActionPreference = "Stop"

$ProjectDir = Split-Path -Parent $PSScriptRoot
$BinPath = Join-Path $ProjectDir "bin\wp9516.exe"
$TaskName = "VSON-WP9516-Daemon"

Write-Host "==> 1. Building pure-Go Windows binary (bin\wp9516.exe) with WinRT BLE..."
New-Item -ItemType Directory -Force -Path (Join-Path $ProjectDir "bin") | Out-Null
Push-Location $ProjectDir
try {
    $env:CGO_ENABLED = "0"
    go build -o $BinPath .\cmd\wp9516
} finally {
    Pop-Location
}

Write-Host "==> 2. Registering user logon task for wp9516.exe serve (:9516 HTTP + :9100 Raw TCP)..."
$Action = New-ScheduledTaskAction -Execute $BinPath -Argument "serve --http 0.0.0.0:9516 --raw 0.0.0.0:9100" -WorkingDirectory $ProjectDir
$Trigger = New-ScheduledTaskTrigger -AtLogOn -User $env:USERNAME
$Settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit ([TimeSpan]::Zero)
Register-ScheduledTask -TaskName $TaskName -Action $Action -Trigger $Trigger -Settings $Settings -Force | Out-Null
Start-ScheduledTask -TaskName $TaskName

Write-Host "==> 3. Creating Windows Standard TCP/IP Port (127.0.0.1:9100)..."
try {
    if (-not (Get-PrinterPort -Name "WP9516_TCP_9100" -ErrorAction SilentlyContinue)) {
        Add-PrinterPort -Name "WP9516_TCP_9100" -PrinterHostAddress "127.0.0.1" -PortNumber 9100
    }
    Write-Host "    Port 'WP9516_TCP_9100' ready! You can attach any Generic/Text or PDF/PS Windows printer to this port,"
    Write-Host "    or print directly from the Print Studio at http://localhost:9516."
} catch {
    Write-Warning "Skipping Windows printer port registration (re-run PowerShell as Administrator to add port WP9516_TCP_9100)."
}

Write-Host ""
Write-Host "Done! Print Studio is running at http://localhost:9516"
