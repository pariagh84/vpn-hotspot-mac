#!/bin/bash
# android.sh <app> <arm64|arm|amd64>: makes build/<id>-<version>-android-<arch>-unsigned.apk.
# CORES is the folder that cores.sh filled for android and the same processor.
set -euo pipefail
cd "$(dirname "$0")/.."
. packaging/apps.sh "$1"
ARCH=$2
case "$ARCH" in arm64) ABI=arm64-v8a ;; arm) ABI=armeabi-v7a ;; amd64) ABI=x86_64 ;; esac
case "$KEY" in # the page's background, light and dark, and the icon's edge
  shir) BG="#111214 #111214 #F5F3EC" ;; azadi) BG="#EDF2F7 #080D17 #0B0F16" ;; payload) BG="#0B1B1E #0B1B1E #0F2E33" ;; hotspot) BG="#DCE9FF #10182B #2C63D8" ;; kabootar) BG="#EFDFCA #1C1713 #C78A58" ;;
  *) echo "$NAME cannot work on Android without root"; exit 0 ;;
esac
M=android/app/src/main
rm -rf $M/assets $M/jniLibs; mkdir -p $M/assets $M/jniLibs/$ABI build
python3 ui/bundle.py "$KEY" $M/assets/page.html
for f in $DATA; do if [ -f "$CORES/$f" ]; then cp "$CORES/$f" $M/assets/; else cp "assets/$1/$f" $M/assets/; fi; done
for f in vpn-engine $NEED; do cp "$CORES/lib$f.so" $M/jniLibs/$ABI/; done
mkdir -p $M/res/drawable-nodpi; cp "assets/$1/square.png" $M/res/drawable-nodpi/icon_art.png
read -r LIGHT DARK EDGE <<< "$BG"
colors() { printf '<resources><color name="bg">%s</color><color name="icon">%s</color></resources>\n' "$2" "$EDGE" > "$M/res/$1/colors.xml"; }
colors values "$LIGHT"; colors values-night "$DARK"
(cd android && gradle -q --no-daemon assembleRelease "-Pkey=$KEY" "-Plabel=$NAME" "-Pversion=$VERSION" "-Pcode=$(echo "$VERSION" | awk -F. '{print $1*100+$2}')" "-Pabi=$ABI")
mv android/app/build/outputs/apk/release/app-release-unsigned.apk "build/$ID-$VERSION-android-$ARCH-unsigned.apk"
ls -la build/*.apk
