#!/bin/bash
# android.sh: installs each app on the emulator, opens it, and connects for
# real. adb's own programs are ordinary apps, so they show what other apps get.
set -uo pipefail
mkdir -p pictures; bad=0
T="$(ls -d "$ANDROID_HOME"/build-tools/35* | tail -1)"
keytool -genkeypair -keystore t.jks -storepass testtest -alias t -keyalg RSA -dname CN=test -validity 99 >/dev/null 2>&1
no() { echo "FAIL: $*"; bad=1; }
pic() { adb exec-out screencap -p > "pictures/$1.png"; }
log() { adb logcat -d -b main,system,events,crash | grep -E "$KEY|libvpn|AndroidRuntime.*(FATAL|Exception|at )" | grep -v 'avc: \|NetworkFactory' | cut -c1-260 | tail -"${1:-40}"; }
front() { # Google Play services restarts when the emulator is new, which ends windows with web content
  adb shell dumpsys window | grep mCurrentFocus | grep -q "$P/" && return
  echo "note: the window of $NAME was gone, opening it again"; adb logcat -d -b events | grep -E 'am_kill|am_crash|am_anr' | tail -3 | cut -c1-240
  adb shell am start -W -n $P/io.github.pariagh84.vpn.MainActivity >/dev/null 2>&1; sleep 4
}
shown() { # how long the window stays empty: an empty one makes a tiny picture, and the phone's own screens do not count
  local t=$SECONDS n seen=""
  while [ $((SECONDS-t)) -lt 45 ]; do
    if adb shell dumpsys window | grep mCurrentFocus | grep -q "$P/"; then
      n=$(adb exec-out screencap -p | wc -c); seen="$seen $((SECONDS-t))s:$((n/1000))k"
      [ "$n" -gt 90000 ] && { [ -n "${was:-}" ] && { echo "ok   the window of $NAME is there $((SECONDS-t)) s later ($seen )"; was=""; return; }; was=1; } || was=""
    else seen="$seen $((SECONDS-t))s:away"; was=""; fi
    sleep 1
  done
  no "the window of $NAME stays empty ($seen )"; adb logcat -d | grep -E "chromium|cr_|WebView|$KEY" | tail -60 | cut -c1-240
}
steady() { # many connections one after another through the tunnel
  local good=0 t took=""
  for _ in 1 2 3 4 5 6 7 8 9 10 11 12; do t=$(date +%s%N); [ -n "$(ip)" ] && { good=$((good+1)); took="$took $((($(date +%s%N)-t)/1000000))"; } || took="$took -"; done
  echo "$([ $good -ge 11 ] && echo "ok  " || echo "FAIL:") $NAME: $good of 12 connections work, ms:$took"; [ $good -ge 11 ] || { bad=1; adb shell cat /proc/net/dev | grep tun; }
}
tap() { # the middle of the thing that says exactly this; $2: in the notifications, $3: where it is when the screen never rests
  for _ in 1 2 3 4 5 6; do
    [ -n "${2:-}" ] || front
    adb shell rm -f /sdcard/u.xml; said=$(adb shell uiautomator dump /sdcard/u.xml 2>&1 | tail -1)
    xy=$(adb shell cat /sdcard/u.xml 2>/dev/null | python3 -c "
import re,sys
for n in re.findall(r'<node[^>]*>',sys.stdin.read()):
    if re.search(r'(text|content-desc)=\"'+sys.argv[1]+'\"',n):
        a=list(map(int,re.findall(r'\d+',re.search(r'bounds=\"([^\"]*)',n)[1]))); print((a[0]+a[2])//2,(a[1]+a[3])//2); break" "$1")
    [ -n "$xy" ] && { adb shell input tap $xy; return 0; }
    sleep 2
  done; echo "note: nothing says $1: $said"
  [ -n "${3:-}" ] && { front; adb shell input tap $3; return 0; }
  no "nothing says $1"; return 1
}
get() { adb shell "(printf 'GET $2 HTTP/1.0\r\nHost: $1\r\nUser-Agent: test\r\n\r\n'; sleep 3) | timeout 15 nc -4 -w 12 $1 80" 2>/dev/null | tr -d '\r'; }
# The emulator's network drops a connection whose sender hangs up first, hence the sleep.
# By number, because that also works without names.
where=$(getent ahostsv4 api.ipify.org | awk '{print $1; exit}')
direct() { adb shell "(printf 'GET / HTTP/1.0\r\nHost: api.ipify.org\r\nUser-Agent: test\r\n\r\n'; sleep 3) | timeout 15 nc -4 -w 12 $where 80" 2>&1 | tr -d '\r' | tail -1; }
ip() { get api.ipify.org / | tail -1 | grep -oE '^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$'; }
adb shell settings put global hide_error_dialogs 1 # the emulator's own "isn't responding" boxes cover the apps
for _ in 1 2 3 4 5 6 7 8; do own=$(direct | grep -oE '^[0-9.]+$'); [ -n "$own" ] && break; sleep 4; done; echo "own address ends in ${own: -3}"; [ -n "$own" ] || { no "the emulator has no internet: $(direct)"; adb shell ping -c1 -W3 1.1.1.1 | tail -2; adb shell getprop | grep -i dns; adb shell ip route get $where; }
adb shell cmd uimode night no >/dev/null; sleep 2
for a in $(ls apps | grep -v Kit); do
  . packaging/apps.sh "$a"; P=io.github.pariagh84.$KEY
  f=$(ls build/$ID-$VERSION-android-amd64-unsigned.apk 2>/dev/null) || continue
  java -jar "$T/lib/apksigner.jar" sign --ks t.jks --ks-pass pass:testtest "$f" && adb install -r "$f" | grep -v '^All\|^Install\|^Perf\|^Succ' || true
  adb shell pm path $P >/dev/null || { no "$NAME does not install"; continue; }
  adb shell pm grant $P android.permission.POST_NOTIFICATIONS; adb shell appops set $P ACTIVATE_VPN allow
  adb logcat -b all -c
  adb shell am start -W -n $P/io.github.pariagh84.vpn.MainActivity | grep -E 'Status|Time|Error' | tr '\n' ' '; echo "$NAME"; sleep 6; front; pic "$ID"
  adb shell ps -A -o ARGS | grep "$P" | grep -q libvpn-engine || { no "$NAME has no engine"; log 60; }
  if [ "$KEY" = shir ] || [ "$KEY" = kabootar ]; then
    if [ "$KEY" = shir ]; then tap Connect; else tap "Find a proxy and connect"; fi; button=$xy
    sleep 8; pic "$ID-connecting"; x=""; t=$SECONDS
    while [ $((SECONDS-t)) -lt 150 ]; do sleep 3; adb shell ip route get 1.1.1.1 2>/dev/null | grep -q tun && x=$(ip) && break; done
    pic "$ID-on"
    if [ -n "$x" ] && [ "$x" != "$own" ]; then echo "ok   $NAME: another app has the address ${x: -3} after $((SECONDS-t+8)) s"; else no "$NAME: another app has the address '${x: -3}'"; log 60; fi
    y=""; for n in 1 2 3; do get www.youtube.com /generate_204 | head -1 | grep -q 204 && { y=$n; break; }; done; [ -n "$y" ] && echo "ok   YouTube opens, try $y" || no "YouTube does not open"
    steady
    adb shell input keyevent HOME; sleep 15; [ -n "$(ip)" ] && adb shell ip route get 1.1.1.1 | grep -q tun && echo "ok   in the background" || no "$NAME stops in the background"
    adb shell am start -n $P/io.github.pariagh84.vpn.MainActivity >/dev/null 2>&1; sleep 3
    w=$(adb shell pidof "$P:window"); adb shell su 0 kill -9 $w; sleep 4
    [ -n "$w" ] && [ "$(adb shell pidof "$P:window")" != "$w" ] || no "could not end the window"
    [ -n "$(ip)" ] && adb shell ip route get 1.1.1.1 | grep -q tun && echo "ok   the VPN goes on without the window" || no "$NAME ends with its window"
    adb shell cmd statusbar expand-notifications; sleep 2; pic "$ID-note"; adb shell cmd statusbar collapse; sleep 1
    adb shell am start -n $P/io.github.pariagh84.vpn.MainActivity >/dev/null 2>&1; shown; sleep 2; pic "$ID-again"
    if [ "$KEY" = shir ]; then adb shell cmd statusbar expand-notifications; sleep 2; tap Disconnect notes; adb shell cmd statusbar collapse; else tap Disconnect "" "$button"; fi; sleep 4
    now=$(direct); [ -n "$own" ] && [ "$now" = "$own" ] && echo "ok   everything is as before" || no "$NAME leaves something behind: '${now: -3}', not '${own: -3}'"
    adb shell ip route get 1.1.1.1 | grep -q tun && no "the tunnel stays"
  fi
  adb logcat -d -b crash | grep -E -A12 "Process: $P|>>> $P|vpn-engine|psiphon-core" && no "$NAME crashed" # uiautomator itself crashes at times
  adb shell cmd uimode night yes >/dev/null; sleep 2; front; pic "$ID-dark"; adb shell cmd uimode night no >/dev/null; sleep 1
  adb shell ps -A -o ARGS | grep "$P" | grep -q libvpn-engine || { no "$NAME loses its engine when the colours change"; }
  adb shell am force-stop $P; sleep 2
  adb shell ps -A -o ARGS | grep "$P" | grep -q libvpn-engine && no "the engine of $NAME stays"
done
exit $bad
