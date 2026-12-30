#!/usr/bin/env bash
set -euo pipefail

PRINTER_NAME="VSON_WP9516"
PLIST_PATH="$HOME/Library/LaunchAgents/com.vson.wp9516.daemon.plist"

echo "==> Stopping wp9516 Go daemon LaunchAgent..."
launchctl bootout "gui/$(id -u)" "$PLIST_PATH" 2>/dev/null || true
rm -f "$PLIST_PATH"

echo "==> Removing CUPS printer & PPD (requires sudo)..."
sudo lpadmin -x "$PRINTER_NAME" 2>/dev/null || true
sudo rm -f /usr/libexec/cups/backend/wp9516
sudo rm -f /Library/Printers/PPDs/Contents/Resources/VSON-WP9516.ppd

echo "Uninstalled VSON WP9516 driver and daemon."
