import { WP9516WebBLE, WP9516_WIDTH_DOTS, WP9516_DOTS_PER_MM } from "./wp9516-webble.js";
import { encodeQR } from "./qrcode.js";
import { TRANSLATIONS, loadSavedLang, saveLang } from "./i18n.js";

const W = WP9516_WIDTH_DOTS; // 576 dots (48 mm @ 304.8 DPI)
const DPM = WP9516_DOTS_PER_MM; // 12 dots/mm

const BAYER_4X4 = [
  [0, 128, 32, 160],
  [192, 64, 224, 96],
  [48, 176, 16, 144],
  [240, 112, 208, 80],
];

const ble = new WP9516WebBLE();

const state = {
  lang: loadSavedLang(),
  transport: "daemon", // "daemon" | "webble"
  daemonAvailable: false,
  activeTab: "text",
  sourceImage: null,
  sourcePdfFile: null,
  rotation: 0,
  textAlign: "left",
  qrMode: "text",
  isPrinting: false,
  lastContentHeight: 0,
  lastRawBytes: null,
  lastJobs: [],
  userEditedText: false,
  userEditedList: false,
};

const $ = (id) => document.getElementById(id);

const els = {
  btnLangEn: $("btnLangEn"),
  btnLangRu: $("btnLangRu"),
  btnModeDaemon: $("btnModeDaemon"),
  btnModeBle: $("btnModeBle"),
  btnConnect: $("btnConnect"),
  statusDot: $("statusDot"),
  statusText: $("statusText"),
  btnFeed: $("btnFeed"),
  tabs: document.querySelectorAll(".tab"),
  panes: {
    image: $("pane-image"),
    text: $("pane-text"),
    qr: $("pane-qr"),
    list: $("pane-list"),
  },
  dropzone: $("dropzone"),
  dropzoneLabel: $("dropzoneLabel"),
  fileInput: $("fileInput"),
  ditherSelect: $("ditherSelect"),
  btnRotate: $("btnRotate"),
  chkInvert: $("chkInvert"),
  chkTrim: $("chkTrim"),
  rngGamma: $("rngGamma"),
  outGamma: $("outGamma"),
  rngBrightness: $("rngBrightness"),
  outBrightness: $("outBrightness"),
  rngContrast: $("rngContrast"),
  outContrast: $("outContrast"),
  rngThreshold: $("rngThreshold"),
  outThreshold: $("outThreshold"),
  rowThreshold: $("rowThreshold"),
  txtTitle: $("txtTitle"),
  txtBody: $("txtBody"),
  selFont: $("selFont"),
  selFrame: $("selFrame"),
  rngFontSize: $("rngFontSize"),
  outFontSize: $("outFontSize"),
  qrTextFields: $("qrTextFields"),
  qrWifiFields: $("qrWifiFields"),
  qrPayload: $("qrPayload"),
  wifiSsid: $("wifiSsid"),
  wifiPass: $("wifiPass"),
  wifiSec: $("wifiSec"),
  qrHeader: $("qrHeader"),
  qrFooter: $("qrFooter"),
  rngQrSize: $("rngQrSize"),
  outQrSize: $("outQrSize"),
  listTitle: $("listTitle"),
  listItems: $("listItems"),
  chkListDate: $("chkListDate"),
  chkListDivider: $("chkListDivider"),
  selDensity: $("selDensity"),
  selPaper: $("selPaper"),
  continuousOpts: $("continuousOpts"),
  gapOpts: $("gapOpts"),
  rngFeedMm: $("rngFeedMm"),
  outFeedMm: $("outFeedMm"),
  numLabelMm: $("numLabelMm"),
  numGapMm: $("numGapMm"),
  numCopies: $("numCopies"),
  previewCanvas: $("previewCanvas"),
  previewDims: $("previewDims"),
  paperRoll: $("paperRoll"),
  cutGuide: $("cutGuide"),
  pdfNotice: $("pdfNotice"),
  pdfFilename: $("pdfFilename"),
  alertBar: $("alertBar"),
  progressTrack: $("progressTrack"),
  progressFill: $("progressFill"),
  btnPrint: $("btnPrint"),
  btnPrintText: $("btnPrintText"),
  btnDownloadPng: $("btnDownloadPng"),
  jobsSection: $("jobsSection"),
  jobsList: $("jobsList"),
  btnRefreshJobs: $("btnRefreshJobs"),
  btnSaveDefaults: $("btnSaveDefaults"),
};

function dict() {
  return TRANSLATIONS[state.lang] || TRANSLATIONS.en;
}

function t(key, ...args) {
  const val = dict()[key] ?? TRANSLATIONS.en[key] ?? key;
  return typeof val === "function" ? val(...args) : val;
}

function applyLanguage(lang, persist = true) {
  state.lang = lang === "ru" ? "ru" : "en";
  if (persist) saveLang(state.lang);

  document.documentElement.lang = state.lang;
  document.title = t("pageTitle");
  els.btnLangEn.classList.toggle("active", state.lang === "en");
  els.btnLangRu.classList.toggle("active", state.lang === "ru");

  document.querySelectorAll("[data-i18n]").forEach((el) => {
    const key = el.dataset.i18n;
    // Keep loaded file name in dropzone label if user already chose a file
    if (el === els.dropzoneLabel && (state.sourceImage || state.sourcePdfFile)) return;
    // Keep live status text synchronized via setTransport below
    if (el === els.statusText) return;
    if (el === els.btnPrintText && state.isPrinting) return;
    el.textContent = t(key);
  });

  document.querySelectorAll("[data-i18n-placeholder]").forEach((el) => {
    el.placeholder = t(el.dataset.i18nPlaceholder);
  });
  document.querySelectorAll("[data-i18n-title]").forEach((el) => {
    el.title = t(el.dataset.i18nTitle);
  });
  document.querySelectorAll("[data-i18n-aria]").forEach((el) => {
    el.setAttribute("aria-label", t(el.dataset.i18nAria));
  });

  // Update sample content only if user hasn't typed custom text yet
  if (!state.userEditedText) {
    els.txtTitle.value = t("defaultTxtTitle");
    els.txtBody.value = t("defaultTxtBody");
  }
  if (!state.userEditedList) {
    els.listTitle.value = t("defaultListTitle");
    els.listItems.value = t("defaultListItems");
  }

  els.outFeedMm.textContent = `${parseInt(els.rngFeedMm.value, 10)} ${t("unitMm")}`;
  setTransport(state.transport);
  renderJobs(state.lastJobs);
  updatePreview();
}

function showAlert(msg, kind = "info") {
  if (!msg) {
    els.alertBar.hidden = true;
    return;
  }
  els.alertBar.textContent = msg;
  els.alertBar.className = `alert-bar ${kind}`;
  els.alertBar.hidden = false;
}

function setProgress(pct) {
  if (pct === null) {
    els.progressTrack.hidden = true;
    els.progressFill.style.width = "0%";
  } else {
    els.progressTrack.hidden = false;
    els.progressFill.style.width = `${Math.max(0, Math.min(100, pct))}%`;
  }
}

function setStatus(dotClass, text) {
  els.statusDot.className = `status-dot ${dotClass}`;
  els.statusText.textContent = text;
}

/* ==================== Transport & Status ==================== */

async function checkDaemon() {
  if (location.protocol === "file:") {
    state.daemonAvailable = false;
    return false;
  }
  try {
    const res = await fetch("/api/status", { cache: "no-store" });
    if (!res.ok) return false;
    const data = await res.json();
    state.daemonAvailable = !!data.ok;
    if (state.daemonAvailable) {
      state.lastJobs = data.jobs || [];
      if (state.transport === "daemon") renderJobs(state.lastJobs);
    }
    return state.daemonAvailable;
  } catch (_) {
    state.daemonAvailable = false;
    return false;
  }
}

function setTransport(mode) {
  state.transport = mode;
  els.btnModeDaemon.classList.toggle("active", mode === "daemon");
  els.btnModeBle.classList.toggle("active", mode === "webble");
  els.jobsSection.hidden = mode !== "daemon" || !state.daemonAvailable;

  if (mode === "daemon") {
    if (state.daemonAvailable) {
      setStatus("ok", t("statusDaemonReady"));
    } else {
      setStatus("err", t("statusDaemonDown"));
    }
  } else {
    if (ble.connected) {
      setStatus("ok", `${ble.info.name} (${ble.info.width_dots}px)`);
    } else if (WP9516WebBLE.isSupported()) {
      setStatus("warn", t("statusConnectBle"));
    } else {
      setStatus("err", t("statusNoBle"));
    }
  }
}

async function handleConnectClick() {
  showAlert("");
  if (state.transport === "webble") {
    if (ble.connected) {
      ble.disconnect();
      setStatus("warn", t("statusDisconnected"));
      return;
    }
    try {
      setStatus("warn", t("statusSearching"));
      const info = await ble.connect();
      setStatus("ok", `${info.name} · ${info.width_dots}px`);
      showAlert(t("alertBleConnected", info.name, info.width_mm, info.width_dots), "ok");
    } catch (err) {
      setStatus("err", t("statusDisconnected"));
      showAlert(err.message || String(err), "err");
    }
  } else {
    setStatus("warn", t("statusPolling"));
    try {
      const res = await fetch("/api/printer/info");
      const data = await res.json();
      if (!data.ok) throw new Error(data.error || t("statusNotFound"));
      const p = data.printer;
      setStatus("ok", `${p.name} · ${p.width_dots}px`);
      showAlert(t("alertDaemonConnected", p.name, p.width_mm, p.width_dots), "ok");
    } catch (err) {
      setStatus("err", t("statusNotFound"));
      showAlert(err.message || t("alertPrinterOffline"), "err");
    }
  }
}

ble.onStatusChange = ({ connected, info }) => {
  if (state.transport !== "webble") return;
  if (connected && info) setStatus("ok", `${info.name} · ${info.width_dots}px`);
  else setStatus("warn", t("statusConnectBle"));
};

function renderJobs(jobs) {
  els.jobsSection.hidden = state.transport !== "daemon" || !state.daemonAvailable;
  if (!jobs.length) {
    els.jobsList.innerHTML = `<li><span style="color:var(--ink-muted)">${t("jobsEmpty")}</span></li>`;
    return;
  }
  const labels = {
    queued: t("jobQueued"),
    printing: t("jobPrinting"),
    done: t("jobDone"),
    error: t("jobError"),
  };
  els.jobsList.innerHTML = jobs
    .slice(0, 6)
    .map((j) => {
      const pct = j.status === "printing" && j.total_lines ? ` ${Math.round((j.progress * 100) / j.total_lines)}%` : "";
      const title = (j.title || t("jobUntitled")).replace(/</g, "&lt;");
      return `<li><span>${title}</span><span class="job-badge ${j.status}">${labels[j.status] || j.status}${pct}</span></li>`;
    })
    .join("");
}

/* ==================== Canvas Composition ==================== */

function wrapLines(ctx, text, maxW) {
  const out = [];
  for (const para of text.replace(/\r\n/g, "\n").split("\n")) {
    if (!para) {
      out.push("");
      continue;
    }
    const words = para.split(" ");
    let cur = "";
    for (const word of words) {
      const trial = cur ? `${cur} ${word}` : word;
      if (ctx.measureText(trial).width <= maxW) {
        cur = trial;
      } else {
        if (cur) out.push(cur);
        if (ctx.measureText(word).width > maxW) {
          let chunk = "";
          for (const ch of word) {
            if (ctx.measureText(chunk + ch).width <= maxW) chunk += ch;
            else {
              if (chunk) out.push(chunk);
              chunk = ch;
            }
          }
          cur = chunk;
        } else {
          cur = word;
        }
      }
    }
    if (cur) out.push(cur);
  }
  return out.length ? out : [" "];
}

function drawFrame(ctx, w, h, style) {
  if (style === "none") return;
  ctx.strokeStyle = "#000";
  if (style === "solid") {
    ctx.lineWidth = 4;
    ctx.strokeRect(8, 8, w - 16, h - 16);
  } else if (style === "double") {
    ctx.lineWidth = 3;
    ctx.strokeRect(6, 6, w - 12, h - 12);
    ctx.lineWidth = 2;
    ctx.strokeRect(14, 14, w - 28, h - 28);
  } else if (style === "dashed") {
    ctx.lineWidth = 3;
    ctx.setLineDash([12, 8]);
    ctx.strokeRect(8, 8, w - 16, h - 16);
    ctx.setLineDash([]);
  } else if (style === "corners") {
    const L = 28;
    ctx.lineWidth = 4;
    ctx.beginPath();
    ctx.moveTo(8, 8 + L); ctx.lineTo(8, 8); ctx.lineTo(8 + L, 8);
    ctx.moveTo(w - 8 - L, 8); ctx.lineTo(w - 8, 8); ctx.lineTo(w - 8, 8 + L);
    ctx.moveTo(8, h - 8 - L); ctx.lineTo(8, h - 8); ctx.lineTo(8 + L, h - 8);
    ctx.moveTo(w - 8 - L, h - 8); ctx.lineTo(w - 8, h - 8); ctx.lineTo(w - 8, h - 8 - L);
    ctx.stroke();
  }
}

function composeTextCanvas() {
  const title = els.txtTitle.value.trim();
  const body = els.txtBody.value;
  const size = parseInt(els.rngFontSize.value, 10) || 30;
  const frame = els.selFrame.value;
  const fontMap = {
    sans: '-apple-system, BlinkMacSystemFont, "Helvetica Neue", Arial, sans-serif',
    serif: 'Georgia, "Times New Roman", serif',
    mono: '"SF Mono", Menlo, Consolas, monospace',
  };
  const family = fontMap[els.selFont.value] || fontMap.sans;
  const pad = frame === "none" ? 16 : 30;
  const maxW = W - pad * 2;

  const tmp = document.createElement("canvas");
  tmp.width = W;
  tmp.height = 100;
  const tctx = tmp.getContext("2d");

  const titleSize = Math.round(size * 1.35);
  let titleLines = [];
  if (title) {
    tctx.font = `700 ${titleSize}px ${family}`;
    titleLines = wrapLines(tctx, title, maxW);
  }
  tctx.font = `400 ${size}px ${family}`;
  const bodyLines = body ? wrapLines(tctx, body, maxW) : [];

  const titleLH = Math.round(titleSize * 1.2);
  const bodyLH = Math.round(size * 1.28);
  let totalH = pad * 2 + titleLines.length * titleLH + bodyLines.length * bodyLH;
  if (titleLines.length && bodyLines.length) totalH += 14;
  totalH = Math.max(96, totalH);

  const canvas = document.createElement("canvas");
  canvas.width = W;
  canvas.height = totalH;
  const ctx = canvas.getContext("2d");
  ctx.fillStyle = "#fff";
  ctx.fillRect(0, 0, W, totalH);

  drawFrame(ctx, W, totalH, frame);

  ctx.fillStyle = "#000";
  ctx.textBaseline = "top";
  ctx.textAlign = state.textAlign;
  const x = state.textAlign === "center" ? W / 2 : state.textAlign === "right" ? W - pad : pad;

  let y = pad;
  if (titleLines.length) {
    ctx.font = `700 ${titleSize}px ${family}`;
    for (const ln of titleLines) {
      ctx.fillText(ln, x, y);
      y += titleLH;
    }
    if (bodyLines.length) {
      ctx.fillRect(pad, y + 4, maxW, 2);
      y += 14;
    }
  }
  ctx.font = `400 ${size}px ${family}`;
  for (const ln of bodyLines) {
    ctx.fillText(ln, x, y);
    y += bodyLH;
  }
  return canvas;
}

function composeQrCanvas() {
  let payload = els.qrPayload.value.trim() || "https://github.com";
  if (state.qrMode === "wifi") {
    const esc = (s) => s.replace(/([\\;,:"])/g, "\\$1");
    const ssid = esc(els.wifiSsid.value.trim());
    const pass = esc(els.wifiPass.value);
    const sec = els.wifiSec.value;
    payload = `WIFI:T:${sec};S:${ssid};P:${pass};;`;
  }

  let qr;
  try {
    qr = encodeQR(payload);
    showAlert("");
  } catch (err) {
    showAlert(err.message, "err");
    qr = encodeQR("Error");
  }

  const qrPx = parseInt(els.rngQrSize.value, 10) || 380;
  const header = els.qrHeader.value.trim();
  const footer =
    els.qrFooter.value.trim() ||
    (state.qrMode === "wifi" && els.wifiSsid.value.trim() ? `Wi-Fi: ${els.wifiSsid.value.trim()}` : "");

  const pad = 20;
  const headH = header ? 48 : 0;
  const footH = footer ? 42 : 0;
  const totalH = pad * 2 + headH + qrPx + footH;

  const canvas = document.createElement("canvas");
  canvas.width = W;
  canvas.height = totalH;
  const ctx = canvas.getContext("2d");
  ctx.fillStyle = "#fff";
  ctx.fillRect(0, 0, W, totalH);
  ctx.fillStyle = "#000";
  ctx.textAlign = "center";
  ctx.textBaseline = "top";

  let y = pad;
  if (header) {
    ctx.font = "700 32px -apple-system, BlinkMacSystemFont, Arial, sans-serif";
    ctx.fillText(header, W / 2, y, W - 32);
    y += headH;
  }

  // Crisp integer module scaling
  const quiet = 2;
  const cells = qr.size + quiet * 2;
  const cellPx = Math.max(2, Math.floor(qrPx / cells));
  const drawn = cellPx * cells;
  const x0 = Math.floor((W - drawn) / 2);
  const y0 = y + Math.floor((qrPx - drawn) / 2);

  for (let r = 0; r < qr.size; r++) {
    for (let c = 0; c < qr.size; c++) {
      if (qr.modules[r][c]) {
        ctx.fillRect(x0 + (c + quiet) * cellPx, y0 + (r + quiet) * cellPx, cellPx, cellPx);
      }
    }
  }
  y += qrPx;

  if (footer) {
    ctx.font = '600 24px "SF Mono", Menlo, monospace';
    ctx.fillText(footer, W / 2, y + 10, W - 32);
  }
  return canvas;
}

function composeListCanvas() {
  const title = els.listTitle.value.trim() || t("defaultListTitle");
  const rawLines = els.listItems.value
    .replace(/\r\n/g, "\n")
    .split("\n")
    .map((s) => s.trim())
    .filter(Boolean);
  const showDate = els.chkListDate.checked;
  const showDiv = els.chkListDivider.checked;

  const font = '-apple-system, BlinkMacSystemFont, "Helvetica Neue", Arial, sans-serif';
  const itemSize = 27;
  const pad = 20;
  const boxSize = 24;
  const textX = pad + boxSize + 14;
  const maxW = W - textX - pad;

  const tmp = document.createElement("canvas").getContext("2d");
  tmp.font = `500 ${itemSize}px ${font}`;
  const entries = rawLines.map((ln) => {
    const checked = /^(\[x\]|x\s+|✓\s*)/i.test(ln);
    const clean = ln.replace(/^(\[[ xX]?\]\s*|x\s+|✓\s*)/i, "").trim();
    return { checked, lines: wrapLines(tmp, clean, maxW) };
  });

  const lineH = Math.round(itemSize * 1.32);
  let totalH = pad + 44 + (showDate ? 28 : 0) + (showDiv ? 20 : 8);
  for (const e of entries) totalH += e.lines.length * lineH + 12;
  totalH += pad;

  const canvas = document.createElement("canvas");
  canvas.width = W;
  canvas.height = Math.max(120, totalH);
  const ctx = canvas.getContext("2d");
  ctx.fillStyle = "#fff";
  ctx.fillRect(0, 0, W, canvas.height);
  ctx.fillStyle = "#000";
  ctx.textBaseline = "top";

  let y = pad;
  ctx.font = `700 34px ${font}`;
  ctx.fillText(title, pad, y);
  y += 42;

  if (showDate) {
    const now = new Date();
    const stamp = now.toLocaleString(t("locale"), {
      day: "2-digit",
      month: "2-digit",
      year: "numeric",
      hour: "2-digit",
      minute: "2-digit",
    });
    ctx.font = '500 20px "SF Mono", Menlo, monospace';
    ctx.fillText(stamp, pad, y);
    y += 28;
  }

  if (showDiv) {
    ctx.lineWidth = 3;
    ctx.setLineDash([8, 6]);
    ctx.beginPath();
    ctx.moveTo(pad, y + 6);
    ctx.lineTo(W - pad, y + 6);
    ctx.stroke();
    ctx.setLineDash([]);
    y += 20;
  } else {
    y += 8;
  }

  ctx.font = `500 ${itemSize}px ${font}`;
  ctx.lineWidth = 3;
  for (const e of entries) {
    ctx.strokeRect(pad, y + 4, boxSize, boxSize);
    if (e.checked) {
      ctx.beginPath();
      ctx.moveTo(pad + 5, y + 16);
      ctx.lineTo(pad + 11, y + 22);
      ctx.lineTo(pad + 20, y + 9);
      ctx.stroke();
    }
    let iy = y;
    for (const ln of e.lines) {
      ctx.fillText(ln, textX, iy);
      if (e.checked) {
        const lw = ctx.measureText(ln).width;
        ctx.fillRect(textX, iy + itemSize * 0.55, lw, 2);
      }
      iy += lineH;
    }
    y = iy + 12;
  }
  return canvas;
}

function composeImageCanvas() {
  if (!state.sourceImage) {
    const c = document.createElement("canvas");
    c.width = W;
    c.height = 240;
    const ctx = c.getContext("2d");
    ctx.fillStyle = "#fff";
    ctx.fillRect(0, 0, W, 240);
    ctx.strokeStyle = "#000";
    ctx.lineWidth = 3;
    ctx.setLineDash([10, 8]);
    ctx.strokeRect(20, 20, W - 40, 200);
    ctx.setLineDash([]);
    ctx.fillStyle = "#000";
    ctx.textAlign = "center";
    ctx.font = "700 26px -apple-system, Arial, sans-serif";
    ctx.fillText(t("placeholderImgLine1"), W / 2, 102, W - 64);
    ctx.font = "400 21px -apple-system, Arial, sans-serif";
    ctx.fillText(t("placeholderImgLine2"), W / 2, 146, W - 64);
    return c;
  }

  const img = state.sourceImage;
  const swap = state.rotation === 90 || state.rotation === 270;
  const srcW = swap ? img.naturalHeight : img.naturalWidth;
  const srcH = swap ? img.naturalWidth : img.naturalHeight;
  const outH = Math.max(1, Math.round((srcH * W) / srcW));

  const c = document.createElement("canvas");
  c.width = W;
  c.height = outH;
  const ctx = c.getContext("2d");
  ctx.fillStyle = "#fff";
  ctx.fillRect(0, 0, W, outH);

  ctx.save();
  ctx.translate(W / 2, outH / 2);
  ctx.rotate((state.rotation * Math.PI) / 180);
  if (swap) {
    ctx.drawImage(img, -outH / 2, -W / 2, outH, W);
  } else {
    ctx.drawImage(img, -W / 2, -outH / 2, W, outH);
  }
  ctx.restore();
  return c;
}

/* ==================== Dithering & 1-bit Rasterizer ==================== */

function rasterizeCanvas(srcCanvas, { dither, gamma = 1.0, brightness, contrast, threshold, invert, trim, feedLines }) {
  const ctx = srcCanvas.getContext("2d");
  const w = srcCanvas.width;
  let h = srcCanvas.height;
  const imgData = ctx.getImageData(0, 0, w, h).data;

  // Grayscale + thermal dot-gain gamma lift + brightness/contrast
  const cFactor = (259 * (contrast + 255)) / (255 * (259 - contrast));
  const invGamma = 1 / Math.max(0.4, gamma);
  let gray = new Float32Array(w * h);
  for (let i = 0, p = 0; i < imgData.length; i += 4, p++) {
    const a = imgData[i + 3] / 255;
    const r = imgData[i] * a + 255 * (1 - a);
    const g = imgData[i + 1] * a + 255 * (1 - a);
    const b = imgData[i + 2] * a + 255 * (1 - a);
    let lum = 0.299 * r + 0.587 * g + 0.114 * b;
    if (gamma !== 1.0) {
      lum = Math.pow(Math.max(0, Math.min(255, lum)) / 255, invGamma) * 255;
    }
    lum = cFactor * (lum - 128) + 128 + brightness;
    if (invert) lum = 255 - lum;
    gray[p] = lum < 0 ? 0 : lum > 255 ? 255 : lum;
  }

  // Optional vertical blank trim
  let topRow = 0;
  let botRow = h - 1;
  if (trim) {
    while (topRow < h) {
      let hasInk = false;
      for (let x = 0; x < w; x++) if (gray[topRow * w + x] < 240) { hasInk = true; break; }
      if (hasInk) break;
      topRow++;
    }
    while (botRow > topRow) {
      let hasInk = false;
      for (let x = 0; x < w; x++) if (gray[botRow * w + x] < 240) { hasInk = true; break; }
      if (hasInk) break;
      botRow--;
    }
    topRow = Math.max(0, topRow - 8);
    botRow = Math.min(h - 1, botRow + 8);
    h = Math.max(1, botRow - topRow + 1);
    gray = gray.slice(topRow * w, (botRow + 1) * w);
  }

  // 1-bit output (1 = black dot, 0 = white)
  const bits = new Uint8Array(w * h);

  if (dither === "threshold") {
    for (let i = 0; i < gray.length; i++) bits[i] = gray[i] < threshold ? 1 : 0;
  } else if (dither === "bayer") {
    for (let y = 0; y < h; y++) {
      const brow = BAYER_4X4[y & 3];
      for (let x = 0; x < w; x++) {
        bits[y * w + x] = gray[y * w + x] <= brow[x & 3] ? 1 : 0;
      }
    }
  } else if (dither === "floyd") {
    for (let y = 0; y < h; y++) {
      for (let x = 0; x < w; x++) {
        const idx = y * w + x;
        const old = gray[idx];
        const newVal = old >= 128 ? 255 : 0;
        bits[idx] = newVal === 0 ? 1 : 0;
        const err = old - newVal;
        if (x + 1 < w) gray[idx + 1] += (err * 7) / 16;
        if (y + 1 < h) {
          if (x > 0) gray[idx + w - 1] += (err * 3) / 16;
          gray[idx + w] += (err * 5) / 16;
          if (x + 1 < w) gray[idx + w + 1] += (err * 1) / 16;
        }
      }
    }
  } else {
    // Atkinson dithering
    for (let y = 0; y < h; y++) {
      for (let x = 0; x < w; x++) {
        const idx = y * w + x;
        const old = gray[idx];
        const newVal = old >= 128 ? 255 : 0;
        bits[idx] = newVal === 0 ? 1 : 0;
        const err = (old - newVal) / 8;
        if (x + 1 < w) gray[idx + 1] += err;
        if (x + 2 < w) gray[idx + 2] += err;
        if (y + 1 < h) {
          if (x > 0) gray[idx + w - 1] += err;
          gray[idx + w] += err;
          if (x + 1 < w) gray[idx + w + 1] += err;
        }
        if (y + 2 < h) gray[idx + 2 * w] += err;
      }
    }
  }

  // Pack to MSB-first raw bitmap (+ trailing blank feed lines)
  const totalH = h + feedLines;
  const stride = w / 8;
  const raw = new Uint8Array(totalH * stride);
  for (let y = 0; y < h; y++) {
    const rowOff = y * stride;
    const pixOff = y * w;
    for (let bx = 0; bx < stride; bx++) {
      let byte = 0;
      const x0 = pixOff + bx * 8;
      if (bits[x0]) byte |= 0x80;
      if (bits[x0 + 1]) byte |= 0x40;
      if (bits[x0 + 2]) byte |= 0x20;
      if (bits[x0 + 3]) byte |= 0x10;
      if (bits[x0 + 4]) byte |= 0x08;
      if (bits[x0 + 5]) byte |= 0x04;
      if (bits[x0 + 6]) byte |= 0x02;
      if (bits[x0 + 7]) byte |= 0x01;
      raw[rowOff + bx] = byte;
    }
  }

  return { bits, contentH: h, totalH, raw };
}

function updatePreview() {
  const isPdf = state.activeTab === "image" && !!state.sourcePdfFile;
  els.paperRoll.hidden = isPdf;
  els.pdfNotice.hidden = !isPdf;

  if (isPdf) {
    els.pdfFilename.textContent = state.sourcePdfFile.name;
    els.previewDims.textContent = `PDF · 48 ${t("unitMm")} · 300 DPI`;
    state.lastRawBytes = null;
    return;
  }

  let src;
  let dither = "threshold";
  let gamma = 1.0;
  let brightness = 0;
  let contrast = 0;
  let threshold = 160;
  let invert = false;
  let trim = false;

  if (state.activeTab === "image") {
    src = composeImageCanvas();
    dither = els.ditherSelect.value;
    gamma = parseFloat(els.rngGamma.value) || 1.9;
    brightness = parseInt(els.rngBrightness.value, 10) || 0;
    contrast = parseInt(els.rngContrast.value, 10) || 0;
    threshold = parseInt(els.rngThreshold.value, 10) || 128;
    invert = els.chkInvert.checked;
    trim = els.chkTrim.checked;
  } else if (state.activeTab === "text") {
    src = composeTextCanvas();
  } else if (state.activeTab === "qr") {
    src = composeQrCanvas();
  } else {
    src = composeListCanvas();
  }

  const paperType = parseInt(els.selPaper.value, 10);
  const feedMm = paperType === 1 ? parseFloat(els.rngFeedMm.value) || 0 : 0;
  const feedLines = Math.round(feedMm * DPM);

  const { bits, contentH, totalH, raw } = rasterizeCanvas(src, {
    dither,
    gamma,
    brightness,
    contrast,
    threshold,
    invert,
    trim,
    feedLines,
  });

  state.lastContentHeight = contentH;
  state.lastRawBytes = raw;

  // Render exact 1-bit preview canvas (content only; cut-guide visually represents tear feed)
  const pCanvas = els.previewCanvas;
  pCanvas.width = W;
  pCanvas.height = contentH;
  const pctx = pCanvas.getContext("2d");
  const out = pctx.createImageData(W, contentH);
  for (let i = 0; i < bits.length; i++) {
    const v = bits[i] ? 18 : 255;
    const o = i * 4;
    out.data[o] = v;
    out.data[o + 1] = v;
    out.data[o + 2] = v;
    out.data[o + 3] = 255;
  }
  pctx.putImageData(out, 0, 0);

  els.cutGuide.hidden = paperType !== 1 || feedMm <= 0;
  els.cutGuide.querySelector("span").textContent = t("cutGuide", feedMm);

  const mmH = (totalH / DPM).toFixed(1);
  const sec = Math.max(1.5, totalH * 0.02 + 1.5).toFixed(0);
  els.previewDims.textContent = `48 × ${mmH} ${t("unitMm")} · ${W} × ${totalH} px · ~${sec} ${t("unitSec")}`;
}

/* ==================== Printing & Feeding ==================== */

async function handlePrint() {
  if (state.isPrinting) return;
  showAlert("");

  const density = parseInt(els.selDensity.value, 10) || 20;
  const paperType = parseInt(els.selPaper.value, 10) || 1;
  const labelMm = parseFloat(els.numLabelMm.value) || 30;
  const gapMm = parseFloat(els.numGapMm.value) || 3;
  const copies = parseInt(els.numCopies.value, 10) || 1;
  const feedMm = parseFloat(els.rngFeedMm.value) || 13;

  state.isPrinting = true;
  els.btnPrint.disabled = true;
  els.btnFeed.disabled = true;
  els.btnPrintText.textContent = t("btnPrinting");
  setProgress(5);

  try {
    if (state.activeTab === "image" && state.sourcePdfFile) {
      if (state.transport !== "daemon" || !state.daemonAvailable) {
        throw new Error(t("alertPdfNeedsDaemon"));
      }
      const q = new URLSearchParams({
        filename: state.sourcePdfFile.name,
        dither: els.ditherSelect.value,
        gamma: String(parseFloat(els.rngGamma.value) || 1.9),
        density: String(density),
        feed_mm: String(feedMm),
        trim: els.chkTrim.checked ? "1" : "0",
        paper_type: String(paperType),
        label_mm: String(labelMm),
        gap_mm: String(gapMm),
        copies: String(copies),
        source: "studio-pdf",
      });
      const res = await fetch(`/api/print/file?${q}`, {
        method: "POST",
        headers: { "Content-Type": "application/pdf", "X-Job-Title": state.sourcePdfFile.name },
        body: await state.sourcePdfFile.arrayBuffer(),
      });
      const data = await res.json();
      if (!data.ok) throw new Error(data.error || "PDF print failed");
      await waitDaemonJob(data.job.id);
      showAlert(t("alertPdfPrinted", state.sourcePdfFile.name), "ok");
    } else if (state.transport === "webble") {
      if (!ble.connected) {
        setStatus("warn", t("statusConnecting"));
        await ble.connect();
      }
      const res = await ble.printRaw(state.lastRawBytes, {
        width: W,
        density,
        paperType,
        labelMm,
        gapMm,
        copies,
        onProgress: ({ sent, total }) => {
          const pct = Math.round((sent * 100) / Math.max(1, total));
          setProgress(pct);
          els.btnPrintText.textContent = t("printingPct", pct, sent, total);
        },
      });
      setProgress(100);
      showAlert(t("alertBleDone", res.totalLines, res.retries), "ok");
    } else {
      if (!state.daemonAvailable) {
        throw new Error(t("alertDaemonDown"));
      }
      const q = new URLSearchParams({
        width: String(W),
        density: String(density),
        paper_type: String(paperType),
        label_mm: String(labelMm),
        gap_mm: String(gapMm),
        copies: String(copies),
        title: `Studio (${state.activeTab})`,
        source: "studio",
      });
      const res = await fetch(`/api/print/raw?${q}`, {
        method: "POST",
        headers: { "Content-Type": "application/octet-stream" },
        body: state.lastRawBytes,
      });
      const data = await res.json();
      if (!data.ok) throw new Error(data.error || "Failed to queue job");
      await waitDaemonJob(data.job.id);
      showAlert(t("alertPrintDone"), "ok");
    }
  } catch (err) {
    showAlert(err.message || String(err), "err");
  } finally {
    state.isPrinting = false;
    els.btnPrint.disabled = false;
    els.btnFeed.disabled = false;
    els.btnPrintText.textContent = t("btnPrint");
    setTimeout(() => setProgress(null), 900);
    if (state.daemonAvailable) checkDaemon();
  }
}

async function waitDaemonJob(jobId) {
  for (let i = 0; i < 240; i++) {
    await new Promise((r) => setTimeout(r, 350));
    const res = await fetch(`/api/jobs/${jobId}`, { cache: "no-store" });
    const data = await res.json();
    if (!data.ok || !data.job) throw new Error("Job not found");
    const j = data.job;
    if (j.total_lines > 0) {
      const pct = Math.round((j.progress * 100) / j.total_lines);
      setProgress(Math.max(8, pct));
      if (j.status === "printing") {
        els.btnPrintText.textContent = t("printingPct", pct);
      }
    }
    if (j.status === "done") {
      setProgress(100);
      return j;
    }
    if (j.status === "error") {
      throw new Error(j.error || "Print error");
    }
  }
  throw new Error("Timed out waiting for print completion");
}

async function handleFeed() {
  if (state.isPrinting) return;
  showAlert("");
  els.btnFeed.disabled = true;
  try {
    if (state.transport === "webble") {
      if (!ble.connected) await ble.connect();
      await ble.feedPaper(15);
    } else {
      const res = await fetch("/api/feed?mm=15", { method: "POST" });
      const data = await res.json();
      if (!data.ok) throw new Error(data.error || "Feed failed");
    }
    showAlert(t("alertFeedDone"), "ok");
  } catch (err) {
    showAlert(err.message || String(err), "err");
  } finally {
    els.btnFeed.disabled = false;
  }
}

/* ==================== File & Clipboard Handling ==================== */

function loadFile(file) {
  if (!file) return;
  if (file.type === "application/pdf" || file.name.toLowerCase().endsWith(".pdf")) {
    state.sourcePdfFile = file;
    state.sourceImage = null;
    els.dropzoneLabel.textContent = `PDF: ${file.name}`;
    switchTab("image");
    updatePreview();
    return;
  }
  const reader = new FileReader();
  reader.onload = () => {
    const img = new Image();
    img.onload = () => {
      state.sourcePdfFile = null;
      state.sourceImage = img;
      state.rotation = 0;
      els.dropzoneLabel.textContent = `${file.name} (${img.naturalWidth}×${img.naturalHeight})`;
      switchTab("image");
      updatePreview();
    };
    img.src = reader.result;
  };
  reader.readAsDataURL(file);
}

function switchTab(name) {
  state.activeTab = name;
  els.tabs.forEach((tEl) => {
    const active = tEl.dataset.tab === name;
    tEl.classList.toggle("active", active);
    tEl.setAttribute("aria-selected", String(active));
  });
  Object.entries(els.panes).forEach(([k, el]) => {
    el.classList.toggle("active", k === name);
  });
  updatePreview();
}

/* ==================== Event Listeners ==================== */

els.btnLangEn.addEventListener("click", () => applyLanguage("en", true));
els.btnLangRu.addEventListener("click", () => applyLanguage("ru", true));

els.btnModeDaemon.addEventListener("click", () => setTransport("daemon"));
els.btnModeBle.addEventListener("click", () => setTransport("webble"));
els.btnConnect.addEventListener("click", handleConnectClick);
els.btnFeed.addEventListener("click", handleFeed);
els.btnPrint.addEventListener("click", handlePrint);
els.btnRefreshJobs.addEventListener("click", () => checkDaemon());

els.btnSaveDefaults.addEventListener("click", async () => {
  try {
    const res = await fetch("/api/config", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        density: parseInt(els.selDensity.value, 10) || 22,
        dither: els.ditherSelect.value,
        gamma: parseFloat(els.rngGamma.value) || 1.9,
        feed_mm: parseFloat(els.rngFeedMm.value) || 13,
        trim_blank: true,
      }),
    });
    const data = await res.json();
    if (!data.ok) throw new Error(data.error || "Failed to save defaults");
    showAlert(t("alertSavedDefaults", data.config.density, data.config.gamma), "ok");
  } catch (err) {
    showAlert(err.message || String(err), "err");
  }
});

els.btnDownloadPng.addEventListener("click", () => {
  const a = document.createElement("a");
  a.download = `wp9516-${state.activeTab}.png`;
  a.href = els.previewCanvas.toDataURL("image/png");
  a.click();
});

els.tabs.forEach((tEl) => tEl.addEventListener("click", () => switchTab(tEl.dataset.tab)));

els.fileInput.addEventListener("change", (e) => loadFile(e.target.files[0]));
els.dropzone.addEventListener("dragover", (e) => { e.preventDefault(); els.dropzone.classList.add("dragover"); });
els.dropzone.addEventListener("dragleave", () => els.dropzone.classList.remove("dragover"));
els.dropzone.addEventListener("drop", (e) => {
  e.preventDefault();
  els.dropzone.classList.remove("dragover");
  if (e.dataTransfer.files[0]) loadFile(e.dataTransfer.files[0]);
});

// Paste screenshot directly with Cmd+V / Ctrl+V
window.addEventListener("paste", (e) => {
  const items = e.clipboardData && e.clipboardData.items;
  if (!items) return;
  for (const item of items) {
    if (item.type.startsWith("image/")) {
      const f = item.getAsFile();
      if (f) {
        loadFile(new File([f], "clipboard.png", { type: f.type }));
        e.preventDefault();
        return;
      }
    }
  }
});

els.btnRotate.addEventListener("click", () => {
  state.rotation = (state.rotation + 90) % 360;
  updatePreview();
});

els.ditherSelect.addEventListener("change", () => {
  els.rowThreshold.hidden = els.ditherSelect.value !== "threshold";
  updatePreview();
});

[
  [els.rngGamma, els.outGamma, (v) => Number(v).toFixed(1)],
  [els.rngBrightness, els.outBrightness, (v) => (v > 0 ? `+${v}` : String(v))],
  [els.rngContrast, els.outContrast, (v) => (v > 0 ? `+${v}` : String(v))],
  [els.rngThreshold, els.outThreshold, (v) => String(v)],
  [els.rngFontSize, els.outFontSize, (v) => `${v} px`],
  [els.rngQrSize, els.outQrSize, (v) => `${v} px`],
  [els.rngFeedMm, els.outFeedMm, (v) => `${v} ${t("unitMm")}`],
].forEach(([rng, out, fmt]) => {
  rng.addEventListener("input", () => {
    out.textContent = fmt(parseFloat(rng.value));
    updatePreview();
  });
});

[els.txtTitle, els.txtBody].forEach((el) => {
  el.addEventListener("input", () => {
    state.userEditedText = true;
    updatePreview();
  });
});

[els.listTitle, els.listItems].forEach((el) => {
  el.addEventListener("input", () => {
    state.userEditedList = true;
    updatePreview();
  });
});

[
  els.chkInvert, els.chkTrim, els.selFont, els.selFrame,
  els.qrPayload, els.wifiSsid, els.wifiPass, els.wifiSec, els.qrHeader, els.qrFooter,
  els.chkListDate, els.chkListDivider,
].forEach((el) => {
  el.addEventListener("input", updatePreview);
  el.addEventListener("change", updatePreview);
});

document.querySelectorAll("[data-align]").forEach((btn) => {
  btn.addEventListener("click", () => {
    state.textAlign = btn.dataset.align;
    document.querySelectorAll("[data-align]").forEach((b) => b.classList.toggle("active", b === btn));
    updatePreview();
  });
});

document.querySelectorAll("[data-qr-mode]").forEach((btn) => {
  btn.addEventListener("click", () => {
    state.qrMode = btn.dataset.qrMode;
    document.querySelectorAll("[data-qr-mode]").forEach((b) => b.classList.toggle("active", b === btn));
    els.qrTextFields.hidden = state.qrMode !== "text";
    els.qrWifiFields.hidden = state.qrMode !== "wifi";
    updatePreview();
  });
});

els.selPaper.addEventListener("change", () => {
  const isGap = els.selPaper.value === "2";
  els.continuousOpts.hidden = isGap;
  els.gapOpts.hidden = !isGap;
  updatePreview();
});

/* ==================== Init ==================== */

async function init() {
  els.rowThreshold.hidden = els.ditherSelect.value !== "threshold";
  applyLanguage(state.lang, false);
  switchTab("text");
  const hasDaemon = await checkDaemon();
  if (hasDaemon) {
    setTransport("daemon");
    setInterval(() => {
      if (state.transport === "daemon" && !document.hidden) checkDaemon();
    }, 4000);
  } else if (WP9516WebBLE.isSupported()) {
    setTransport("webble");
  } else {
    setTransport("daemon");
  }
}

init();
