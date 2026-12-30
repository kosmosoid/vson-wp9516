/**
 * Pure Web Bluetooth driver for VSON WP9516 (and compatible WP95xx) thermal printers.
 * Works directly in Chrome / Edge on macOS, Windows, Linux, Android (and Bluefy on iOS)
 * with zero installation required.
 */

export const WP9516_SERVICE_UUID = 0xfff0;
export const WP9516_WRITE_UUID = 0xfff1;
export const WP9516_NOTIFY_UUID = 0xfff4;
export const WP9516_WIDTH_DOTS = 576;
export const WP9516_DOTS_PER_MM = 12;

function sleep(ms) {
  return new Promise((r) => setTimeout(r, ms));
}

const POPCOUNT = new Uint8Array(256);
for (let i = 0; i < 256; i++) {
  let v = i, c = 0;
  while (v) { c += v & 1; v >>= 1; }
  POPCOUNT[i] = c;
}

function rowDarkRatio(bytes, offset, len) {
  let bits = 0;
  for (let i = 0; i < len; i++) bits += POPCOUNT[bytes[offset + i]];
  return bits / (len * 8);
}

export class WP9516WebBLE {
  constructor() {
    this.device = null;
    this.server = null;
    this.writeChar = null;
    this.notifyChar = null;
    this.info = null;
    this._waiters = [];
    this._paused = false;
    this._resumeResolvers = [];
    this._retransmitRow = null;
    this._onNotifyBound = this._onNotify.bind(this);
    this._onDisconnectBound = this._onDisconnect.bind(this);
    this.onStatusChange = null;
  }

  static isSupported() {
    return typeof navigator !== "undefined" && !!navigator.bluetooth;
  }

  get connected() {
    return !!(this.device && this.device.gatt && this.device.gatt.connected && this.writeChar);
  }

  async connect() {
    if (!WP9516WebBLE.isSupported()) {
      throw new Error("Web Bluetooth is not supported in this browser. Open in Chrome/Edge or use Mac / LAN mode.");
    }

    const device = await navigator.bluetooth.requestDevice({
      filters: [
        { namePrefix: "9516#" },
        { namePrefix: "9529" },
        { namePrefix: "9528" },
        { namePrefix: "9510" },
        { namePrefix: "9520" },
        { services: [WP9516_SERVICE_UUID] },
      ],
      optionalServices: [WP9516_SERVICE_UUID],
    });

    this.device = device;
    this.device.addEventListener("gattserverdisconnected", this._onDisconnectBound);
    this.server = await device.gatt.connect();
    const service = await this.server.getPrimaryService(WP9516_SERVICE_UUID);
    this.writeChar = await service.getCharacteristic(WP9516_WRITE_UUID);
    this.notifyChar = await service.getCharacteristic(WP9516_NOTIFY_UUID);

    await this.notifyChar.startNotifications();
    this.notifyChar.addEventListener("characteristicvaluechanged", this._onNotifyBound);

    this.info = await this.getInfo();
    if (this.onStatusChange) this.onStatusChange({ connected: true, info: this.info });
    return this.info;
  }

  disconnect() {
    try {
      if (this.notifyChar) {
        this.notifyChar.removeEventListener("characteristicvaluechanged", this._onNotifyBound);
      }
      if (this.device && this.device.gatt && this.device.gatt.connected) {
        this.device.gatt.disconnect();
      }
    } catch (_) {}
    this._onDisconnect();
  }

  _onDisconnect() {
    this.server = null;
    this.writeChar = null;
    this.notifyChar = null;
    this._paused = false;
    this._resumeAll();
    if (this.onStatusChange) this.onStatusChange({ connected: false, info: null });
  }

  _resumeAll() {
    while (this._resumeResolvers.length) {
      const fn = this._resumeResolvers.shift();
      fn();
    }
  }

  _onNotify(event) {
    const dv = event.target.value;
    const bytes = new Uint8Array(dv.buffer, dv.byteOffset, dv.byteLength);
    if (!bytes.length) return;
    const op = bytes[0];

    if (op === 0xa7) {
      this._paused = true;
      return;
    }
    if (op === 0xa8) {
      this._paused = false;
      this._resumeAll();
      return;
    }
    if (op === 0xa4 && bytes.length >= 3) {
      this._retransmitRow = bytes[1] | (bytes[2] << 8);
    }

    for (let i = 0; i < this._waiters.length; i++) {
      const w = this._waiters[i];
      if (w.opcodes.includes(op)) {
        this._waiters.splice(i, 1);
        clearTimeout(w.timer);
        w.resolve(bytes);
        return;
      }
    }
  }

  async _write(bytes) {
    if (!this.writeChar) throw new Error("Printer is not connected");
    if (typeof this.writeChar.writeValueWithoutResponse === "function") {
      await this.writeChar.writeValueWithoutResponse(bytes);
    } else {
      await this.writeChar.writeValue(bytes);
    }
  }

  _request(bytes, opcodes, timeoutMs = 4500) {
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        const idx = this._waiters.indexOf(waiter);
        if (idx >= 0) this._waiters.splice(idx, 1);
        reject(new Error(`No reply from printer for opcode 0x${bytes[0].toString(16)}`));
      }, timeoutMs);
      const waiter = { opcodes, resolve, reject, timer };
      this._waiters.push(waiter);
      this._write(bytes).catch((err) => {
        clearTimeout(timer);
        const idx = this._waiters.indexOf(waiter);
        if (idx >= 0) this._waiters.splice(idx, 1);
        reject(err);
      });
    });
  }

  async _waitIfPaused(timeoutMs = 25000) {
    if (!this._paused) return;
    await new Promise((resolve, reject) => {
      const t = setTimeout(() => reject(new Error("Printer paused the buffer and never resumed")), timeoutMs);
      this._resumeResolvers.push(() => {
        clearTimeout(t);
        resolve();
      });
    });
  }

  parseInfo(bytes) {
    if (bytes.length < 10 || bytes[0] !== 0x01) {
      throw new Error("Invalid status response (0x01)");
    }
    const width_mm = bytes[1] | (bytes[2] << 8);
    const width_dots = bytes[3] | (bytes[4] << 8);
    const busy = bytes[5] !== 0;
    const errors = [bytes[6], bytes[7], bytes[8], bytes[9]];
    const hw_version =
      bytes.length >= 12
        ? bytes[10].toString(16).padStart(2, "0") + bytes[11].toString(16).padStart(2, "0")
        : "";
    return {
      name: this.device ? this.device.name || "WP9516" : "WP9516",
      width_mm,
      width_dots,
      busy,
      errors,
      has_error: errors.some((e) => e !== 0),
      hw_version,
    };
  }

  async getInfo() {
    const reply = await this._request(new Uint8Array([0x01]), [0x01]);
    this.info = this.parseInfo(reply);
    return this.info;
  }

  async feedPaper(mm = 15) {
    const width = (this.info && this.info.width_dots) || WP9516_WIDTH_DOTS;
    const lines = Math.max(12, Math.round(mm * (width / 48)));
    const raw = new Uint8Array(lines * (width / 8));
    await this.printRaw(raw, { width, density: 24, paperType: 1 });
  }

  async printRaw(
    rawBitmap,
    { width = WP9516_WIDTH_DOTS, density = 32, paperType = 1, labelMm = 0, gapMm = 0, copies = 1, onProgress = null } = {}
  ) {
    if (!this.connected) throw new Error("Connect the printer over Bluetooth first");
    const stride = width / 8;
    const totalLines = Math.floor(rawBitmap.length / stride);
    if (totalLines <= 0) throw new Error("Empty image payload");

    // 1. Reset job & check status
    await this._request(new Uint8Array([0x04]), [0x04], 3000);
    await sleep(250);
    const st = await this.getInfo();
    if (st.has_error) throw new Error("Printer reports an error (out of paper / cover open / overheated)");
    if (st.busy) throw new Error("Printer is currently busy");

    // 2. Job header
    const hdr =
      paperType === 2
        ? new Uint8Array([
            0x02,
            totalLines & 0xff,
            (totalLines >> 8) & 0xff,
            0x00,
            0x00,
            0x00,
            0x02,
            density & 0xff,
            Math.max(1, Math.round(labelMm)),
            Math.max(0, Math.round(gapMm * 10)),
            Math.max(1, Math.round(copies)),
          ])
        : new Uint8Array([
            0x02,
            totalLines & 0xff,
            (totalLines >> 8) & 0xff,
            0x00,
            0x00,
            0x00,
            0x01,
            density & 0xff,
          ]);

    this._retransmitRow = null;
    this._paused = false;
    const ack = await this._request(hdr, [0xa4, 0xa5], 5000);
    const bufLines = ack[0] === 0xa5 && ack.length >= 3 ? ack[1] | (ack[2] << 8) : 149;

    await sleep(400);

    // 3. Stream raster lines with heat-aware adaptive pacing + a4 retransmit handling
    let row = 0;
    let extraDelayMs = 0;
    let retries = 0;
    const pkt = new Uint8Array(4 + stride);
    pkt[0] = 0x03;
    pkt[3] = 0x01;

    while (row < totalLines) {
      await this._waitIfPaused();
      if (this._retransmitRow !== null) {
        row = Math.min(this._retransmitRow, totalLines - 1);
        this._retransmitRow = null;
        retries += 1;
        if (retries > 50) throw new Error("Too many retransmit requests (0xa4) from printer");
        extraDelayMs = Math.min(28, extraDelayMs + 4);
        await sleep(350);
        continue;
      }

      const rowOff = row * stride;
      pkt[1] = row & 0xff;
      pkt[2] = (row >> 8) & 0xff;
      pkt.set(rawBitmap.subarray(rowOff, rowOff + stride), 4);
      await this._write(pkt);
      row += 1;

      if (onProgress && (row % 24 === 0 || row === totalLines)) {
        onProgress({ sent: row, total: totalLines, retries });
      }

      const dark = rowDarkRatio(rawBitmap, rowOff, stride);
      let baseDelay;
      if (row < Math.min(70, Math.floor(bufLines / 2))) baseDelay = 11;
      else if (dark < 0.10) baseDelay = 16;
      else if (dark < 0.35) baseDelay = 20;
      else baseDelay = 25;

      await sleep(baseDelay + extraDelayMs);
    }

    // 4. Wait & poll for print completion (handle late a4 if any)
    await sleep(1200);
    for (let attempt = 0; attempt < 90; attempt++) {
      if (this._retransmitRow !== null) {
        let r = this._retransmitRow;
        this._retransmitRow = null;
        while (r < totalLines) {
          pkt[1] = r & 0xff;
          pkt[2] = (r >> 8) & 0xff;
          pkt.set(rawBitmap.subarray(r * stride, (r + 1) * stride), 4);
          await this._write(pkt);
          r += 1;
          await sleep(30);
        }
        await sleep(1000);
        continue;
      }
      try {
        const cur = await this.getInfo();
        if (cur.has_error) throw new Error("Printer reported an error during print");
        if (!cur.busy) {
          return { totalLines, retries };
        }
      } catch (e) {
        if (attempt > 5) throw e;
      }
      await sleep(700);
    }
    throw new Error("Timed out waiting for print completion");
  }
}
