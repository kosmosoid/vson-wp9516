#!/usr/bin/env bash
set -euo pipefail

PROJECT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
PRINTER_NAME="VSON_WP9516"
PLIST_PATH="$HOME/Library/LaunchAgents/com.vson.wp9516.daemon.plist"
LOG_DIR="$HOME/Library/Logs"
PPD_DST="/Library/Printers/PPDs/Contents/Resources/VSON-WP9516.ppd"

echo "==> 1. Building pure-Go binary (bin/wp9516) with native CoreBluetooth & embedded Web Studio..."
mkdir -p "$PROJECT_DIR/bin"
(cd "$PROJECT_DIR" && go build -o "$PROJECT_DIR/bin/wp9516" ./cmd/wp9516)

echo "==> 2. Installing user LaunchAgent (HTTP :9516 + AppSocket :9100)..."
mkdir -p "$HOME/Library/LaunchAgents" "$LOG_DIR"
cat > "$PLIST_PATH" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>com.vson.wp9516.daemon</string>
    <key>ProgramArguments</key>
    <array>
        <string>${PROJECT_DIR}/bin/wp9516</string>
        <string>serve</string>
        <string>--http</string>
        <string>0.0.0.0:9516</string>
        <string>--raw</string>
        <string>0.0.0.0:9100</string>
    </array>
    <key>WorkingDirectory</key>
    <string>${PROJECT_DIR}</string>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
    <key>ProcessType</key>
    <string>Interactive</string>
    <key>LegacyTimers</key>
    <true/>
    <key>StandardOutPath</key>
    <string>${LOG_DIR}/wp9516-daemon.log</string>
    <key>StandardErrorPath</key>
    <string>${LOG_DIR}/wp9516-daemon.log</string>
</dict>
</plist>
EOF

launchctl bootout "gui/$(id -u)" "$PLIST_PATH" 2>/dev/null || true
launchctl bootstrap "gui/$(id -u)" "$PLIST_PATH"
sleep 1

echo "==> 3. Registering '$PRINTER_NAME' via built-in socket://127.0.0.1:9100 (requires sudo)..."
sudo rm -f /usr/libexec/cups/backend/wp9516
sudo mkdir -p "$(dirname "$PPD_DST")"
sudo install -m 644 -o root -g wheel "$PROJECT_DIR/cups/VSON-WP9516.ppd" "$PPD_DST"
sudo cupsctl --share-printers
sudo cancel -a "$PRINTER_NAME" 2>/dev/null || true
sudo lpadmin -p "$PRINTER_NAME" \
  -E \
  -v "socket://127.0.0.1:9100" \
  -P "$PPD_DST" \
  -D "VSON WP9516 (300 DPI Thermal)" \
  -L "Bluetooth LE" \
  -o printer-is-shared=true \
  -o printer-error-policy=retry-job
sudo cupsenable "$PRINTER_NAME"
sudo cupsaccept "$PRINTER_NAME"

echo ""
echo "Done! VSON WP9516 is installed:"
echo "  - System Printer (Cmd+P):  VSON WP9516 (300 DPI Thermal)"
echo "  - Print Studio Web UI:     http://localhost:9516"
echo "  - Raw TCP / Windows Port:  <your-mac-ip>:9100"
echo "  - Wi-Fi / AirPrint:        Shared via CUPS/Bonjour on local network"
echo "  - Logs:                    $LOG_DIR/wp9516-daemon.log"
