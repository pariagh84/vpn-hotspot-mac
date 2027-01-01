#!/bin/bash
# icons.sh: draws the icons for Windows, Linux and Android. Runs on a Mac; the
# results are kept in assets/<app>/, because the other systems cannot draw them.
set -euo pipefail
cd "$(dirname "$0")/.."
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
swiftc -o "$T/icon" packaging/icon.swift
for d in assets/*/; do
  app=$(basename "$d")
  "$T/icon" "$app" "$d" "$T/a.png"
  "$T/icon" "$app" "$d" "$T/s.png" square
  sips -c 880 880 "$T/a.png" --out "$T/c.png" >/dev/null
  sips -z 512 512 "$T/c.png" --out "$d/icon.png" >/dev/null
  sips -c 824 824 "$T/s.png" --out "$T/q.png" >/dev/null
  sips -z 432 432 "$T/q.png" --out "$d/square.png" >/dev/null
  for s in 16 20 24 32 40 48 64 128 256; do sips -z $s $s "$T/c.png" --out "$T/$s.png" >/dev/null; done
  python3 - "$T" "$d/icon.ico" <<'P'
import struct, sys
t, out = sys.argv[1:]; sizes = [16, 20, 24, 32, 40, 48, 64, 128, 256]; b = [open(f"{t}/{s}.png", "rb").read() for s in sizes]
head, at = struct.pack("<3H", 0, 1, len(b)), 6 + 16 * len(b)
for s, x in zip(sizes, b): head += struct.pack("<4B2H2I", s % 256, s % 256, 0, 0, 1, 32, len(x), at); at += len(x)
open(out, "wb").write(head + b"".join(b))
P
done
