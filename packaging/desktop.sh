#!/bin/bash
# desktop.sh <app> <linux|windows> <amd64|arm64>: makes the packages in build/.
# CORES is the folder that cores.sh filled for the same system.
set -euo pipefail
cd "$(dirname "$0")/.."
. packaging/apps.sh "$1"
APP=$1 SYS=$2 ARCH=$3 ROOT=$PWD
EXE=""; [ "$SYS" = windows ] && EXE=.exe
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -p build
python3 ui/bundle.py "$KEY" shell/assets/page.html
cp "assets/$APP/icon.png" "assets/$APP/icon.ico" shell/assets/
D="$T/$ID"; mkdir -p "$D/licenses"
if [ "$SYS" = windows ]; then
  (cd shell && go run github.com/tc-hib/go-winres@v0.3.3 simply --arch "$ARCH" --icon assets/icon.ico --manifest gui --product-name "$NAME" --file-description "$NAME" --product-version "$VERSION.0.0" --file-version "$VERSION.0.0" --original-filename "$ID.exe")
  (cd shell && CGO_ENABLED=0 GOOS=windows GOARCH=$ARCH go build -trimpath -ldflags "-s -w -H windowsgui -X main.App=$KEY" -o "$D/$ID.exe" .)
  rm -f shell/rsrc_windows_*.syso
else
  (cd shell && CGO_ENABLED=1 GOOS=linux GOARCH=$ARCH go build -trimpath -ldflags "-s -w -X main.App=$KEY" -o "$D/$ID" .)
fi
for f in vpn-engine $NEED; do cp "$CORES/$f$EXE" "$D/"; done
for f in $DATA; do if [ -f "$CORES/$f" ]; then cp "$CORES/$f" "$D/"; else cp "assets/$APP/$f" "$D/"; fi; done
cp packaging/licenses/* "$D/licenses/"
if [ "$SYS" = windows ]; then
  cp "$CORES/wintun.dll" "$D/"
  [ "$KEY" = sni ] && cp "$CORES"/WinDivert*.sys "$D/"
  (cd "$T" && 7z a -tzip -mx=9 -bso0 "$ROOT/build/$ID-$VERSION-windows-$ARCH-portable.zip" "$ID")
  ISCC=$(command -v iscc || ls "/c/Program Files (x86)/Inno Setup 6/ISCC.exe" "/c/Program Files/Inno Setup 6/ISCC.exe" 2>/dev/null | head -1)
  FILES=0; [ "$KEY" = payload ] && FILES=1
  MSYS2_ARG_CONV_EXCL='*' "$ISCC" /Qp "/DName=$NAME" "/DId=$ID" "/DVersion=$VERSION" "/DAbout=$ABOUT" "/DArch=$ARCH" "/DSource=$(cygpath -w "$D")" "/DOut=$(cygpath -w "$ROOT/build")" "/DIcon=$(cygpath -w "$ROOT/assets/$APP/icon.ico")" "/DFiles=$FILES" "$(cygpath -w packaging/windows.iss)"
else
  MIME=""; [ "$KEY" = payload ] && MIME="MimeType=application/x-ehi;application/x-hat;"
  entry() { printf '[Desktop Entry]\nType=Application\nName=%s\nComment=%s\nExec=%s %%F\nIcon=%s\nTerminal=false\nCategories=Network;\nStartupWMClass=vpn-%s\n%s\n' "$NAME" "$ABOUT" "$1" "$2" "$KEY" "$MIME"; }
  # A folder that runs where it is put.
  cp "assets/$APP/icon.png" "$D/"
  printf '%s %s\n\nRun ./%s. It needs WebKitGTK 4.1 and polkit:\n  Debian, Ubuntu, Mint: sudo apt install libwebkit2gtk-4.1-0 pkexec\n  Fedora:               sudo dnf install webkit2gtk4.1 polkit\n  Arch:                 sudo pacman -S webkit2gtk-4.1 polkit\n' "$NAME" "$VERSION" "$ID" > "$D/README.txt"
  tar -C "$T" --owner=0 --group=0 -czf "build/$ID-$VERSION-linux-$ARCH.tar.gz" "$ID"
  rm "$D/README.txt"
  P="$T/deb"; mkdir -p "$P/DEBIAN" "$P/opt" "$P/usr/bin" "$P/usr/share/applications" "$P/usr/share/icons/hicolor/512x512/apps" "$P/usr/share/doc/$ID"
  cp -r "$D" "$P/opt/$ID"; rm "$P/opt/$ID/icon.png"
  ln -s "/opt/$ID/$ID" "$P/usr/bin/$ID"
  cp "assets/$APP/icon.png" "$P/usr/share/icons/hicolor/512x512/apps/$ID.png"
  cp packaging/licenses/NOTICES.txt "$P/usr/share/doc/$ID/copyright"
  entry "/opt/$ID/$ID" "$ID" > "$P/usr/share/applications/$ID.desktop"
  if [ "$KEY" = payload ]; then
    mkdir -p "$P/usr/share/mime/packages"
    printf '<?xml version="1.0"?>\n<mime-info xmlns="http://www.freedesktop.org/standards/shared-mime-info"><mime-type type="application/x-ehi"><comment>HTTP Injector configuration</comment><glob pattern="*.ehi"/></mime-type><mime-type type="application/x-hat"><comment>HA Tunnel Plus configuration</comment><glob pattern="*.hat"/><glob pattern="*.ha"/></mime-type></mime-info>\n' > "$P/usr/share/mime/packages/$ID.xml"
  fi
  find "$P" -type d -exec chmod 755 {} +; find "$P" -type f -exec chmod 644 {} +
  for f in "$ID" vpn-engine $NEED; do chmod 755 "$P/opt/$ID/$f"; done
  cat > "$P/DEBIAN/control" <<C
Package: $ID
Version: $VERSION
Architecture: $ARCH
Maintainer: pariagh84 <180170336+pariagh84@users.noreply.github.com>
Installed-Size: $(du -sk "$P/opt" | cut -f1)
Depends: libc6, libgtk-3-0t64 | libgtk-3-0, libwebkit2gtk-4.1-0, pkexec | policykit-1
Section: net
Priority: optional
Homepage: https://github.com/pariagh84/${REPO:-$ID}
Description: $ABOUT
C
  dpkg-deb --root-owner-group -Zxz --build "$P" "build/${ID}_${VERSION}_$ARCH.deb" >/dev/null
fi
ls -la build
