#!/usr/bin/env bash
set -euo pipefail

PROJECT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
PRINTER_NAME="VSON_WP9516"
UNIT_DIR="$HOME/.config/systemd/user"
UNIT_PATH="$UNIT_DIR/wp9516.service"

echo "==> 1. Building pure-Go binary (bin/wp9516) with Linux BlueZ BLE & embedded Web Studio..."
mkdir -p "$PROJECT_DIR/bin"
(cd "$PROJECT_DIR" && CGO_ENABLED=0 go build -o "$PROJECT_DIR/bin/wp9516" ./cmd/wp9516)

echo "==> 2. Installing systemd user service (HTTP :9516 + AppSocket :9100)..."
mkdir -p "$UNIT_DIR"
cat > "$UNIT_PATH" <<EOF
[Unit]
Description=VSON WP9516 Bluetooth Thermal Printer Studio & AppSocket Bridge
After=bluetooth.target network.target

[Service]
Type=simple
WorkingDirectory=${PROJECT_DIR}
ExecStart=${PROJECT_DIR}/bin/wp9516 serve --http 0.0.0.0:9516 --raw 0.0.0.0:9100
Restart=always
RestartSec=2

[Install]
WantedBy=default.target
EOF

systemctl --user daemon-reload
systemctl --user enable --now wp9516.service

echo "==> 3. Registering '$PRINTER_NAME' in CUPS via socket://127.0.0.1:9100 (requires sudo)..."
sudo cupsctl --share-printers 2>/dev/null || true
sudo lpadmin -p "$PRINTER_NAME" \
  -E \
  -v "socket://127.0.0.1:9100" \
  -P "$PROJECT_DIR/cups/VSON-WP9516.ppd" \
  -D "VSON WP9516 (300 DPI Thermal)" \
  -L "Bluetooth LE" \
  -o printer-is-shared=true \
  -o printer-error-policy=retry-job
sudo cupsenable "$PRINTER_NAME"
sudo cupsaccept "$PRINTER_NAME"

echo ""
echo "Done! VSON WP9516 is installed on Linux:"
echo "  - System Printer (CUPS):   VSON WP9516 (300 DPI Thermal)"
echo "  - Print Studio Web UI:     http://localhost:9516"
echo "  - Raw TCP Port:            <host-ip>:9100"
echo "  - Service logs:            journalctl --user -u wp9516 -f"
