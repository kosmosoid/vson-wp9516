$ErrorActionPreference = "SilentlyContinue"
$TaskName = "VSON-WP9516-Daemon"

Write-Host "==> Stopping and removing VSON WP9516 Windows task..."
Stop-ScheduledTask -TaskName $TaskName
Unregister-ScheduledTask -TaskName $TaskName -Confirm:$false
Stop-Process -Name "wp9516" -Force

if (Get-PrinterPort -Name "WP9516_TCP_9100") {
    Remove-PrinterPort -Name "WP9516_TCP_9100"
}
Write-Host "Uninstalled VSON WP9516."
