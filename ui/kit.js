"use strict";
// The parts that every app uses. The shell around the page gives it
//   APP       which app this is
//   PLATFORM  darwin, windows, linux or android
//   STORE     what was saved before
//   native()  takes one message for the engine or, with "app", for the shell
// and calls fromEngine() and fromShell().
if (!window.native) {
  const post = window.webkit?.messageHandlers?.app || window.chrome?.webview || window.Shell;
  if (post) window.native = t => post.postMessage(t);
}
const PLATFORM = window.PLATFORM || "windows", APP = window.APP || new URLSearchParams(location.search).get("app") || "kabootar";
const device = { darwin: "Mac", android: "phone" }[PLATFORM] || "computer", Device = device[0].toUpperCase() + device.slice(1);
const S = { state: "off", detail: "", country: "", ping: 0, regions: [], up: 0, down: 0, share: {}, since: 0, progress: "", test: null, check: null, sheet: null, toast: "", qr: {}, store: window.STORE || {} };

// --- drawing: h() describes elements, patch() changes only what differs ---
const h = (tag, props, ...kids) => ({ tag, props: props || {}, kids: kids.flat(9).filter(k => k != null && k !== false && k !== true).map(k => typeof k === "object" ? k : { text: String(k) }) });
function make(v) {
  if (v.text !== undefined) return document.createTextNode(v.text);
  const el = v.tag === "svg" || v.svg ? document.createElementNS("http://www.w3.org/2000/svg", v.tag) : document.createElement(v.tag);
  el._v = { props: {}, kids: [] };
  patch(el, v);
  v.props.made && v.props.made(el);
  return el;
}
function patch(el, v) {
  const old = el._v.props, now = v.props;
  for (const k in { ...old, ...now }) {
    const a = now[k];
    if (k === "value") { if (el.value !== (a ?? "")) el.value = a ?? ""; continue; }
    if (k === "html") { if (old.html !== a) el.innerHTML = a; continue; }
    if (k === "made" || k === "key" || old[k] === a) continue;
    if (k.startsWith("on")) el[k] = a || null;
    else if (k === "disabled") el.disabled = !!a;
    else if (a == null || a === false) el.removeAttribute(k);
    else el.setAttribute(k, a === true ? "" : a);
  }
  if (now.html === undefined) {
    v.kids.forEach((k, i) => {
      const c = el.childNodes[i], o = c && (c._v || { text: c.data });
      if (!c) el.append(make(k));
      else if (k.text !== undefined && c.nodeType === 3) { if (c.data !== k.text) c.data = k.text; }
      else if (c.nodeType === 1 && o.tag === k.tag && o.props.key === k.props.key) patch(c, k);
      else el.replaceChild(make(k), c);
    });
    while (el.childNodes.length > v.kids.length) el.lastChild.remove();
  }
  el._v = { tag: v.tag, props: now, kids: v.kids };
}
// A hidden window gets no frames, and its state has to be right when it comes back.
const soon = f => document.hidden ? setTimeout(f, 30) : requestAnimationFrame(f);
let queued = false, screen = () => h("div");
function draw() { if (!queued) { queued = true; soon(() => { queued = false; paint(); }); } }
function paint() {
  const root = document.getElementById("app");
  root._v ||= { tag: "div", props: {}, kids: [] };
  const s = S.sheet && S.sheet();
  patch(root, h("div", {}, h("div", { class: "screen", key: "screen", inert: !!s }, screen()),
    s && h("div", { class: "shade", key: "shade", onclick: close }), s && h("section", { class: "sheet " + (s.low ? "low" : ""), key: "sheet " + s.title, role: "dialog", "aria-label": s.title },
      h("header", {}, h("h2", {}, s.title), h("button", { class: "link", onclick: close }, s.done || "Done")), h("div", { class: "in scroll" }, s.body), s.foot && h("div", { class: "foot" }, s.foot)),
    S.toast && h("div", { class: "toast", key: "toast " + S.toast, role: "status" }, S.toast)));
}
const set = o => { Object.assign(S, o); draw(); };
const open_ = sheet => set({ sheet });
function close() { const f = S.sheet && S.sheet.closed; S.sheet = null; f && f(); draw(); }
window.back = () => { if (S.sheet) { close(); return true; } return false; };
addEventListener("keydown", e => { if (e.key === "Escape") back(); });
let toastTimer;
function toast(text) { set({ toast: text }); clearTimeout(toastTimer); toastTimer = setTimeout(() => set({ toast: "" }), Math.min(7000, 1600 + text.length * 45)); }

// --- talking to the engine and the shell ---
const send = o => window.native(JSON.stringify(o));
const waiting = {}; let asked = 0;
const newId = () => Array.from(crypto.getRandomValues(new Uint8Array(8)), b => b.toString(16).padStart(2, "0")).join("");
const ask = o => new Promise(r => { o.id = ++asked; waiting[o.id] = r; send(o); });
window.fromShell = m => { const f = waiting[m.id]; delete waiting[m.id]; f && f(m.value); };
const copy = (text, said) => { send({ app: "copy", text }); toast(said || "Copied"); };
const paste = () => ask({ app: "paste" }).then(t => t || "");
const load = (k, d) => { try { return S.store[k] === undefined ? d : JSON.parse(S.store[k]); } catch { return d; } };
const save = (k, v) => { S.store[k] = JSON.stringify(v); send({ app: "store", key: k, value: S.store[k] }); };
const hooks = {};
window.fromEngine = e => {
  switch (e.event) {
    case "state": {
      const s = e.state || "off";
      if (s === "connected" && S.state !== "connected") S.since = e.since || Date.now();
      if (s !== "connecting") S.progress = "";
      if (s === "off") { S.country = ""; S.up = S.down = 0; }
      S.state = s; S.detail = (e.detail || "").replace(/^./, x => x.toUpperCase()); break;
    }
    case "country": S.country = e.country || ""; S.ping = e.ms || 0; break;
    case "regions": S.regions = e.regions || []; save("regions", S.regions); break;
    case "traffic": S.up = e.up || 0; S.down = e.down || 0; break;
    case "share": S.share = e.share || {}; break;
    case "progress": S.progress = e.detail || ""; break;
    case "test": S.test = e.test; break;
    case "check": S.check = e.check; break;
    case "qr": S.qr[e.detail] = e.qr; break;
    case "notice": toast(e.detail); break;
  }
  hooks[e.event] && hooks[e.event](e);
  draw();
};
const isOn = () => S.state === "connected" || S.state === "connecting";
const title = () => ({ off: "Not connected", connecting: "Connecting", connected: "Connected", failed: "Could not connect" })[S.state];
let connect = () => {};
const connectWith = o => { S.detail = ""; S.progress = ""; send({ cmd: "connect", full: load("whole", true), ...o }); };
const disconnect = () => send({ cmd: "disconnect" });
const toggle = () => isOn() ? disconnect() : connect();
window.toggle = toggle;
setInterval(() => S.state === "connected" && draw(), 1000);

// --- words ---
const names = new Intl.DisplayNames(["en"], { type: "region" });
const countryName = c => { try { return c ? names.of(c) : ""; } catch { return c; } };
// Windows has no flags in its emoji font, so the letters stand on a small plate.
const flag = c => PLATFORM === "windows" || PLATFORM === "linux"
  ? h("span", { class: "tiny", style: "font-weight:700;padding:3px 6px;border-radius:6px;background:var(--line)" }, c)
  : h("span", { style: "font-size:20px" }, String.fromCodePoint(...[...c].map(x => 127397 + x.charCodeAt())));
const bytes = n => { for (const u of ["bytes", "KB", "MB", "GB", "TB"]) { if (n < 1000) return (u === "bytes" || n >= 100 ? Math.round(n) : n.toFixed(1)) + " " + u; n /= 1000; } };
const clock = ms => { const s = Math.max(0, Math.floor(ms / 1000)), p = n => String(n).padStart(2, "0"); return s >= 3600 ? `${Math.floor(s / 3600)}:${p(Math.floor(s / 60) % 60)}:${p(s % 60)}` : `${Math.floor(s / 60)}:${p(s % 60)}`; };
const plural = (n, one, many) => `${n} ${n === 1 ? one : many || one + "s"}`;

// --- icons, drawn on a 24 grid ---
const paths = {
  bolt: "M13 2 5 13.5h6L10 22l9-12h-6.5z*", sliders: "M4 7h9M17 7h3M4 17h3M11 17h9M15 4.8a2.2 2.2 0 1 0 0 4.4 2.2 2.2 0 0 0 0-4.4M9 14.8a2.2 2.2 0 1 0 0 4.4 2.2 2.2 0 0 0 0-4.4", gauge: "M12 13l4-4M4.5 18a9 9 0 1 1 15 0", link: "M9.5 14.5l5-5M11 6.5l1.5-1.5a4.2 4.2 0 0 1 6 6L17 12.5M13 17.500l-1.500 1.500a4.2 4.2 0 0 1-6-6L7 11.500",
  screen: "M5 5h14v10H5zM2.500 19h19", phone: "M8 2.500h8a1.500 1.500 0 0 1 1.500 1.500v16a1.500 1.500 0 0 1-1.500 1.500H8A1.500 1.500 0 0 1 6.500 20V4A1.500 1.500 0 0 1 8 2.500zM11 18.800h2", right: "M9 5l7 7-7 7", updown: "M8 9.500l4-4 4 4M8 14.500l4 4 4-4", check: "M5 12.500l4.500 4.500L19 7.500", cross: "M6 6l12 12M18 6L6 18", copy: "M9 9h10v11H9zM5 15V4h10", trash: "M5 7h14M10 4h4M7 7l1 13h8l1-13M10.500 11v5.500M13.500 11v5.500",
  lock: "M6 11h12v9H6zM8.500 11V8a3.500 3.500 0 0 1 7 0v3", eye: "M2.500 12S6 5.500 12 5.500 21.500 12 21.500 12 18 18.500 12 18.500 2.500 12 2.500 12M12 9.200a2.800 2.800 0 1 0 0 5.600 2.800 2.800 0 0 0 0-5.600", server: "M4 5h16v6H4zM4 13h16v6H4zM7.500 8h.01M7.500 16h.01", power: "M12 3v9M7 6.300a8 8 0 1 0 10 0", down: "M12 4v15M6 13l6 6 6-6", up: "M12 20V5M6 11l6-6 6 6", search: "M10.500 4a6.500 6.500 0 1 0 0 13 6.500 6.500 0 0 0 0-13M15.500 15.500L20 20", globe: "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18M3 12h18M12 3c3 3 3.500 6 3.500 9s-.5 6-3.500 9c-3-3-3.500-6-3.500-9S9 6 12 3",
  chat: "M4 5h16v11h-8l-4.500 4v-4H4z", swap: "M4 8h14l-4-4M20 16H6l4 4", plus: "M12 5v14M5 12h14", folder: "M3 6h6l2 2.500h10V19H3z", dots: "M5 12h.01M12 12h.01M19 12h.01", save: "M12 4v11M7 10.500l5 5 5-5M4 20h16", info: "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18M12 11v5.500M12 7.500h.01", circle: "M12 4a8 8 0 1 0 0 16 8 8 0 0 0 0-16" };
const icon = (n, size = 18) => { const solid = paths[n].endsWith("*"); return h("svg", { viewBox: "0 0 24 24", width: size, height: size, fill: solid ? "currentColor" : "none", stroke: "currentColor", "stroke-width": solid ? 0 : 2, "stroke-linecap": "round", "stroke-linejoin": "round", "aria-hidden": "true", html: `<path d="${paths[n].replace("*", "")}"/>` }); };

// --- parts ---
const mainButton = (can = true, off = "Connect") => h("button", { class: "main " + (isOn() ? "" : "fill"), disabled: !can && !isOn(), onclick: toggle }, S.state === "connected" ? "Disconnect" : S.state === "connecting" ? "Cancel" : off);
const tile = (ic, name, text, o = {}) => h(o.onclick ? "button" : "div", { class: "tile", ...o.props, onclick: o.onclick }, h("span", { class: o.lit ? "good" : "muted" }, icon(ic)), h("span", { class: "grow" }, h("b", { class: "one" }, name), h("small", { class: "one" }, text)), o.end && h("span", { class: o.lit && o.end === "check" ? "good" : "muted" }, icon(o.end, o.end === "right" ? 14 : 17)));
const tabs = (now, list, pick) => h("div", { class: "tabs", role: "tablist" }, list.map(([id, name]) => h("button", { role: "tab", "aria-selected": String(id === now), onclick: () => pick(id) }, name)));
const field = (label, value, input, o = {}) => h("label", { class: "field " + (o.class || "") }, h("span", {}, label), h(o.rows ? "textarea" : "input", { value, rows: o.rows, class: o.mono ? "mono small" : "", placeholder: o.hint, type: o.type, spellcheck: "false", autocapitalize: "off", autocomplete: "off", disabled: o.disabled, oninput: e => input(e.target.value) }));
const group = (name, note, ...kids) => h("section", { class: "group" }, h("h3", {}, name), note && h("p", {}, note), kids);
const choice = (name, note, on, pick) => h("button", { class: "tile " + (on ? "picked" : ""), role: "radio", "aria-checked": String(on), onclick: pick }, h("span", { class: "radio" }), h("span", { class: "grow" }, h("b", {}, name), note && h("small", {}, note)));
const switchRow = (name, note, on, pick) => h("button", { class: "tile", role: "switch", "aria-checked": String(!!on), onclick: () => pick(!on) }, h("span", { class: "grow" }, h("b", {}, name), h("small", {}, note)), h("span", { class: "switch" }));
const numberRow = (name, note, v, lo, hi, step, unit, pick) => h("div", { class: "tile" }, h("span", { class: "grow" }, h("b", {}, name), h("small", {}, note)), h("span", { class: "stepper" }, h("button", { "aria-label": "Less", onclick: () => pick(Math.max(lo, v - step)) }, "−"), h("output", { class: "num small" }, v + unit), h("button", { "aria-label": "More", onclick: () => pick(Math.min(hi, v + step)) }, "+")));
const copyRow = (label, value, shown) => h("button", { class: "tile", onclick: () => copy(value, label + " copied") }, h("span", { class: "muted grow" }, label), h("span", { style: "font-weight:500" }, shown || value), h("span", { class: "muted" }, icon("copy", 16)));
const step = (n, text) => h("div", { class: "step" }, h("i", {}, n), h("span", {}, text));
const stats = () => h("span", { class: "stats num" }, h("span", {}, clock(Date.now() - S.since)), h("span", {}, icon("down", 12), bytes(S.down)), h("span", {}, icon("up", 12), bytes(S.up)));
const stateBlock = (off, connecting) => h("div", { class: "state", role: "status" }, h("h1", { class: S.state === "failed" ? "bad" : "" }, title()), h("p", {}, S.state === "connected" ? stats() : S.state === "connecting" ? S.progress || S.detail || connecting : S.state === "failed" ? S.detail : off));
const qr = text => { if (text && S.qr[text] === undefined) { S.qr[text] = null; send({ cmd: "qr", text }); } return h("div", { class: "qr", role: "img", "aria-label": "Code to scan", html: S.qr[text] ? `<svg viewBox="0 0 ${S.qr[text].size} ${S.qr[text].size}"><path d="${S.qr[text].path}" fill="#000"/></svg>` : '<svg viewBox="0 0 1 1"></svg>' }); };

// --- the second and third line of every main screen ---
const tools = options => { const c = S.check, ok = c && !c.running && !c.error; return h("div", { class: options ? "pair" : "" }, options && tile("sliders", "More options", options.text, { onclick: options.open, end: "right" }), tile("gauge", "Connection test", ok ? `${c.ping} ms, ${speed(c.mbps)} Mbps` : "Ping and speed", { onclick: () => open_(checkSheet), end: "right", lit: ok })); };
const choices = () => { const on = load("whole", true), s = S.share; return h("div", { class: "pair" }, PLATFORM === "darwin" ? tile("screen", "Whole Mac", on ? "Every app" : "Browsers only", { lit: on, end: on ? "check" : "circle", props: { role: "switch", "aria-checked": String(on) }, onclick: () => { save("whole", !on); draw(); if (isOn()) connect(); } }) : tile(PLATFORM === "android" ? "phone" : "screen", "Whole " + device, "Every app", { lit: true, end: "check" }), tile("link", PLATFORM === "android" ? "Other devices" : "Phones", s.running ? "Sharing" : s.on ? "Waiting" : "Not sharing", { lit: s.running, end: "right", onclick: () => open_(shareSheet) })); };

// --- sharing ---
let shareWay = 0;
const setSharing = on => { save("share", on); send({ cmd: "share", on, name: Device }); };
function sharePanel() {
  const s = S.share, where = s.iphone ? `Works for the iPhone this ${device} gets its internet from, and for others on its hotspot.` : s.hosting ? "Works for every device on this hotspot." : `Works for devices on the same Wi-Fi as this ${device}.`;
  const note = h("div", { class: "row small muted" }, h("span", { class: "grow" }, "Anyone with this code can use your connection."), h("button", { class: "link", onclick: () => send({ cmd: "newPassword" }) }, "New password"));
  return [switchRow(s.running ? "Sharing is on" : "Share this VPN", s.why || (s.on ? where : "iPhones, Android phones and other devices near you can use it."), s.on, setSharing),
    s.on && s.ip ? [tabs(shareWay, s.iphone ? [[0, "Phone giving the hotspot"], [1, "Other phones"]] : [[0, "With an app"], [1, "Without an app"]], n => { shareWay = n; draw(); }),
      shareWay === 0 ? [step(1, "On an iPhone, install V2Box or Outline from the App Store. On Android, install v2rayNG or Outline."), step(2, "Scan this code in V2Box or v2rayNG, or copy the key and paste it."), h("div", { style: s.running ? "" : "opacity:.25" }, qr(s.link)), copyRow("Key", s.link || "", "Copy, then paste on the phone"), step(3, "Turn the connection on in that app. It covers every app on the phone."), note]
        : [step(1, s.iphone ? `Join the same iPhone hotspot as this ${device}.` : `Join the same Wi-Fi as this ${device}.`), step(2, "Open the details of the Wi-Fi network, choose a manual proxy and turn on authentication."), h("div", { class: "stack" }, copyRow("Server", s.ip), copyRow("Port", String(s.httpPort)), copyRow("Username", s.user), copyRow("Password", s.password)), h("p", { class: "small muted" }, "This covers the browser and most apps. For every app, use the code on the other tab. Turn the proxy off when you stop sharing, or that phone will have no internet."), note]]
      : [step(1, `Connect the VPN on this ${device} as usual.`), step(2, "Turn on sharing above. A code appears here."), step(3, `Scan the code with a phone. Its traffic then goes through this ${device}'s VPN.`), h("p", { class: "small muted" }, "Sharing pauses whenever the VPN drops.")]];
}
const shareSheet = () => ({ title: "Share with other devices", body: sharePanel() });

// --- connection test ---
const speed = n => n >= 10 ? String(Math.round(n)) : (n || 0).toFixed(1);
function checkSheet() {
  const c = S.check || {}, marks = [0, 1, 5, 10, 50, 100, 500], v = c.mbps || 0;
  let part = 1;
  for (let i = 1; i < marks.length; i++) if (v < marks[i]) { part = (i - 1 + (v - marks[i - 1]) / (marks[i] - marks[i - 1])) / (marks.length - 1); break; }
  const arc = 2 * Math.PI * 88 * .75, cell = (name, val, unit, color) => h("div", { class: "tile center", style: "display:block;padding:10px 4px" }, h("span", { class: "num", style: `font-size:20px;font-weight:600;color:${color || "var(--text)"}` }, val, unit && h("small", { style: "display:inline;margin-left:3px" }, unit)), h("small", {}, name));
  const list = c.sites || ["Telegram", "YouTube", "Instagram", "WhatsApp", "X"].map(name => ({ name })), done = c.sites;
  const line = c.error || (c.running ? (c.step || "Testing") + "…" : !S.check ? (S.state === "connected" ? "Tests the VPN. " : `Not connected, so this tests the connection your ${device} has now. `) + "Loads up to 10 MB." : c.country ? `Sites see you in ${countryName(c.country)}.` : "");
  return { title: "Connection test", body: [
    h("div", { style: "position:relative;width:200px;height:182px;margin:0 auto" }, h("svg", { viewBox: "0 0 200 200", width: 200, height: 200, html: `<g fill="none" stroke-width="14" stroke-linecap="round" transform="rotate(135 100 100)"><circle cx="100" cy="100" r="88" stroke="var(--raised)" stroke-dasharray="${arc} 999"/><circle cx="100" cy="100" r="88" stroke="var(--accent)" style="transition:stroke-dasharray .3s" stroke-dasharray="${v ? Math.max(1, arc * part) : 0} 999" opacity="${v ? 1 : 0}"/></g>` }),
      h("div", { class: "center", style: "position:absolute;inset:60px 0 0" }, h("div", { class: "num", style: "font-size:46px;font-weight:600;line-height:1.1" }, v ? speed(v) : "–"), h("div", { class: "small muted" }, "Mbps download"))),
    h("p", { class: "center small " + (c.error ? "bad" : "muted"), style: "min-height:36px" }, line),
    h("div", { style: "display:grid;grid-template-columns:repeat(3,1fr);gap:8px" }, cell("Ping", c.ping || "–", "ms", !c.ping ? "" : c.ping < 200 ? "var(--good)" : c.ping < 500 ? "var(--accent)" : "var(--bad)"), cell("Varies by", c.ping ? c.jitter : "–", "ms"), cell("Lost", c.tries ? `${c.lost}/${c.tries}` : "–", "", c.lost ? "var(--bad)" : "")),
    h("div", { class: "list" }, list.map(s => h("div", {}, h("span", { class: !done ? "muted" : s.ok ? "good" : "bad" }, icon(!done ? "circle" : s.ok ? "check" : "cross", 16)), h("span", { class: "grow" }, s.name), h("span", { class: "small muted num" }, !done ? "" : s.ok ? `Opens, ${s.took} ms` : "Does not open"))))],
    foot: h("button", { class: "main " + (c.running ? "" : "fill"), onclick: () => { if (c.running) { send({ cmd: "stopTest" }); set({ check: null }); } else send({ cmd: "check" }); } }, c.running ? "Stop" : S.check ? "Test again" : "Start") };
}
checkSheet.closed = () => { if (S.check && S.check.running) { send({ cmd: "stopTest" }); S.check = null; } };

// --- exit country ---
let regionSearch = "";
const regionSheet = (now, pick) => { const f = () => {
  const all = (S.regions.length ? S.regions : "AT AU BE CA CH DE DK ES FI FR GB IE IN IT JP NL NO PL RO SE SG US".split(" ")).map(c => [c, countryName(c)]).filter(x => x[1].toLowerCase().includes(regionSearch.toLowerCase())).sort((a, b) => a[1].localeCompare(b[1]));
  const row = (c, name, ic) => h("button", { class: "tile", key: c, role: "radio", "aria-checked": String(c === now), onclick: () => { close(); if (c !== now) pick(c); } }, h("span", { style: "width:30px;display:grid;place-items:center" }, ic), h("b", { class: "grow" }, name), c === now && h("span", { class: "accent" }, icon("check")));
  return { title: "Exit country", body: [field("Search", regionSearch, v => { regionSearch = v; draw(); }), h("div", { class: "stack" }, !regionSearch && row("", "Best performance", h("span", { class: "accent" }, icon("bolt"))), all.map(([c, n]) => row(c, n, flag(c))))] }; }; f.closed = () => { regionSearch = ""; }; return f; };

// --- results of a test of addresses or sites ---
const testView = (t, what, picked, pick) => h("div", { class: "list", style: "padding-top:10px;padding-bottom:10px" }, h("div", {}, h("b", { class: "grow " + (t.ok ? "good" : t.running ? "" : "bad") }, t.error || (t.running ? `${t.done} of ${t.total} tried, ${t.ok} work` : t.ok ? `${t.ok} of ${t.total} ${what} work` : `None of the ${t.total} ${what} works on this network`))), t.running && h("div", { class: "run on", style: "min-height:4px;margin:4px 0" }, h("i")),
  (t.results || []).slice(0, 40).map(r => h("div", {}, h("span", { class: r.ok ? "good" : "bad" }, icon(r.ok ? "check" : "cross", 15)), h("span", { class: "grow mono small one" }, r.name), h("span", { class: "small muted num" }, r.ok ? `${r.took} ms` : r.why), r.ok && pick && (r.name === picked ? h("span", { class: "small good", style: "font-weight:600" }, "In use") : h("button", { class: "link", onclick: () => pick(r.name) }, "Use")))));
function start() {
  document.documentElement.dataset.app = APP; document.documentElement.dataset.platform = PLATFORM;
  screen = SCREENS[APP]();
  if (!window.native) demo();
  S.regions = load("regions", []);
  send({ app: "ready" }); paint();
  if (load("share", false)) setSharing(true);
}
