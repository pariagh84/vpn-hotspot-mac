#!/usr/bin/env python3
"""live.py <folder of cores> <app> [out]: drives the real engine on a test
machine, covers the whole system and asks from other programs what happened.
It needs administrator rights, so it only belongs on machines made for tests."""
import json, os, socket, struct, subprocess, sys, tempfile, threading, time
cores, app = os.path.abspath(sys.argv[1]), sys.argv[2]
win = os.name == "nt"; exe = ".exe" if win else ""
at = lambda n: os.path.join(cores, n)
d = tempfile.mkdtemp(prefix="live")
args = [at("vpn-engine" + exe), "-dir", d, "-port", "21990", "-name", "Test", "-psiphon", at("psiphon-core" + exe), "-psiphon-config", at("psiphon-config.json"), "-psiphon-servers", at("servers.txt")]
t0 = time.time(); bad = []
def note(*a): print(f"{time.time()-t0:6.1f}s", *a, flush=True)
def curl(url):
    r = subprocess.run(["curl", "-sS", "-m", "25", url], capture_output=True, text=True, errors="replace")
    return (r.stdout or r.stderr).strip()[:300]
def telegram(ip, kind=b"\xef"):
    s = socket.create_connection((ip, 443), 15); s.settimeout(20)
    n = os.urandom(16); body = struct.pack("<I", 0xBE7E8EF1) + n; m = struct.pack("<qqi", 0, int(time.time()) << 32, len(body)) + body
    s.sendall(kind + bytes([len(m) // 4]) + m); got = s.recv(200); s.close()
    return n in got
def check(name, ok, *more):
    note("ok  " if ok else "FAIL", name, *more)
    if not ok: bad.append(name)
home = curl("https://api.ipify.org"); note("own address ends in", home[-3:])
p = subprocess.Popen(args, stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, encoding="utf-8")
def say(**o): p.stdin.write(json.dumps(o) + "\n"); p.stdin.flush()
timer = threading.Timer(540, p.kill); timer.start()
opts = {"protocol": "auto", "beast": True, "workers": 30}
tried = 0
def go():
    if app == "kabootar": say(cmd="findProxies")
    else: say(cmd="connect", mode="psiphon", full=True, options=opts)
go(); state = ""
for line in p.stdout:
    e = json.loads(line)
    if e["event"] == "proxies" and not e["proxies"]["running"]:
        x = e["proxies"]; r = [i for i in x.get("results") or [] if i["kind"] == "mtproto" and i["ok"]][:6]
        check("search", bool(r), x.get("found"), "found,", x.get("ok"), "work", x.get("error", ""))
        if not r: break
        say(cmd="connect", mode="telegram", full=True, text="\n".join(i["link"] for i in r), options=opts)
    if e["event"] in ("state", "progress", "notice", "country"): note(e.get("state", e["event"]), e.get("detail", ""), e.get("country", ""))
    if e.get("state") == "failed":
        tried += 1
        if tried < 2: go(); continue
        check("connect", False, e.get("detail")); break
    if e.get("state") == "connected":
        ip = curl("https://api.ipify.org"); check("another program has another address", ip.count(".") == 3 and ip != home, ip[-3:])
        for u in ("https://www.youtube.com/generate_204", "https://www.instagram.com/robots.txt"): x = curl(u); check("open " + u, not x.startswith("curl"), x[:60].replace("\n", " "))
        try: names = {a[4][0] for a in socket.getaddrinfo("www.example.com", 443)}; check("names", bool(names), names)
        except OSError as x: check("names", False, x)
        for dc in ("149.154.167.50", "91.108.56.130"):
            try: ok = telegram(dc)
            except OSError as x: ok = False; note(x)
            check("Telegram " + dc, ok)
        say(cmd="check")
    if e["event"] == "check" and not e["check"]["running"]:
        c = e["check"]; check("connection test", not c.get("error") and c.get("mbps"), c.get("ping"), "ms", round(c.get("mbps") or 0, 1), "Mbps", c.get("country"), c.get("error", ""))
        say(cmd="disconnect"); state = "leaving"
    if state == "leaving" and e.get("state") == "off": break
timer.cancel(); p.stdin.close()
try: p.wait(25)
except subprocess.TimeoutExpired: p.kill(); check("the engine ends", False)
time.sleep(2); ip = curl("https://api.ipify.org"); check("everything is as before", ip == home, ip[-3:] if ip != home else "")
print("FAILED: " + ", ".join(bad) if bad else "all good"); sys.exit(bool(bad))
