**English** | [Русский](README.ru.md)

# VSON WP9516 — Cross-Platform Go Driver, Print Studio & AirPrint Bridge

Open-source **cross-platform Go** driver, CLI, bilingual Web Bluetooth Print Studio (EN / RU), and CUPS / AirPrint / TCP `:9100` print bridge for the **VSON WP9516** 300 DPI pocket thermal printer (57 mm roll, 576 dots / 48 mm printable width) — zero proprietary vendor apps, zero cloud accounts.

## Features

- **Single Cross-Platform Go Binary (`bin/wp9516`)** — native Bluetooth LE on **macOS** (CoreBluetooth), **Linux** (BlueZ D-Bus), and **Windows** (WinRT) via `tinygo.org/x/bluetooth`, with pure-Go text rendering (TrueType/OpenType + embedded Go font), image decoding (PNG/JPEG/GIF/WebP/BMP/TIFF), embedded Web Print Studio (`//go:embed web/*` on `:9516`), and AppSocket / HP JetDirect server (`:9100`).
- **System Printing (`Cmd+P` / CUPS / AirPrint / Windows)** — connects through built-in `socket://127.0.0.1:9100` (no custom unsigned CUPS backends, no sandbox stalls) and decodes PDF, Apple AirPrint URF (`UNIRAST`), PWG / CUPS Raster, images, and UTF-8 text.
- **300 DPI Photo Tuning** — built-in **midtone gamma lift** (default `1.9` to compensate for thermal dot bloom on dense 300 DPI heads), 4 dithering modes (**Atkinson**, Floyd-Steinberg, Bayer 4×4, Threshold), 300 DPI density presets (`14 / 20 / 26 / 32 / 40`), blank-margin trimming, and calibrated **13 mm** tear-off feed.
- **Heat-Aware BLE Flow Control** — adapts line pacing to row ink density (`popcount`) and handles printer buffer notifications (`0xa7` / `0xa8`) plus automatic retransmission (`0xa4`).
- **Bilingual Web Print Studio (EN / RU)** — English by default, saved in `localStorage`. Supports **Photo / PDF** (drag-and-drop or `Cmd/Ctrl+V` clipboard screenshots), **Text / Sticker** with border frames, offline **QR Code** (URL / text / Guest Wi-Fi), **Checklist / Receipt**, die-cut gap labels, and direct **Web Bluetooth** mode.

---

## Platform Support

| Platform | Native Local Go Binary & BLE | System Printer Driver | Standalone Web Studio (Web Bluetooth) |
|---|---|---|---|
| **macOS** (Apple Silicon / Intel) | Native CoreBluetooth (`./cups/install-macos.sh`) | CUPS (`Cmd+P`) + AirPrint Wi-Fi sharing | Chrome / Edge |
| **Linux** (`amd64` / `arm64`, RPi) | Native BlueZ D-Bus (`./cups/install-linux.sh`) | CUPS (`socket://127.0.0.1:9100`) + LAN sharing | Chrome / Edge |
| **Windows 10 / 11** (`amd64` / `arm64`) | Native WinRT BLE (`scripts/install-windows.ps1`) | Standard TCP/IP Port (`127.0.0.1:9100`) | Chrome / Edge |
| **iOS / iPadOS** | — | Native **AirPrint** (via macOS/Linux host) | Bluefy browser |
| **Android** | — | Mopria / Default Print Service (via host) | Chrome (zero install) |

---

## Building for All Platforms

```bash
# Install directly via Go
go install github.com/kosmosoid/vson-wp9516/cmd/wp9516@latest

# Or build locally for current OS
make build

# Cross-compile macOS, Linux (amd64/arm64), and Windows (amd64/arm64) into dist/
make build-all
```

---

## Installation

### macOS (Daemon + CUPS `Cmd+P` + AirPrint)
```bash
./cups/install-macos.sh
# Uninstall:
./cups/uninstall-macos.sh
```

### Linux (systemd user service + CUPS)
```bash
./cups/install-linux.sh
# Uninstall:
./cups/uninstall-linux.sh
```

### Windows 10/11 (PowerShell)
```powershell
.\scripts\install-windows.ps1
# Uninstall:
.\scripts\uninstall-windows.ps1
```

After installation:
- Open the Print Studio at **[http://localhost:9516](http://localhost:9516)** (or `http://<host-ip>:9516` from phones/PCs on the same Wi-Fi).
- On macOS/Linux, print from any app via **`VSON WP9516 (300 DPI Thermal)`**; iPhone/iPad/Android on the same Wi-Fi see it automatically via AirPrint/IPP.
- Click **Save for Cmd+P** in the Studio to persist your preferred density, gamma, dithering, and tear-off feed to `~/.config/wp9516/config.json`.

> **Note:** The WP9516 accepts only one active Bluetooth LE connection at a time. Close the vendor phone app, and when running the local daemon prefer **Mac / LAN** mode in the Studio so the web UI and system printing share one serialized BLE queue.

---

## Standalone Web App (Zero Binaries)

Try it directly in Chrome / Edge (Windows, macOS, Linux, Android) or Bluefy (iOS):
**[https://kosmosoid.github.io/vson-wp9516/](https://kosmosoid.github.io/vson-wp9516/)**

The `web/` directory is pure static **HTML + CSS + JS** with zero build step and zero external CDN dependencies. It does **not** need the Go binary when using **Web Bluetooth** mode.

However, browsers restrict **Web Bluetooth** (and ES modules) to **Secure Contexts** (`https://...` or `http://localhost`), so opening `web/index.html` directly via `file://` is blocked by browser security rules. Use the GitHub Pages link above or serve `web/` locally on `http://localhost`.

---

## CLI Usage

```bash
# Discover nearby printers & query status
./bin/wp9516 scan
./bin/wp9516 info

# Print a photo (Atkinson dithering, soft 300 DPI density, midtone gamma lift)
./bin/wp9516 print --dither atkinson --density 20 --gamma 1.9 photo.jpg

# Print a PDF with blank-margin trimming (uses pdftoppm / mutool / gs, or built-in macOS CoreGraphics)
./bin/wp9516 print --trim document.pdf

# Print formatted UTF-8 text (works on macOS, Linux, and Windows)
./bin/wp9516 text --size 36 --bold --align center "Hello, 300 DPI!"

# Feed 15 mm of blank paper
./bin/wp9516 feed --mm 15

# Run Print Studio & AppSocket daemon manually
./bin/wp9516 serve --http 0.0.0.0:9516 --raw 0.0.0.0:9100
```

## Project Structure

- `cmd/wp9516/` — Go CLI & daemon entry point
- `internal/protocol/` — VSON WP9516 BLE protocol constants & header builder
- `internal/transport/` — cross-platform BLE driver (`tinygo.org/x/bluetooth`: CoreBluetooth / BlueZ / WinRT)
- `internal/imaging/` — resize, thermal midtone gamma, dithering, pure-Go TrueType text renderer, Apple URF & CUPS/PWG Raster decoders, PDF renderer
- `internal/server/` — serialized print queue, HTTP Print Studio / REST API (`:9516`), and AppSocket TCP server (`:9100`)
- `internal/config/` — persistent settings (`~/.config/wp9516/config.json`)
- `web/` — standalone bilingual Print Studio PWA (embedded into `bin/wp9516` via `//go:embed`)
- `cups/` — CUPS PPD and macOS/Linux install/uninstall scripts
- `scripts/` — Windows PowerShell install/uninstall scripts
- [PROTOCOL.md](PROTOCOL.md) — reverse-engineered VSON WP9516 BLE protocol specification

## License

[MIT](LICENSE)

