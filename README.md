<p align="center"><img src="docs/icon.png" width="128" alt="VPN Hotspot icon"></p>
<h1 align="center">VPN Hotspot for Mac</h1>
<p align="center"><img src="docs/share.png" width="250" alt="VPN Hotspot: sharing with iPhones"></p>

Your Mac has a working VPN and your phone does not. VPN Hotspot shares it: the phone scans a code and uses the Mac's VPN. It even works for **the iPhone that gives this Mac its internet**.

It is free and open source, and it has no ads, accounts or analytics.

## What it does

- **Works with any VPN** that covers this Mac or sets its proxy. There is nothing to set up in that VPN.
- **Covers every app on the phone** through a free app such as V2Box or Outline, or Safari and most apps with only a Wi-Fi proxy setting.
- **Uses a password**, so other people on the network cannot use your connection. Phones cannot reach your Mac or its network through it.
- **Waits for the VPN.** Without one, nothing is shared, so a phone is never left unprotected without you noticing.
- **Keeps the Mac awake** while sharing.

## Install

You need a Mac with Apple silicon (M1 or later) and macOS 13 or later.

1. Download the `.dmg` file from the [latest release](https://github.com/pariagh84/vpn-hotspot-mac/releases/latest).
2. Open it and drag **VPN Hotspot** into **Applications**.
3. Open the app. macOS will block it the first time, because it is not notarized by Apple.
4. Go to **System Settings > Privacy & Security**, scroll down, and click **Open Anyway**. You only do this once.

## Before you rely on it

- **The phone and the Mac have to be on the same network**, such as the iPhone's own hotspot or your Wi-Fi.
- **Sharing is tested between programs on a Mac, not yet with real iPhones.** If a phone does not connect, please open an issue.

## Build from source

You need [Go](https://go.dev/dl/) and the Xcode command line tools.

```bash
git clone https://github.com/pariagh84/vpn-hotspot-mac.git
cd vpn-hotspot-mac
bash packaging/cores.sh cores
CORES="$PWD/cores" bash packaging/build.sh VPNHotspot
```

The installer is then in `build/`. Run the tests with `cd engine && go test ./...`.

| Folder | What it does |
|---|---|
| `engine` | The networking, in Go. Several apps share it, so it can do more than this app uses |
| `apps/VPNHotspot` | This app's window, in SwiftUI |
| `apps/Kit` | The parts of the window that the apps share |
| `packaging` | Draws the icon and makes the installer |

More Mac apps: [MahsaNG](https://github.com/pariagh84/mahsang-desktop-mac) finds free servers, and [NPVT Opener](https://github.com/pariagh84/npvt-opener) opens `.npvt` files.

## License and credits

[GPL-3.0](LICENSE). This app builds on the work of others, listed in [NOTICES](packaging/licenses/NOTICES.txt).
