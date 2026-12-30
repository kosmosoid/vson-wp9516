# VSON WP9516 Bluetooth LE Protocol (300 DPI)

Documented and verified against a real **VSON WP9516 (乐写 呱呱机, 300 DPI, 2025 rev)** printer (`9516#095161320A56F`).

## Hardware & BLE GATT Profile

| Property | Value |
|---|---|
| Advertised Name | `9516#<MAC>`, e.g. `9516#095161320A56F` |
| Service UUID | `0000fff0-0000-1000-8000-00805f9b34fb` (`0xFFF0`) |
| Write Characteristic | `0000fff1-0000-1000-8000-00805f9b34fb` (`0xFFF1`, `write`, `writeWithoutResponse`) |
| Unused Write Char | `0000fff2-0000-1000-8000-00805f9b34fb` (`0xFFF2`) |
| Notify Characteristic | `0000fff4-0000-1000-8000-00805f9b34fb` (`0xFFF4`, `notify`) |
| Print Head Width | **48 mm / 576 dots** (`72 bytes/line`, `12 dots/mm` = `304.8 DPI`) |
| Paper Roll | 57 mm × Ø30 mm thermal roll or die-cut sticker labels |
| Tear-Bar Distance | ~12 mm from thermal head to serrated tear teeth (**13 mm / 156 blank lines** recommended for clean tear-off) |
| USB-C Port | Charging only (5V 1A) on 2025 revision |

## Commands & Replies

No framing wrapper or checksum is used. Each GATT write starts with a 1-byte opcode; each notification starts with the response opcode. Multi-byte integers are **little-endian**.

### 1. Query Status (`0x01`)
- **Send:** `01`
- **Reply (13 bytes, observed on WP9516):**
  `01 30 00 40 02 00 00 00 00 00 01 32 01`
  - `[1..2]` `0x0030` = `48` mm print width
  - `[3..4]` `0x0240` = `576` dots print width
  - `[5]` state: `0x00` = idle, `0x01` = printing
  - `[6..9]` 4 error flags (paper out, cover open, overheat, low battery; `0` = OK)
  - `[10..11]` `01 32` hardware/mainboard version
  - `[12]` `01` capability flag

### 2. Reset / Cancel Job (`0x04`)
- **Send:** `04`
- **Reply:** `04 00`

### 3. Job Header (`0x02`)
- **Continuous roll (8 bytes):**
  `02 <lines_lo> <lines_hi> 00 00 00 01 <density>`
  - `density`: `24` (light), `32` (normal), `39` (dark), `46` (extra dark)
- **Die-cut labels with gap (11 bytes):**
  `02 <lines_lo> <lines_hi> 00 00 00 02 <density> <label_mm> <gap_mm*10> <copies>`
- **Reply:**
  - `a5 <buf_lo> <buf_hi> <off_lo> <off_hi> <cnt>` — accepted!
  - Observed on WP9516: `a5 95 00 00 00 00` (`0x0095` = **149 lines** internal RAM buffer, ~10.7 KB at 72 bytes/line).

### 4. Raster Line Packet (`0x03`)
- **Send:** `03 <row_lo> <row_hi> 01 <72 bytes of 1-bit pixel data>`
  - Total packet size: `76 bytes` (fits comfortably inside BLE MTU 182).
  - Pixel format: **1 bit/pixel, MSB first, `1` = black, `0` = white**, left-to-right.

### 5. Flow Control & Packet Loss Recovery
- `a7` — printer buffer full: pause sending.
- `a8` — buffer drained: resume sending.
- `a4 <row_lo> <row_hi> <cnt>` — **retransmit request** observed live on WP9516 when streaming faster than physical motor speed (~40 lines/sec) past the 149-line RAM buffer. The host must rewind to `row`, back off (~350 ms), and resume streaming from `row`.

### 6. Completion Polling
- Wait ~1.2 s after sending the last line, then poll `01` every ~0.7 s until `state == 0` (idle) and no late `a4` retransmit requests arrive.
