#!/bin/bash
# build.sh <app>: makes build/<name>.app and its DMG.
# CORES is a folder with vpn-engine, psiphon-core, sni-spoof-rs,
# psiphon-config.json and servers.txt.
set -euo pipefail
cd "$(dirname "$0")/.."
VERSION=1.1
EXTRA=""
case "$1" in
  ShirOKhorshid) NAME="Shir o Khorshid" ID=shir-o-khorshid NEED="psiphon-core" DATA="psiphon-config.json servers.txt" ;;
  AzadiTunnel)   NAME="AzadiTunnel" ID=azadi-tunnel NEED="psiphon-core" DATA="psiphon-config.json servers.txt" ;;
  SNISpoofer)    NAME="SNI Spoofer" ID=sni-spoofer NEED="sni-spoof-rs" DATA="" ;;
  Injector)      NAME="Payload Tunnel" ID=payload-tunnel NEED="" DATA="" ;;
  VPNHotspot)    NAME="VPN Hotspot" ID=vpn-hotspot NEED="" DATA="" ;;
  *) echo "unknown app" >&2; exit 2 ;;
esac
if [ "$1" = Injector ]; then # the files it opens
  type() { echo "<dict><key>UTTypeIdentifier</key><string>local.payload-tunnel.$1</string><key>UTTypeDescription</key><string>$2</string><key>UTTypeConformsTo</key><array><string>public.data</string></array><key>UTTypeTagSpecification</key><dict><key>public.filename-extension</key><array>$3</array></dict></dict>"; }
  EXTRA="<key>CFBundleDocumentTypes</key><array><dict><key>CFBundleTypeName</key><string>VPN configuration</string><key>CFBundleTypeRole</key><string>Viewer</string><key>LSHandlerRank</key><string>Alternate</string><key>LSItemContentTypes</key><array><string>local.payload-tunnel.ehi</string><string>local.payload-tunnel.hat</string></array></dict></array>
<key>UTImportedTypeDeclarations</key><array>$(type ehi "HTTP Injector configuration" "<string>ehi</string>")$(type hat "HA Tunnel Plus configuration" "<string>hat</string><string>ha</string>")</array>"
fi
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
A="$T/dmg/$NAME.app"; C="$A/Contents"
mkdir -p "$C/MacOS" "$C/Helpers" "$C/Resources/Licenses" build
swiftc -O -parse-as-library -target arm64-apple-macos13.0 -o "$C/MacOS/$NAME" apps/Kit/*.swift $(find "apps/$1" -name '*.swift')
for f in vpn-engine $NEED; do cp "$CORES/$f" "$C/Helpers/"; done
for f in $DATA; do cp "$CORES/$f" "$C/Resources/"; done
case "$1" in
  ShirOKhorshid) cp assets/ShirOKhorshid/lion.png "$C/Resources/" ;;
  AzadiTunnel) cp assets/AzadiTunnel/GrandHotel-Regular.ttf "$C/Resources/"; sips -z 128 128 assets/AzadiTunnel/icon-original.png --out "$C/Resources/logo.png" >/dev/null ;;
esac
cp packaging/licenses/* "$C/Resources/Licenses/"
swiftc -o "$T/icon" packaging/icon.swift
"$T/icon" "$1" "assets/$1" "$T/icon.png"
mkdir "$T/i.iconset"
for s in 16 32 128 256 512; do
  sips -z $s $s "$T/icon.png" --out "$T/i.iconset/icon_${s}x$s.png" >/dev/null
  sips -z $((s*2)) $((s*2)) "$T/icon.png" --out "$T/i.iconset/icon_${s}x$s@2x.png" >/dev/null
done
iconutil -c icns "$T/i.iconset" -o "$C/Resources/AppIcon.icns"
cat > "$C/Info.plist" <<P
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleName</key><string>$NAME</string>
<key>CFBundleExecutable</key><string>$NAME</string>
<key>CFBundleIdentifier</key><string>local.$ID</string>
<key>CFBundleIconFile</key><string>AppIcon</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>$VERSION</string>
<key>CFBundleVersion</key><string>1</string>
<key>LSMinimumSystemVersion</key><string>13.0</string>
<key>LSApplicationCategoryType</key><string>public.app-category.utilities</string>
<key>NSHighResolutionCapable</key><true/>
<key>NSLocalNetworkUsageDescription</key><string>Lets phones near you use this Mac's VPN when you turn sharing on.</string>
$EXTRA
</dict></plist>
P
plutil -lint -s "$C/Info.plist"
for h in "$C/Helpers"/*; do codesign --force --sign - "$h"; done
codesign --force --sign - "$A"
codesign --verify --deep --strict "$A"
ln -s /Applications "$T/dmg/Applications"
OUT="build/${NAME// /-}-$VERSION-arm64.dmg"
hdiutil create -quiet -volname "$NAME" -srcfolder "$T/dmg" -format ULFO -ov "$OUT"
hdiutil verify -quiet "$OUT"
echo "$OUT $(du -h "$OUT" | cut -f1)"
