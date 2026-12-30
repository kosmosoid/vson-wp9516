#!/usr/bin/env bash
set -euo pipefail

PRINTER_NAME="VSON_WP9516"
UNIT_PATH="$HOME/.config/systemd/user/wp9516.service"

echo "==> Stopping wp9516 systemd user service..."
systemctl --user disable --now wp9516.service 2>/dev/null || true
rm -f "$UNIT_PATH"
systemctl --user daemon-reload 2>/dev/null || true

echo "==> Removing CUPS printer (requires sudo)..."
sudo lpadmin -x "$PRINTER_NAME" 2>/dev/null || true

echo "Uninstalled VSON WP9516 from Linux."
