# apps.sh <app>, sourced: what the packages of every system need to know.
case "$1" in
  ShirOKhorshid) KEY=shir NAME="Shir o Khorshid" ID=shir-o-khorshid VERSION=1.2 ABOUT="One press connects the whole device through Psiphon servers" NEED="psiphon-core" DATA="psiphon-config.json servers.txt" ;;
  AzadiTunnel)   KEY=azadi NAME="AzadiTunnel" ID=azadi-tunnel VERSION=1.2 ABOUT="One press connects the whole device, with the way shown on a map" NEED="psiphon-core" DATA="psiphon-config.json servers.txt" ;;
  SNISpoofer)    KEY=sni NAME="SNI Spoofer" ID=sni-spoofer VERSION=1.2 ABOUT="Reaches your own server while the filter sees an allowed site" NEED="sni-spoof-rs" DATA="" ;;
  Injector)      KEY=payload NAME="Payload Tunnel" ID=payload-tunnel VERSION=1.2 ABOUT="Opens .ehi and .hat files and connects through your SSH server" NEED="" DATA="" ;;
  VPNHotspot)    KEY=hotspot NAME="VPN Hotspot" ID=vpn-hotspot VERSION=1.2 ABOUT="Shares any VPN on this device with phones near you" NEED="" DATA="" ;;
  Kabootar)      KEY=kabootar NAME="Kabootar" ID=kabootar VERSION=1.0 ABOUT="Finds working Telegram proxies and covers the whole device" NEED="psiphon-core" DATA="psiphon-config.json servers.txt proxies.txt" ;;
  *) echo "unknown app: $1" >&2; exit 2 ;;
esac
