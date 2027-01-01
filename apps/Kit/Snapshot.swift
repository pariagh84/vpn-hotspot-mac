#if SNAP
import AppKit
import SwiftUI

/// Pictures for checking the design, made without showing a window. Only built
/// with -D SNAP, so it is not in the apps. Everything shown is made up.
@MainActor enum Snapshot {
    static let env = ProcessInfo.processInfo.environment
    static func run(_ t: Tunnel) {
        if env["SNAP_LIVE"] != nil { return live(t) }
        t.state = ConnectionState(rawValue: env["SNAP_STATE"] ?? "off") ?? .off
        if t.state == .connected { t.country = "DE"; t.ping = 118; t.since = Date().addingTimeInterval(-754); t.sent = 4_718_592; t.received = 91_226_112 }
        if t.state == .failed { t.detail = "No server answered." }
        if env["SNAP_SHARE"] != nil { t.share = ShareStatus(on: true, running: true, link: "ss://ZXhhbXBsZTpub3QtYS1yZWFsLWtleQ@172.20.10.3:8388#Mac%20VPN", iphone: true, ip: "172.20.10.3", httpPort: 8899, ssPort: 8388, user: "iphone", password: "example-only") }
        NSApp.appearance = NSAppearance(named: env["SNAP_LIGHT"] != nil ? .aqua : .darkAqua)
        for w in NSApp.windows { w.setFrameOrigin(NSPoint(x: -6000, y: 0)) }
        DispatchQueue.main.asyncAfter(deadline: .now() + 1.6) { picture() }
    }

    private static func picture() {
            guard let main = NSApp.windows.first(where: { $0.contentView != nil && $0.frame.width > 300 }) else { exit(3) }
            guard let v = (main.attachedSheet ?? main).contentView, let rep = v.bitmapImageRepForCachingDisplay(in: v.bounds) else { exit(4) }
            v.cacheDisplay(in: v.bounds, to: rep)
            try? rep.representation(using: .png, properties: [:])?.write(to: URL(fileURLWithPath: env["SNAP_OUT"]!))
            exit(0)
    }

    /// Really connects, without touching the Mac's own settings.
    private static func live(_ t: Tunnel) {
        for w in NSApp.windows { w.setFrameOrigin(NSPoint(x: -6000, y: 0)) }
        t.connect(["mode": "psiphon", "region": ""])
        Timer.scheduledTimer(withTimeInterval: 0.5, repeats: true) { _ in
            MainActor.assumeIsolated {
                guard !t.country.isEmpty || t.state == .failed else { return }
                print("live:", t.state.rawValue, t.detail, t.country, t.ping, "ms, regions", t.regions.count)
                t.quit()
                picture()
            }
        }
    }
}
#endif
