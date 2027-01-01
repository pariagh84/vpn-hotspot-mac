#!/bin/bash
# windows.sh <system> <arch>: installs each package like a user would, opens the
# app, takes a picture and closes it again.
set -uo pipefail
mkdir -p pictures; bad=0
if [ "$1" = linux ]; then
  export DISPLAY=:77 LANG=C.UTF-8
  Xvfb :77 -screen 0 1280x900x24 >/dev/null 2>&1 & sleep 2
  eval "$(dbus-launch --sh-syntax)"
  sudo apt-get install -qy ./build/*.deb >/dev/null || { echo "FAIL: a package does not install"; exit 1; }
  for f in /usr/share/applications/*.desktop; do grep -q StartupWMClass=vpn- "$f" && { desktop-file-validate "$f" || bad=1; }; done
fi
for a in $(ls apps | grep -v Kit); do
  . packaging/apps.sh "$a"
  export VPNAPP_TEST=1
  if [ "$1" = linux ]; then
    "$ID" > "pictures/$ID.log" 2>&1 & p=$!
    sleep 7; import -window root "pictures/$ID.png"
    kill -0 $p || { echo "FAIL: $NAME ended by itself"; cat "pictures/$ID.log"; bad=1; }
    pgrep -f "/opt/$ID/vpn-engine" >/dev/null || { echo "FAIL: $NAME has no engine"; bad=1; }
    "$ID"; sleep 1 # a second start must only show the first window
    [ "$(pgrep -xc "${ID:0:15}")" = 1 ] || { echo "FAIL: $NAME runs twice"; bad=1; }
    kill $p; sleep 2
    pgrep -f "/opt/$ID/vpn-engine" >/dev/null && { echo "FAIL: the engine of $NAME stays"; bad=1; }
  else
    powershell -NoProfile -File ci/window.ps1 -Name "$NAME" -Id "$ID" -Setup "$(cygpath -w "$(ls build/$ID-$VERSION-windows-$2-setup.exe)")" || bad=1
  fi
done
ls -la pictures; exit $bad
