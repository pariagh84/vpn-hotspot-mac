#!/bin/bash
# cores.sh <folder>: builds or downloads what build.sh puts into the app.
# Needs Go, git and, for SNI Spoofer, Rust.
set -euo pipefail
HERE=$(cd "$(dirname "$0")/.." && pwd)
mkdir -p "$1"; OUT=$(cd "$1" && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
at() { git init -q "$T/$1"; git -C "$T/$1" fetch -q --depth 1 "$2" "$3"; git -C "$T/$1" checkout -q FETCH_HEAD; }

(cd "$HERE/engine" && GOTOOLCHAIN=go1.27.5 CGO_ENABLED=1 go build -trimpath -ldflags '-s -w' -o "$OUT/vpn-engine" ./cmd/vpn-engine)
if [ -d "$HERE/apps/ShirOKhorshid" ] || [ -d "$HERE/apps/AzadiTunnel" ]; then
  at psiphon https://github.com/shirokhorshid/psiphon-tunnel-core.git 8d6342ec68dd6d6926939347d3372a28874a15c4
  git -C "$T/psiphon" apply "$HERE/packaging/psiphon-bind-interface.patch"
  (cd "$T/psiphon/ConsoleClient" && GOTOOLCHAIN=go1.26.8 CGO_ENABLED=0 go build -trimpath -ldflags '-s -w' -o "$OUT/psiphon-core" .)
  # Connection settings and the server list, as AzadiTunnel publishes them.
  at azadi https://github.com/polamgh/AzadiTunnel.git 506c3e2830ed870a6f8e547e7a057b59fb7ed118
  cp "$T/azadi/AzadiTunnel/Resources/Bundled/psiphon-config.json" "$OUT/psiphon-config.json"
  cp "$T/azadi/AzadiTunnel/Resources/Bundled/psiphon-embedded-server-entries.txt" "$OUT/servers.txt"
fi
if [ -d "$HERE/apps/SNISpoofer" ]; then
  at sni https://github.com/therealaleph/sni-spoofing-rust.git d2956025c31d96f0f0a341af4f1a8eda204857c7
  (cd "$T/sni" && RUSTFLAGS="--remap-path-prefix=$HOME=/home" cargo build --release --locked && cp target/release/sni-spoof-rs "$OUT/")
fi
