[English](README.md) | **Русский**

# VSON WP9516 — Кроссплатформенный Go-драйвер, Print Studio и AirPrint

Открытый **кроссплатформенный Go-драйвер**, CLI, двуязычная веб-студия (Web Bluetooth, EN / RU) и мост печати CUPS / AirPrint / TCP `:9100` для карманного термопринтера **VSON WP9516** 300 DPI (лента 57 мм, область печати 48 мм / 576 точек) — полностью без китайского приложения и аккаунтов.

## Возможности

- **Единый кроссплатформенный Go-бинарник (`bin/wp9516`)** — нативный Bluetooth LE на **macOS** (CoreBluetooth), **Linux** (BlueZ D-Bus) и **Windows** (WinRT) через `tinygo.org/x/bluetooth`, чистый Go-рендер текста (TrueType/OpenType + встроенный шрифт), декодеры картинок (PNG/JPEG/GIF/WebP/BMP/TIFF), встроенная веб-студия (`//go:embed web/*` на `:9516`) и AppSocket / HP JetDirect сервер (`:9100`).
- **Системная печать (`Cmd+P` / CUPS / AirPrint / Windows)** — работает через встроенный `socket://127.0.0.1:9100` (без кастомных неподписанных CUPS-бэкендов и блокировок песочницы); декодирует PDF, Apple AirPrint URF (`UNIRAST`), PWG / CUPS Raster, изображения и UTF-8 текст.
- **Тюнинг под 300 DPI для фото** — встроенная **гамма-коррекция полутонов** (по умолчанию `1.9`, компенсирует растекание тепла на плотной 300 DPI головке), 4 алгоритма дизеринга (**Atkinson**, Floyd-Steinberg, Bayer 4×4, Порог), пресеты нагрева под 300 DPI (`14 / 20 / 26 / 32 / 40`), обрезка пустых полей и откалиброванная автопротяжка **13 мм** под зубчики.
- **Адаптивный контроль BLE-потока** — подбирает темп отправки строк по плотности чёрных точек (`popcount`) и отрабатывает паузы буфера (`0xa7` / `0xa8`) и автоповтор (`0xa4`).
- **Двуязычная веб-студия (EN / RU)** — английский по умолчанию, выбор сохраняется в `localStorage`. Вкладки **Фото / PDF** (drag-and-drop или вставка скриншота по `Cmd/Ctrl+V`), **Текст / Стикер** с рамками, оффлайн **QR-код** (ссылка / текст / гостевой Wi-Fi), **Список / Чек**, стикеры с зазорами и прямой режим **Web Bluetooth**.

---

## Поддержка платформ

| Платформа | Локальный Go-бинарник и BLE | Системный драйвер печати | Автономная веб-студия (Web Bluetooth) |
|---|---|---|---|
| **macOS** (Apple Silicon / Intel) | Нативный CoreBluetooth (`./cups/install-macos.sh`) | CUPS (`Cmd+P`) + AirPrint по Wi-Fi | Chrome / Edge |
| **Linux** (`amd64` / `arm64`, RPi) | Нативный BlueZ D-Bus (`./cups/install-linux.sh`) | CUPS (`socket://127.0.0.1:9100`) + шаринг | Chrome / Edge |
| **Windows 10 / 11** (`amd64` / `arm64`) | Нативный WinRT BLE (`scripts/install-windows.ps1`) | Standard TCP/IP Port (`127.0.0.1:9100`) | Chrome / Edge |
| **iOS / iPadOS** | — | Нативный **AirPrint** (через хост macOS/Linux) | Браузер Bluefy |
| **Android** | — | Mopria / Служба печати (через хост) | Chrome (без установки) |

---

## Сборка под все ОС

```bash
# Прямая установка через Go
go install github.com/kosmosoid/vson-wp9516/cmd/wp9516@latest

# Или локальная сборка под текущую ОС
make build

# Кросс-компиляция под macOS, Linux (amd64/arm64) и Windows (amd64/arm64) в папку dist/
make build-all
```

---

## Установка

### macOS (Демон + CUPS `Cmd+P` + AirPrint)
```bash
./cups/install-macos.sh
# Удаление:
./cups/uninstall-macos.sh
```

### Linux (systemd user service + CUPS)
```bash
./cups/install-linux.sh
# Удаление:
./cups/uninstall-linux.sh
```

### Windows 10/11 (PowerShell)
```powershell
.\scripts\install-windows.ps1
# Удаление:
.\scripts\uninstall-windows.ps1
```

После установки:
- Откройте веб-студию на **[http://localhost:9516](http://localhost:9516)** (или `http://<IP-хоста>:9516` с телефона/ПК в домашней Wi-Fi сети).
- На macOS/Linux печатайте из любых программ на **`VSON WP9516 (300 DPI Thermal)`**; iPhone/iPad/Android в той же сети увидят принтер автоматически через AirPrint/IPP.
- Кнопка **«Сохранить для Cmd+P»** в студии сохраняет выбранные плотность, гамму, дизеринг и протяжку в `~/.config/wp9516/config.json`.

> **Важно:** принтер держит только одно активное Bluetooth LE подключение одновременно. Закройте родное приложение на телефоне, а при запущенном локальном демоне используйте в студии режим **Mac / LAN** — тогда студия и системная печать делят одну очередь без конфликтов.

---

## Автономная веб-версия (без бинарников)

Открыть напрямую в Chrome / Edge (Windows, macOS, Linux, Android) или Bluefy (iOS):
**[https://kosmosoid.github.io/vson-wp9516/](https://kosmosoid.github.io/vson-wp9516/)**

Папка `web/` — это чистые статические файлы **HTML + CSS + JS** без сборщиков и внешних CDN. В режиме **Web Bluetooth** никакие бинарники ей **не нужны**.

Однако по правилам безопасности браузеров **Web Bluetooth API** (и ES-модули) работают только в **Secure Context** (`https://...` или `http://localhost`), а прямое открытие файла с диска через `file://` браузер блокирует. Пользуйтесь ссылкой GitHub Pages выше или раздайте `web/` локально на `http://localhost`.

---

## Использование из CLI

```bash
# Поиск и статус принтера
./bin/wp9516 scan
./bin/wp9516 info

# Печать фото (Atkinson, мягкий нагрев 20 и гамма полутонов 1.9)
./bin/wp9516 print --dither atkinson --density 20 --gamma 1.9 photo.jpg

# Печать PDF с обрезкой пустого края (использует pdftoppm / mutool / gs или встроенный CoreGraphics на macOS)
./bin/wp9516 print --trim document.pdf

# Печать текста (чистый Go, работает на macOS, Linux и Windows)
./bin/wp9516 text --size 36 --bold --align center "Привет, 300 DPI!"

# Протянуть 15 мм пустой ленты
./bin/wp9516 feed --mm 15

# Запуск демона вручную
./bin/wp9516 serve --http 0.0.0.0:9516 --raw 0.0.0.0:9100
```

## Структура проекта

- `cmd/wp9516/` — точка входа Go CLI и демона
- `internal/protocol/` — константы и сборка пакетов протокола VSON WP9516
- `internal/transport/` — кроссплатформенный BLE-драйвер (`tinygo.org/x/bluetooth`: CoreBluetooth / BlueZ / WinRT)
- `internal/imaging/` — ресайз, гамма-коррекция полутонов, дизеринг, чистый Go-рендер TrueType-текста, декодеры Apple URF / CUPS / PWG Raster, рендер PDF
- `internal/server/` — очередь печати, HTTP-сервер Print Studio / API (`:9516`) и AppSocket TCP-сервер (`:9100`)
- `internal/config/` — хранение настроек (`~/.config/wp9516/config.json`)
- `web/` — автономная двуязычная веб-студия PWA (встраивается в `bin/wp9516` через `//go:embed`)
- `cups/` — PPD и скрипты установки/удаления для macOS и Linux
- `scripts/` — PowerShell-скрипты установки/удаления для Windows
- [PROTOCOL.md](PROTOCOL.md) — полная спецификация протокола VSON WP9516

## Лицензия

[MIT](LICENSE)

