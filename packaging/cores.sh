#!/bin/bash
# cores.sh <folder> [system arch]: builds or downloads what the packages need.
# Needs Go, git and, for SNI Spoofer, Rust. Without a system it builds for this
# computer; sni-spoof-rs is always built for this computer.
set -euo pipefail
HERE=$(cd "$(dirname "$0")/.." && pwd)
mkdir -p "$1"; OUT=$(cd "$1" && pwd)
export GOOS=${2:-$(go env GOHOSTOS)} GOARCH=${3:-$(go env GOHOSTARCH)}
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
at() { git init -q "$T/$1"; git -C "$T/$1" fetch -q --depth 1 "$2" "$3"; git -C "$T/$1" checkout -q FETCH_HEAD; }
EXE="" PRE="" CGO=0 FLAGS="-s -w"
case $GOOS in
  windows) EXE=.exe FLAGS="-s -w -H windowsgui" ;;
  darwin) CGO=1 ;;
  android) # as libraries, because Android only lets those be started
    PRE=lib EXE=.so CGO=1 FLAGS="-s -w -checklinkname=0" # a library looks up the phone's networks
    N=$(ls -d "$ANDROID_NDK"/toolchains/llvm/prebuilt/*/bin | head -1)
    case $GOARCH in arm64) export CC="$N/aarch64-linux-android24-clang" ;; arm) export CC="$N/armv7a-linux-androideabi24-clang" GOARM=7 ;; amd64) export CC="$N/x86_64-linux-android24-clang" ;; esac ;;
esac
has() { for a in "$@"; do [ -d "$HERE/apps/$a" ] && return 0; done; return 1; }

(cd "$HERE/engine" && GOTOOLCHAIN=go1.27.5 CGO_ENABLED=$CGO go build -trimpath -ldflags "$FLAGS" -o "$OUT/${PRE}vpn-engine$EXE" ./cmd/vpn-engine) &
if has ShirOKhorshid AzadiTunnel Kabootar; then
  at psiphon https://github.com/shirokhorshid/psiphon-tunnel-core.git 8d6342ec68dd6d6926939347d3372a28874a15c4
  git -C "$T/psiphon" apply --whitespace=nowarn "$HERE/packaging/psiphon.patch"
  (cd "$T/psiphon/ConsoleClient" && GOTOOLCHAIN=go1.26.8 CGO_ENABLED=$([ $GOOS = android ] && echo 1 || echo 0) go build -trimpath -ldflags "$FLAGS" -o "$OUT/${PRE}psiphon-core$EXE" .)
  # Connection settings and the server list, as AzadiTunnel publishes them.
  at azadi https://github.com/polamgh/AzadiTunnel.git 506c3e2830ed870a6f8e547e7a057b59fb7ed118
  cp "$T/azadi/AzadiTunnel/Resources/Bundled/psiphon-config.json" "$OUT/psiphon-config.json"
  cp "$T/azadi/AzadiTunnel/Resources/Bundled/psiphon-embedded-server-entries.txt" "$OUT/servers.txt"
fi
if has SNISpoofer && [ $GOOS != android ] && [ $GOOS/$GOARCH != windows/arm64 ]; then # WinDivert has no driver for ARM
  at sni https://github.com/therealaleph/sni-spoofing-rust.git d2956025c31d96f0f0a341af4f1a8eda204857c7
  (cd "$T/sni" && RUSTFLAGS="--remap-path-prefix=$HOME=/home ${RUSTFLAGS:-}" cargo build --release --locked && cp "target/release/sni-spoof-rs$EXE" "$OUT/")
fi
fetch() { # <url> <sha256>: unpacks a zip file into $T
  curl -fsSL --retry 4 -o "$T/f.zip" "$1"
  echo "$2  $T/f.zip" | sha256sum -c --quiet -
  (cd "$T" && 7z x -y -bso0 f.zip)
}
if [ $GOOS = windows ]; then # drivers that Windows trusts, signed by their makers
  fetch https://www.wintun.net/builds/wintun-0.14.1.zip 07c256185d6ee3652e09fa55c0b673e2624b565e02c4b9091c79ca7d2f24ef51
  cp "$T/wintun/bin/$GOARCH/wintun.dll" "$OUT/"
  if [ -f "$OUT/sni-spoof-rs.exe" ]; then
    fetch https://github.com/basil00/WinDivert/releases/download/v2.2.2/WinDivert-2.2.2-A.zip 63cb41763bb4b20f600b6de04e991a9c2be73279e317d4d82f237b150c5f3f15
    cp "$T/WinDivert-2.2.2-A/x64/WinDivert64.sys" "$OUT/"
  fi
fi
wait
ls -la "$OUT"
