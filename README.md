<p align="center"><img src="docs/icon.png" width="128" alt="VPN Hotspot icon"></p>
<h1 align="center">VPN Hotspot</h1>
<p align="center">Share your VPN with phones. For Windows, Mac, Linux and Android.</p>
<p align="center"><img src="docs/share.png" width="250" alt="VPN Hotspot: sharing with phones"></p>

Your computer has a working VPN and your phone does not. VPN Hotspot shares it: the phone scans a code and uses the computer's VPN. It even works for **the iPhone that gives this computer its internet**.

It is free and open source, and it has no ads, accounts or analytics.

## What it does

- **Works with any VPN** that covers this device or sets its proxy. There is nothing to set up in that VPN.
- **Covers every app on the phone** through a free app such as V2Box or Outline, or Safari and most apps with only a Wi-Fi proxy setting.
- **Uses a password**, so other people on the network cannot use your connection. Phones cannot reach your computer or its network through it.
- **Waits for the VPN.** Without one, nothing is shared, so a phone is never left unprotected without you noticing.
- **Tests the connection**, so you know the VPN works before you share it.
- **Keeps the computer awake** while sharing.

## Install

| System | Download | Then |
|---|---|---|
| **Windows** 10 or later | [`vpn-hotspot-1.2-windows-amd64-setup.exe`](https://github.com/pariagh84/vpn-hotspot-mac/releases/download/v1.2/vpn-hotspot-1.2-windows-amd64-setup.exe) | Open it. If SmartScreen appears, choose **More info > Run anyway** |
| Windows on ARM | [`vpn-hotspot-1.2-windows-arm64-setup.exe`](https://github.com/pariagh84/vpn-hotspot-mac/releases/download/v1.2/vpn-hotspot-1.2-windows-arm64-setup.exe) | The same |
| **Mac** with Apple silicon, macOS 13 or later | [`VPN-Hotspot-1.2-arm64.dmg`](https://github.com/pariagh84/vpn-hotspot-mac/releases/download/v1.2/VPN-Hotspot-1.2-arm64.dmg) | Drag **VPN Hotspot** into **Applications** and open it. Then allow it in **System Settings > Privacy & Security > Open Anyway** |
| **Linux** (Ubuntu 22.04, Debian 12 or later) | [`vpn-hotspot_1.2_amd64.deb`](https://github.com/pariagh84/vpn-hotspot-mac/releases/download/v1.2/vpn-hotspot_1.2_amd64.deb) or [`vpn-hotspot_1.2_arm64.deb`](https://github.com/pariagh84/vpn-hotspot-mac/releases/download/v1.2/vpn-hotspot_1.2_arm64.deb) | `sudo apt install ./vpn-hotspot_1.2_amd64.deb` |
| **Android** 8 or later | [`vpn-hotspot-1.2-android-arm64.apk`](https://github.com/pariagh84/vpn-hotspot-mac/releases/download/v1.2/vpn-hotspot-1.2-android-arm64.apk) | Open it and allow your browser to install apps. For old phones with a 32-bit processor there is [`vpn-hotspot-1.2-android-arm.apk`](https://github.com/pariagh84/vpn-hotspot-mac/releases/download/v1.2/vpn-hotspot-1.2-android-arm.apk) |

The warnings appear because the apps are not registered with Microsoft or Apple, which costs money every year. You only see them once. A portable `.zip` for Windows, a `.tar.gz` for other Linux systems and the SHA-256 sums are on the [release page](https://github.com/pariagh84/vpn-hotspot-mac/releases/latest).

<p align="center"><img src="docs/windows.png" height="420" alt="VPN Hotspot on Windows"> <img src="docs/android.png" height="420" alt="VPN Hotspot on Android"></p>

## Before you rely on it

- **The phone and the computer have to be on the same network**, such as the iPhone's own hotspot or your Wi-Fi.
- **What has been tested.** The Windows (x64), Linux and Android versions were tested on GitHub's machines and in an emulator, and the Mac version on a real Mac. Sharing with real phones, Android on a real phone, and Windows on ARM have not been tested yet. If something does not work, please open an issue.

## Build from source

Every push builds the Windows, Linux and Android versions on GitHub, in [`build.yml`](.github/workflows/build.yml). For the Mac version you need [Go](https://go.dev/dl/) and the Xcode command line tools.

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
| `apps/VPNHotspot`, `apps/Kit` | The Mac app, in Swift |
| `ui` | The window on other systems |
| `shell`, `android` | The Windows, Linux and Android apps around it |
| `packaging`, `ci` | Draw the icons, make the installers, and test them |

More apps: [Kabootar](https://github.com/pariagh84/kabootar) finds Telegram proxies and covers the whole device, [MahsaNG](https://github.com/pariagh84/mahsang-desktop-mac) finds free servers, and [NPVT Opener](https://github.com/pariagh84/npvt-opener) opens `.npvt` files.

## License and credits

[GPL-3.0](LICENSE). This app builds on the work of others, listed in [NOTICES](packaging/licenses/NOTICES.txt).
