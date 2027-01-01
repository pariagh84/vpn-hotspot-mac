#!/usr/bin/env python3
"""bundle.py <app> <out.html>: puts the page of one app into a single file."""
import base64, pathlib, re, sys
app, out = sys.argv[1], pathlib.Path(sys.argv[2])
here = pathlib.Path(__file__).resolve().parent
uses = {"shir": ["lion.png"], "azadi": ["azadi.png", "GrandHotel-Regular.ttf"]}.get(app, [])
def data(m):
    name = m[1]
    if name not in uses: return ""
    kind = "font/ttf" if name.endswith("ttf") else "image/png"
    return f"data:{kind};base64," + base64.b64encode((here / "img" / name).read_bytes()).decode()
page = (here / "index.html").read_text()
css = re.sub(r"img/([\w.-]+)", data, (here / "kit.css").read_text())
page = page.replace('<link rel="stylesheet" href="kit.css">', f"<style>{css}</style>\n<!--shell--><script>window.APP={app!r}</script>")
page = page.replace('<script src="demo.js"></script>\n', "")
def script(m):
    js = re.sub(r"img/([\w.-]+)", data, (here / m[1]).read_text())
    assert "</script" not in js
    return f"<script>{js}</script>"
page = re.sub(r'<script src="([\w.]+)"></script>', script, page)
out.parent.mkdir(parents=True, exist_ok=True)
out.write_text(page)
