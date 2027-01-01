import SwiftUI

@main struct VPNHotspotApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) var delegate
    @StateObject var tunnel = Tunnel(AppInfo(name: "VPN Hotspot", port: 20850, arguments: ["-share-other"]))
    var body: some Scene { MainWindow(title: "VPN Hotspot", tunnel: tunnel) { HotspotHome(tunnel: tunnel) } }
}

struct HotspotHome: View {
    @ObservedObject var tunnel: Tunnel
    @Environment(\.colorScheme) private var scheme
    private var look: Look {
        scheme == .dark
            ? Look(bg: Color(0x10182B), surface: Color(0x18223A), raised: Color(0x22304F), line: Color(0x2F4069), text: Color(0xEAF0FF), muted: Color(0x9DB0D8), accent: Color(0x6EA8FF), onAccent: Color(0x061A3B), good: Color(0x6EE7B0), bad: Color(0xFF9B9B))
            : Look(bg: Color(0xDCE9FF), surface: Color(0xF6F9FF), raised: Color(0xE8F0FF), line: Color(0xBFD3F7), text: Color(0x10203F), muted: Color(0x4D638F), accent: Color(0x1F62E0), onAccent: .white, good: Color(0x0E8A57), bad: Color(0xC03535))
    }
    var body: some View {
        VStack(spacing: 0) {
            Beacon(running: tunnel.share.running, waiting: tunnel.share.on && !tunnel.share.running, look: look).frame(height: 164).padding(.top, 26)
            Text(tunnel.share.running ? "Your iPhones can use this Mac's VPN" : tunnel.share.on ? "Waiting for a VPN" : "Share any VPN on this Mac")
                .font(.system(size: 20, weight: .semibold)).foregroundStyle(look.text).padding(.bottom, 4)
            Group { if tunnel.share.running { HStack(spacing: 14) { Label(tunnel.sent.bytes, systemImage: "arrow.up"); Label(tunnel.received.bytes, systemImage: "arrow.down") }.monospacedDigit() } else { Text("Works with whichever VPN app you have connected") } }
                .font(.system(size: 13)).foregroundStyle(look.muted).padding(.bottom, 16)
            VStack(spacing: 14) { SharePanel(tunnel: tunnel); Tools(tunnel: tunnel) }.padding(18).frame(maxHeight: .infinity, alignment: .top)
                .background(UnevenCard().fill(look.surface))
        }
        .background(look.bg)
        .modifier(Shell(tunnel: tunnel, look: look, width: 420, height: 860))
    }
}

struct UnevenCard: Shape {
    func path(in r: CGRect) -> Path { Path(roundedRect: CGRect(x: r.minX, y: r.minY, width: r.width, height: r.height + 40), cornerRadius: 28, style: .continuous) }
}

/// A Mac that sends out waves to the phones around it.
struct Beacon: View {
    let running, waiting: Bool
    let look: Look
    @Environment(\.accessibilityReduceMotion) private var still
    private let phones: [(Double, Double)] = [(-138, 8), (140, -22), (112, 50)]
    var body: some View {
        ZStack {
            TimelineView(.animation(minimumInterval: 1 / 30, paused: still || !(running || waiting))) { t in
                Canvas { c, size in
                    let mid = CGPoint(x: size.width / 2, y: size.height / 2)
                    for i in 0..<4 {
                        let p = running || waiting ? (t.date.timeIntervalSinceReferenceDate / (running ? 3.2 : 6) + Double(i) / 4).truncatingRemainder(dividingBy: 1) : Double(i) / 4
                        let r = 46 + p * 104
                        c.stroke(Path(ellipseIn: CGRect(x: mid.x - r, y: mid.y - r, width: r * 2, height: r * 2)), with: .color(look.accent.opacity((running ? 0.6 : 0.3) * (1 - p))), lineWidth: 2)
                    }
                }
            }.frame(width: 420, height: 380).allowsHitTesting(false)
            Image(systemName: "laptopcomputer").font(.system(size: 42, weight: .medium)).foregroundStyle(look.onAccent).frame(width: 96, height: 96).background(Circle().fill(look.accent))
            ForEach(0..<phones.count, id: \.self) { i in
                Image(systemName: "iphone").font(.system(size: 26, weight: .medium)).foregroundStyle(running ? look.text : look.muted.opacity(0.6)).offset(x: phones[i].0, y: phones[i].1)
            }
        }.animation(.easeInOut, value: running).accessibilityHidden(true)
    }
}
