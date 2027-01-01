"use strict";
// The pictures at the top of each app. Each is a canvas that moves only while
// something happens, and stands still if the system asks for less motion.
const still = matchMedia("(prefers-reduced-motion:reduce)");
const css = (el, n) => getComputedStyle(el).getPropertyValue(n).trim();
const alpha = (hex, a) => { const n = parseInt(hex.slice(1), 16); return `rgba(${n >> 16},${n >> 8 & 255},${n & 255},${a})`; };
/** canvas(draw) makes an element that calls draw(ctx, w, h, t, el) for each frame while draw returns true. */
function canvas(drawing, props = {}) {
  return h("canvas", { ...props, "aria-hidden": "true", made: el => {
    const c = el.getContext("2d"); let on = false, began = performance.now();
    const frame = () => {
      on = false; if (!el.isConnected) return;
      const r = el.getBoundingClientRect(), d = Math.min(devicePixelRatio || 1, 2), w = Math.round(r.width * d), hh = Math.round(r.height * d);
      if (!w || !hh) return;
      if (el.width !== w || el.height !== hh) { el.width = w; el.height = hh; }
      c.setTransform(d, 0, 0, d, 0, 0); c.clearRect(0, 0, r.width, r.height);
      if (drawing(c, r.width, r.height, (performance.now() - began) / 1000, el) && !still.matches && !document.hidden) wake();
    };
    const wake = el._wake = () => { if (!on) { on = true; soon(frame); } };
    new ResizeObserver(wake).observe(el); document.addEventListener("visibilitychange", wake); wakers.add(el); wake();
  } });
}
const wakers = new Set(), ease = {};
/** Anything drawn again wakes the pictures, so that they see the new state. */
const paintOnce = paint;
paint = () => { paintOnce(); for (const el of wakers) el.isConnected ? el._wake() : wakers.delete(el); };
/** glide(name, to) moves a number towards a goal, a little with each frame. */
const glide = (k, to, rate = .07) => { const v = ease[k] ?? to; ease[k] = still.matches || Math.abs(to - v) < .004 ? to : v + (to - v) * rate; return ease[k]; };
const moving = k => k.some(x => Math.abs((ease[x] ?? 0) - Math.round(ease[x] ?? 0)) > .004);

// --- Shir o Khorshid: light that turns behind the emblem ---
const rays = () => canvas((c, w, hh, t) => {
  const busy = S.state === "connecting", a = glide("rays", busy ? 1 : S.state === "connected" ? .55 : .22), r1 = Math.min(w, hh) * .33, r2 = r1 * 1.54, turn = t * .35;
  c.translate(w / 2 + 14, hh / 2 - 4);
  for (let i = 0; i < 24; i++) {
    const at = i / 12 * Math.PI + (busy ? turn : 0), half = i % 2 ? .03 : .055, p = busy ? .35 + .65 * Math.max(0, Math.sin(turn * 7 - i * .52)) : 1, g = c.createRadialGradient(0, 0, r1, 0, 0, r2);
    g.addColorStop(0, `rgba(227,178,60,${.55 * p * a})`); g.addColorStop(1, "rgba(227,178,60,0)"); c.fillStyle = g; c.beginPath();
    for (const [r, d] of [[r1, -half], [r2, -half * .35], [r2, half * .35], [r1, half]]) c.lineTo(r * Math.cos(at + d), r * Math.sin(at + d));
    c.fill();
  }
  return busy || Math.abs(ease.rays - (S.state === "connected" ? .55 : .22)) > .004;
});

// --- AzadiTunnel: the dotted map of the original app ---
const MAP = { cols: 150, rows: 71, data: "AAAAAPCf//8HAB8AAAAAAAAAAAAAAAD++f//AcADAAAAAAAAAAAAAAAAP/z/fwDgAAAAAAYAAAAAAAAAgAf+/x8AAAAAAPgHAAAAAAAAAGAA+P8HAAAAEAD/AwAAAAAAYAAAAP7/AAAAAAHw/wIAAAAAAPgH4AH/PwAAAEDA//8PAgAACAD4AfjA/wcAAAAM/v///wcAgH/A+AB84P8BAPgAgP////9/Bvj//wcOHvgfAID/AP///////3f+////Bx/+AwDg//7///////+f/////8GDH3gA/v////////9/gP///z/w4AMMgO//////////H/D///8DCHAAAPj+/////////wf8////gAEYAAA+//////////0AH/z/H/ACAACAj////////5sAAAb4/w/4AQAAAvP//////z9wACAA/v8PfwAAQFD+//////8HDAAAAP//338AAFjM////////AAMAAID///8fAACb/////////0AAAADA////CwAA9v///////38AAAAA8P//HwMAAP////////8HAAAAAPj//w8BAMD/////////BQAAAAD+//8HAADw//X8////HwAAAACA//8/AACAj31w/////8MAAAAA4P//BwAA4EHenv///z8AAAAAAPj//wAAAHgE/ef///8IAgAAAAD8/x8AAAAOBf/5//9/YgAAAAAA/v8HAAAA/wD8////HxwAAAAAAP9/AAAA4D+A/////4cAAAAAAAD/HwAAAPj///////8DAAAAAADADwQAAAD///v9//9/AAAAAAAA4AcCAADg///9+P//HwAAAAAAAPQAAAAA/P9//+H//wMAAAAAAAA4YAAAAP//v//g5z8AAAAAAAAAjkAAAMD//+8f+PgBAAAAAAAAAD4AAADw///3Axz8IAAAAAAAAAA8AAAA/v//HYADPggAAAAAAAAACAAAAP///wHAAB8AAAAAAAAAAOIHAID///8DMAABAAAAAAAAAAD8AwDA////ABAQwAAAAAAAAAAA/wMA4Pj/HwAABAMAAAAAAAAAwP8DAAD4/wMAAOIBAAAAAAAAAPj/AAAA/38AAEC8AAAAAAAAAAD8/wAAgP8PAABgJgQAAAAAAACA//8BAOD/AQAAGAweAAAAAAAA4P//AADwfwAAABgAHgAAAAAAAPD/PwAA/B8AAAAAAAQAAAAAAAD4/wcAAP4PAAAAAAQAAAAAAAAA/v8AAMD/EQAAAIABAAAAAAAAAP9/AADwfwwAAAD8DQAAAAAAAID/DwAA/IcBAACA/wMAAAAAAADA/wMAAP5jAAAA8P8BAAAAAAAA+D8AAMB/CAAAAP9/AAAAAAAAAPwHAADgHwAAAMD/fwAAAAAAAID/AAAA+AMAAADw/w8AAAAAAADgPwAAAPwAAAAA+P8HAAAAAAAA+AcAAAAfAAAAAB7/AAAAAAAAAP4BAACAAQAAAIADPwAAAAAAAMAfAAAAAAAAAAAAwAcAAAAAAADwAwAAAAAAAAAAAAAAEAAAAAAAfAAAAAAAAAAAAAAAAAIAAAAAAA8AAAAAAAAAAAAAAEAAAAAAAMABAAAAAAAAAAAAAAAIAAAAAABwAAAAAAAAAAAAAAAAAAAAAAAAHgAAAAAAAAAAAAAAAAAAAAAAAAMAAAAAAAAAAAAAAAAAAAAAAOAAAAAAAAAAAAAAAAAAAAAAAABgAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA" };
const miller = lat => 1.25 * Math.log(Math.tan(Math.PI / 4 + .4 * lat * Math.PI / 180)), mTop = miller(80), mLow = miller(-58);
const places = { US: [39.8, -98.6], CA: [56.1, -106.3], GB: [54.4, -2.5], DE: [51.2, 10.4], FR: [46.2, 2.2], NL: [52.1, 5.3], CH: [46.8, 8.2], SE: [60.1, 18.6], JP: [36.2, 138.3], SG: [1.35, 103.8], AU: [-25.3, 133.8], IR: [32.4, 53.7], AE: [23.4, 53.8], IN: [20.6, 79], BR: [-14.2, -51.9], ZA: [-30.6, 22.9], AT: [47.5, 14.5], BE: [50.5, 4.5], CZ: [49.8, 15.5], DK: [56, 9.5], ES: [40.4, -3.7], FI: [61.9, 25.7], IE: [53.4, -8.2], IT: [41.9, 12.6], NO: [60.5, 8.5], PL: [51.9, 19.1], RO: [45.9, 25], RS: [44, 21], TR: [39, 35.2], HK: [22.3, 114.2] };
// Roughly where this device is, from its clock. No lookup is made.
const here = (() => { const z = Intl.DateTimeFormat().resolvedOptions().timeZone; return z === "Asia/Tehran" ? places.IR : z.startsWith("Asia/Dubai") ? places.AE : z.startsWith("Europe/") ? [50, 10] : [30, -new Date().getTimezoneOffset() / 4]; })();
const map = () => canvas((c, w, hh, t, el) => {
  const bits = MAP.bits ||= Uint8Array.from(atob(MAP.data), x => x.charCodeAt()), W = Math.max(w, hh / .47), H = W * MAP.rows / MAP.cols, x0 = (w - W) / 2, y0 = (hh - H) / 2, dot = W / MAP.cols;
  const good = css(el, "--good"), red = "#d11f2e", at = ([la, lo]) => [x0 + (lo + 180) / 360 * W, y0 + (mTop - miller(la)) / (mTop - mLow) * H], from = at(here), to = S.state === "connected" && places[S.country] && at(places[S.country]);
  c.fillStyle = css(el, "--muted");
  for (let y = 0; y < MAP.rows; y++) for (let x = 0; x < MAP.cols; x++) { const i = y * MAP.cols + x; if (bits[i >> 3] >> (i & 7) & 1) { const px = x0 + (x + .5 + (y % 2 ? .5 : 0)) * dot, py = y0 + (y + .5) * dot, edge = Math.min(1, px / 50, (w - px) / 50, py / 24 + .2, (hh - py) / 24 + .2); if (edge > 0) { c.globalAlpha = .5 * edge; c.fillRect(px - dot * .3, py - dot * .3, dot * .6, dot * .6); } } }
  c.globalAlpha = 1;
  const spot = ([x, y], color, wave) => { c.fillStyle = color; c.globalAlpha = .22; c.beginPath(); c.arc(x, y, 7 + wave * 9, 0, 7); c.fill(); c.globalAlpha = 1; c.beginPath(); c.arc(x, y, 4.5, 0, 7); c.fill(); c.fillStyle = "#fff"; c.beginPath(); c.arc(x, y, 1.9, 0, 7); c.fill(); };
  const busy = S.state === "connecting", k = glide("route", to ? 1 : 0, .05);
  if (to) { const mx = (from[0] + to[0]) / 2, my = Math.min(from[1], to[1]) - Math.abs(from[0] - to[0]) * .22 - 16; c.strokeStyle = good; c.lineWidth = 2; c.lineCap = "round"; c.beginPath(); for (let i = 0; i <= 40 * k; i++) { const u = i / 40; c.lineTo((1 - u) ** 2 * from[0] + 2 * u * (1 - u) * mx + u * u * to[0], (1 - u) ** 2 * from[1] + 2 * u * (1 - u) * my + u * u * to[1]); } c.stroke(); if (k > .95) spot(to, good, .5 + .5 * Math.sin(t * 2.4)); }
  spot(from, S.state === "connected" ? good : red, busy ? .5 + .5 * Math.sin(t * 5) : .3);
  return busy || S.state === "connected";
});

// --- SNI Spoofer: what the filter reads and what you reach ---
const crossing = () => canvas((c, w, hh, t, el) => {
  const live = isOn();
  for (const side of [-1, 1]) { c.beginPath(); c.moveTo(w / 2 + side * 92, 0); c.bezierCurveTo(w / 2 + side * 92, hh * .55, w / 2 - side * 92, hh * .45, w / 2 - side * 92, hh); const col = css(el, side < 0 ? "--accent" : "--good"); c.strokeStyle = alpha(col, .28); c.lineWidth = 2; c.setLineDash([]); c.stroke(); if (live) { c.strokeStyle = col; c.lineWidth = 2.5; c.lineCap = "round"; c.setLineDash([5, 17]); c.lineDashOffset = -t * 46; c.stroke(); } }
  return live;
});

// --- Payload Tunnel: a request that runs through a gate ---
const stream = way => canvas((c, w, hh, t, el) => {
  const live = isOn(), text = way === "Direct" ? "SSH-2.0 " : way === "TLS / SNI" ? "TLS hello " : "GET / HTTP/1.1 Host: ", step = 13, gate = w / 2, go = live ? t * (S.state === "connecting" ? 60 : 34) : 0, dim = css(el, "--muted"), lit = css(el, "--accent");
  c.font = "600 13px ui-monospace,Consolas,monospace"; c.textAlign = "center"; c.textBaseline = "middle";
  for (let l = 0; l < 7; l++) { const y = hh * (l + .5) / 7, dir = l % 2 ? -1 : 1, k = 1 - Math.abs(l - 3) / 4.2, off = go % (step * text.length); for (let i = -text.length; i < w / step + text.length; i++) { const x = i * step + off * dir, edge = Math.min(1, x / 70, (w - x) / 70); if (edge <= 0 || Math.abs(x - gate) < 38) continue; const plain = dir > 0 === x < gate; c.globalAlpha = .85 * k * edge * (live ? 1 : .5); c.fillStyle = plain ? dim : S.state === "connected" ? lit : dim; if (plain) c.fillText(text[((i % text.length) + text.length) % text.length], x, y); else { c.beginPath(); c.arc(x, y, 2.6, 0, 7); c.fill(); } } }
  c.globalAlpha = 1; const g = Math.min(hh * .82, 146); c.beginPath(); c.roundRect(gate - 33, (hh - g) / 2, 66, g, 33); c.fillStyle = css(el, "--bg"); c.fill(); c.lineWidth = 3; c.strokeStyle = S.state === "connected" ? lit : S.state === "failed" ? css(el, "--bad") : css(el, "--line"); if (S.state === "connected") { c.shadowColor = lit; c.shadowBlur = 18; } c.stroke(); c.shadowBlur = 0;
  c.strokeStyle = S.state === "connected" ? lit : dim; c.lineWidth = 3.4; c.lineCap = c.lineJoin = "round"; for (const d of [-9, 3]) { c.beginPath(); c.moveTo(gate + d, hh / 2 - 8); c.lineTo(gate + d + 8, hh / 2); c.lineTo(gate + d, hh / 2 + 8); c.stroke(); }
  return live;
});

// --- VPN Hotspot: rings around this device ---
const beacon = () => canvas((c, w, hh, t, el) => {
  const run = S.share.running, col = css(el, "--accent"), x = w / 2, y = hh / 2;
  for (let i = 0; i < 5; i++) { const r = 52 + ((run ? (t * 14) % 26 : 0) + i * 26); c.beginPath(); c.arc(x, y, r, 0, 7); c.strokeStyle = alpha(col, Math.max(0, (run ? .6 : .22) * (1 - (r - 40) / 150))); c.lineWidth = 2; c.stroke(); }
  c.fillStyle = run ? col : css(el, "--raised"); c.beginPath(); c.arc(x, y, 44, 0, 7); c.fill();
  c.strokeStyle = run ? css(el, "--on") : css(el, "--muted"); c.lineWidth = 4; c.lineJoin = c.lineCap = "round"; c.beginPath();
  if (PLATFORM === "android") c.roundRect(x - 11, y - 20, 22, 40, 5); else { c.roundRect(x - 20, y - 16, 40, 26, 4); c.moveTo(x - 27, y + 18); c.lineTo(x + 27, y + 18); } c.stroke();
  for (const [a, r] of [[-.45, 112], [.55, 96], [2.95, 108]]) { const px = x + Math.cos(a) * r * Math.min(1, w / 320), py = y + Math.sin(a) * r * .8; c.globalAlpha = run ? 1 : .35; c.fillStyle = css(el, "--bg"); c.strokeStyle = css(el, "--text"); c.lineWidth = 2.4; c.beginPath(); c.roundRect(px - 8, py - 14, 16, 28, 4); c.fill(); c.stroke(); c.globalAlpha = 1; }
  return run;
});

// --- Kabootar: inside a pigeon tower. Every niche stands for a proxy. ---
const birdShape = new Path2D("M-15 4C-12-3-5-7 3-7C5-11 9-13.500 13-12.500C15.500-12 16.800-10.300 17-8.600L21-7L16.600-5.800C16 1 11 7.500 3 8.500C-3 9.200-8 8-11 6.500L-25 10L-24 6.500Z");
const wingShape = new Path2D("M-9 2C-7-4 1-5 7-3C6 3 0 7-7 5.500Z"), wingUp = new Path2D("M-6 1C-10-9-9-20-15-28C-2-24 7-13 8-1C4 3-2 4-6 1Z");
function bird(c, x, y, s, color, shade, flap) {
  c.save(); c.translate(x, y); c.scale(s, Math.abs(s));
  if (flap !== undefined) { c.fillStyle = shade; c.save(); c.translate(3, -2); c.scale(.9, flap * .85); c.fill(wingUp); c.restore(); }
  c.fillStyle = color; c.fill(birdShape); c.fillStyle = shade;
  if (flap === undefined) c.fill(wingShape); else { c.fillStyle = color; c.save(); c.translate(-1, -2); c.scale(1, flap); c.fill(wingUp); c.restore(); }
  c.fillStyle = "rgba(30,20,12,.8)"; c.beginPath(); c.arc(13, -9, 1.1, 0, 7); c.fill(); c.restore();
}
const COLS = 17, LEVELS = 9, niches = COLS * LEVELS, spread = Array.from({ length: niches }, (_, i) => (i * 67 + 31) % niches);
/** marks() gives one mark for each niche: 0 empty, 1 works, 2 does not, 3 in use. */
const tower = marks => canvas((c, w, hh, t, el) => {
  const list = marks(), light = matchMedia("(prefers-color-scheme:light)").matches, good = css(el, "--accent"), busy = S.state === "connecting" || window.scanning, on = S.state === "connected";
  const open = glide("sky", on ? 1 : busy ? .55 : .25, .05), R = Math.min(w * .62, 330), x = w / 2, rowH = hh / (LEVELS - .4);
  // the wall: a cylinder seen from inside, lighter towards the opening above
  const wall = c.createLinearGradient(0, 0, w, 0); const [dark, mid] = light ? ["#b98a63", "#e3bd92"] : ["#2a1b12", "#6b4630"];
  wall.addColorStop(0, dark); wall.addColorStop(.5, mid); wall.addColorStop(1, dark); c.fillStyle = wall; c.fillRect(0, 0, w, hh);
  for (let row = 0; row < LEVELS; row++) {
    const y = (row + .25) * rowH;
    c.fillStyle = light ? "rgba(120,78,46,.25)" : "rgba(16,9,5,.35)"; c.fillRect(0, y + rowH * .80, w, 1.5); c.fillStyle = light ? "rgba(255,244,226,.5)" : "rgba(255,214,170,.09)"; c.fillRect(0, y + rowH * .80 + 1.5, w, 1.5);
    for (let col = 0; col < COLS; col++) {
      const a = (col + (row % 2 ? .5 : 0) - COLS / 2 + .25) * .172; if (Math.abs(a) > 1.5) continue;
      const cx = x + Math.sin(a) * R, half = Math.cos(a) * R * .172 * .33, top = y + rowH * .06, low = y + rowH * .78, n = row * COLS + col, m = list[spread[n]] || 0; if (half < 1.2) continue;
      const k = glide("n" + n, m === 3 ? 1.6 : m === 1 ? 1 : m === 2 ? .12 : 0, .12);
      c.beginPath(); c.moveTo(cx - half, low); c.lineTo(cx - half, top + half * 1.1); c.quadraticCurveTo(cx - half, top + half * .25, cx, top - half * .15); c.quadraticCurveTo(cx + half, top + half * .25, cx + half, top + half * 1.1); c.lineTo(cx + half, low); c.closePath();
      const deep = c.createLinearGradient(0, top, 0, low); deep.addColorStop(0, light ? "#5d3d28" : "#150c07"); deep.addColorStop(1, light ? "#8d6344" : "#2b1a10"); c.fillStyle = deep; c.fill();
      if (k > .02) { c.save(); if (m === 3) { c.shadowColor = good; c.shadowBlur = 20; } c.globalAlpha = Math.min(1, k); const g = c.createLinearGradient(0, top, 0, low); g.addColorStop(0, m === 2 ? "#7a5138" : light ? "#15a092" : "#1d7f76"); g.addColorStop(1, m === 2 ? "#5b3a27" : light ? "#9fe8de" : "#57dccd"); c.fillStyle = g; c.fill(); c.restore(); }
      if (m === 1 && spread[n] % 3 === 0 || m === 3 && !on) bird(c, cx, low - half * .62, half / 23 * (col % 2 ? 1 : -1), "#fff8ec", "#d9cbb7");
    }
  }
  // daylight from the opening
  const sky = c.createRadialGradient(x, -hh * .15, 0, x, -hh * .15, hh * 1.05); sky.addColorStop(0, light ? `rgba(255,250,236,${.35 + .55 * open})` : `rgba(255,224,170,${.16 + .5 * open})`); sky.addColorStop(1, "rgba(255,224,170,0)"); c.fillStyle = sky; c.fillRect(0, 0, w, hh);
  const bg = css(el, "--bg"), fade = c.createLinearGradient(0, hh - 190, 0, hh - 62); fade.addColorStop(0, alpha(bg, 0)); fade.addColorStop(.72, alpha(bg, .88)); fade.addColorStop(1, bg); c.fillStyle = fade; c.fillRect(0, hh - 190, w, 191);
  // pigeons: one while it searches, a small flock once connected
  const flock = on ? 5 : busy ? 2 : 0;
  for (let i = 0; i < flock; i++) { const u = t * (.24 + i * .021) + i * 1.9, px = x + Math.cos(u) * w * (.36 - i * .025), py = hh * (.34 + .05 * i) + Math.sin(u * 2 + i) * hh * .10, far = .62 + .3 * Math.sin(u + 1.2), dir = -Math.sin(u) > 0 ? 1 : -1; bird(c, px, py, dir * far * Math.min(1.25, w / 360), "#fffaf0", "#d5c5ae", .25 + .75 * Math.cos(t * 9 + i * 2)); }
  let moved = busy || on || window.scanning; if (!moved) for (let i = 0; i < niches && !moved; i++) { const m = list[spread[i]] || 0, goal = m === 3 ? 1.6 : m === 1 ? 1 : m === 2 ? .12 : 0; moved = Math.abs((ease["n" + i] ?? goal) - goal) > .004; }
  return moved || Math.abs(ease.sky - .25) > .004 && !on;
});
