import CoreImage.CIFilterBuiltins
import SwiftUI

/// One app's colours.
struct Look {
    var bg, surface, raised, line, text, muted, accent, onAccent, good, bad: Color
    var corner: CGFloat = 20
}

private struct LookKey: EnvironmentKey {
    static let defaultValue = Look(bg: .black, surface: .gray, raised: .gray, line: .gray, text: .white, muted: .gray, accent: .blue, onAccent: .white, good: .green, bad: .red)
}
extension EnvironmentValues { var look: Look { get { self[LookKey.self] } set { self[LookKey.self] = newValue } } }

extension Color {
    init(_ hex: UInt32, _ alpha: Double = 1) {
        self.init(.sRGB, red: Double(hex >> 16 & 255) / 255, green: Double(hex >> 8 & 255) / 255, blue: Double(hex & 255) / 255, opacity: alpha)
    }
}

/// The large button at the heart of every app.
struct MainButton: ButtonStyle {
    @Environment(\.look) var look
    var filled = true
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.system(size: 16, weight: .semibold))
            .foregroundStyle(filled ? look.onAccent : look.text)
            .frame(maxWidth: .infinity, minHeight: 52)
            .background(RoundedRectangle(cornerRadius: 26, style: .continuous).fill(filled ? look.accent : look.raised))
            .overlay(RoundedRectangle(cornerRadius: 26, style: .continuous).fill(LinearGradient(colors: [.white.opacity(filled ? 0.22 : 0.05), .clear], startPoint: .top, endPoint: .center)).allowsHitTesting(false))
            .shadow(color: filled ? look.accent.opacity(0.35) : .clear, radius: 14, y: 5)
            .brightness(configuration.isPressed ? -0.07 : 0)
            .scaleEffect(configuration.isPressed ? 0.985 : 1)
            .animation(.easeOut(duration: 0.12), value: configuration.isPressed)
            .contentShape(Rectangle())
    }
}

struct RowButton: ButtonStyle {
    @Environment(\.look) var look
    @State private var hover = false
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .padding(.horizontal, 14).frame(maxWidth: .infinity, minHeight: 48)
            .background(RoundedRectangle(cornerRadius: 14, style: .continuous).fill(look.raised).brightness(configuration.isPressed ? -0.04 : hover ? 0.05 : 0))
            .contentShape(Rectangle())
            .onHover { hover = $0 }
    }
}

/// A full-width choice between two or three things.
struct Tabs<T: Hashable>: View {
    @Binding var choice: T
    let names: [(T, String)]
    @Environment(\.look) var look
    var body: some View {
        HStack(spacing: 4) {
            ForEach(names, id: \.0) { n, title in
                Button { withAnimation(.easeOut(duration: 0.15)) { choice = n } } label: {
                    Text(title).font(.system(size: 13, weight: .semibold)).foregroundStyle(choice == n ? look.onAccent : look.muted)
                        .frame(maxWidth: .infinity, minHeight: 30).background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(choice == n ? look.accent : .clear)).contentShape(Rectangle())
                }.buttonStyle(.plain).accessibilityAddTraits(choice == n ? .isSelected : [])
            }
        }.padding(4).background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(look.raised))
    }
}

/// Time connected and traffic, updated every second.
struct LiveStats: View {
    @ObservedObject var tunnel: Tunnel
    @Environment(\.look) var look
    var body: some View {
        TimelineView(.periodic(from: .now, by: 1)) { t in
            HStack(spacing: 14) {
                Text(duration(t.date))
                Label(tunnel.received.bytes, systemImage: "arrow.down")
                Label(tunnel.sent.bytes, systemImage: "arrow.up")
            }
            .labelStyle(Tight()).monospacedDigit().font(.system(size: 13)).foregroundStyle(look.muted)
        }
        .accessibilityElement(children: .combine)
    }
    private func duration(_ now: Date) -> String {
        let s = max(0, Int(now.timeIntervalSince(tunnel.since ?? now)))
        return s >= 3600 ? String(format: "%d:%02d:%02d", s / 3600, s / 60 % 60, s % 60) : String(format: "%d:%02d", s / 60, s % 60)
    }
    private struct Tight: LabelStyle {
        func makeBody(configuration: Configuration) -> some View {
            HStack(spacing: 4) { configuration.icon.font(.system(size: 10, weight: .bold)); configuration.title }
        }
    }
}

struct SheetHeader: View {
    let title: String
    @Environment(\.look) var look
    @Environment(\.dismiss) var dismiss
    var body: some View {
        HStack {
            Text(title).font(.system(size: 20, weight: .semibold)).foregroundStyle(look.text)
            Spacer()
            Button("Done") { dismiss() }.buttonStyle(.plain).font(.system(size: 14, weight: .semibold)).foregroundStyle(look.accent).keyboardShortcut(.cancelAction)
        }
    }
}

/// Choice of exit country.
struct RegionSheet: View {
    @ObservedObject var tunnel: Tunnel
    @Binding var region: String
    let changed: () -> Void
    @Environment(\.look) var look
    @Environment(\.dismiss) var dismiss
    @State private var search = ""

    private var list: [String] {
        let all = (tunnel.regions.isEmpty ? ["AT", "AU", "BE", "CA", "CH", "DE", "DK", "ES", "FI", "FR", "GB", "IE", "IN", "IT", "JP", "NL", "NO", "PL", "RO", "SE", "SG", "US"] : tunnel.regions)
        return all.filter { search.isEmpty || $0.countryName.localizedCaseInsensitiveContains(search) }.sorted { $0.countryName < $1.countryName }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            SheetHeader(title: "Exit country")
            TextField("Search", text: $search).textFieldStyle(.plain).padding(10)
                .background(RoundedRectangle(cornerRadius: 10).fill(look.raised)).foregroundStyle(look.text)
            ScrollView {
                LazyVStack(spacing: 6) {
                    if search.isEmpty { row("", "Best performance", "⚡️") }
                    ForEach(list, id: \.self) { row($0, $0.countryName, $0.flag) }
                }
            }
        }
        .padding(20).frame(width: 360, height: 520).background(look.surface)
    }

    private func row(_ code: String, _ name: String, _ icon: String) -> some View {
        Button {
            let new = code != region
            region = code
            dismiss()
            if new { changed() }
        } label: {
            HStack(spacing: 12) {
                Text(icon).font(.system(size: 20))
                Text(name).font(.system(size: 14, weight: .medium)).foregroundStyle(look.text)
                Spacer()
                if code == region { Image(systemName: "checkmark").font(.system(size: 13, weight: .bold)).foregroundStyle(look.accent) }
            }
        }
        .buttonStyle(RowButton())
        .accessibilityAddTraits(code == region ? .isSelected : [])
    }
}

/// The two choices on the main screen: which apps are covered, and sharing.
struct Choices: View {
    @ObservedObject var tunnel: Tunnel
    @Binding var sharing: Bool
    @Environment(\.look) var look
    var body: some View {
        HStack(spacing: 8) {
            Button { tunnel.wholeMac.toggle() } label: {
                Tile(icon: "macbook", title: "Whole Mac", text: tunnel.wholeMac ? "Every app" : "Browsers only", lit: tunnel.wholeMac,
                     end: tunnel.wholeMac ? "checkmark.circle.fill" : "circle")
            }
            .buttonStyle(RowButton())
            .help("On: every app goes through the VPN, and macOS asks for your password once. Off: only browsers and other apps that follow the Mac's proxy settings.")
            .accessibilityAddTraits(tunnel.wholeMac ? .isSelected : [])
            ShareRow(tunnel: tunnel, open: $sharing)
        }
    }
}

struct Tile: View {
    let icon, title, text: String
    let lit: Bool
    let end: String
    @Environment(\.look) var look
    var body: some View {
        HStack(spacing: 9) {
            Image(systemName: icon).font(.system(size: 15, weight: .semibold)).foregroundStyle(lit ? look.good : look.muted).frame(width: 22)
            VStack(alignment: .leading, spacing: 1) {
                Text(title).font(.system(size: 13.5, weight: .medium)).foregroundStyle(look.text)
                Text(text).font(.system(size: 11.5)).foregroundStyle(look.muted)
            }.lineLimit(1).fixedSize()
            Spacer(minLength: 0)
            Image(systemName: end).font(.system(size: end.hasPrefix("chevron") ? 11 : 15, weight: .semibold)).foregroundStyle(lit && end.hasPrefix("check") ? look.good : look.muted)
        }
    }
}

/// The button on the main screen that leads to sharing.
struct ShareRow: View {
    @ObservedObject var tunnel: Tunnel
    @Binding var open: Bool
    @Environment(\.look) var look
    var body: some View {
        Button { open = true } label: {
            Tile(icon: "personalhotspot", title: "iPhones", text: tunnel.share.running ? "Sharing" : tunnel.share.on ? "Waiting" : "Not sharing",
                 lit: tunnel.share.running, end: "chevron.right")
        }.buttonStyle(RowButton()).accessibilityLabel("Share with iPhones")
        #if SNAP
        .onAppear { if Snapshot.env["SNAP_SHEET"] != nil { open = true } }
        #endif
    }
}

struct ShareSheet: View {
    @ObservedObject var tunnel: Tunnel
    @Environment(\.look) var look
    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            SheetHeader(title: "Share with iPhones")
            SharePanel(tunnel: tunnel)
        }.padding(20).frame(width: 400, height: 690).background(look.surface)
    }
}

/// Everything about sharing: the switch, the code to scan and what to do.
struct SharePanel: View {
    @ObservedObject var tunnel: Tunnel
    @Environment(\.look) var look
    @State private var way = 0
    @State private var copied = ""

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Toggle(isOn: Binding(get: { tunnel.share.on }, set: { tunnel.setSharing($0) })) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(tunnel.share.running ? "Sharing is on" : "Share this VPN").font(.system(size: 15, weight: .semibold)).foregroundStyle(look.text)
                    Text(tunnel.share.why ?? (tunnel.share.on ? where_ : "iPhones, iPads and other devices near you can use it.")).font(.system(size: 12.5)).foregroundStyle(look.muted).fixedSize(horizontal: false, vertical: true)
                }.frame(maxWidth: .infinity, alignment: .leading)
            }.toggleStyle(.switch).tint(look.accent).padding(14).background(RoundedRectangle(cornerRadius: 14).fill(look.raised))

            if tunnel.share.on, !tunnel.share.ip.isEmpty {
                Tabs(choice: $way, names: tunnel.share.iphone ? [(0, "Phone giving the hotspot"), (1, "Other phones")] : [(0, "With an app"), (1, "Without an app")])
                ScrollView(showsIndicators: false) { if way == 0 { scan } else { proxy } }
            } else {
                VStack(alignment: .leading, spacing: 14) {
                    step(1, "Connect the VPN on this Mac as usual.")
                    step(2, "Turn on sharing above. A code appears here.")
                    step(3, "Scan the code with an iPhone. Its traffic then goes through this Mac's VPN.")
                    Text("It also works for the iPhone this Mac gets its internet from. Sharing pauses whenever the VPN drops, and the Mac stays awake while it is on.")
                        .font(.system(size: 12.5)).foregroundStyle(look.muted).fixedSize(horizontal: false, vertical: true)
                }.padding(.top, 6).padding(.horizontal, 4)
                Spacer(minLength: 0)
            }
        }
    }

    private var where_: String {
        tunnel.share.iphone ? "Works for the iPhone this Mac gets its internet from, and for others on its hotspot."
            : "Works for devices on the same Wi-Fi as this Mac."
    }

    private var scan: some View {
        VStack(alignment: .leading, spacing: 12) {
            step(1, "On the iPhone, install V2Box or Outline from the App Store. Both are free.")
            step(2, "Scan this code in V2Box, or copy the key and paste it into either app.")
            HStack {
                Spacer()
                QRCode(text: tunnel.share.link ?? "").frame(width: 146, height: 146).padding(12).background(RoundedRectangle(cornerRadius: 16).fill(.white)).opacity(tunnel.share.running ? 1 : 0.25)
                Spacer()
            }
            copyRow("Key", tunnel.share.link ?? "", shown: "Copy, then paste on the iPhone")
            step(3, "Turn the connection on in that app. It covers every app on the phone.")
            passwordNote
        }
    }

    private var proxy: some View {
        VStack(alignment: .leading, spacing: 12) {
            step(1, tunnel.share.iphone ? "Join the same iPhone hotspot as this Mac." : "Join the same Wi-Fi as this Mac.")
            step(2, "Open Settings > Wi-Fi, tap ⓘ next to the network, then Configure Proxy > Manual, and turn on Authentication.")
            copyRow("Server", tunnel.share.ip)
            copyRow("Port", String(tunnel.share.httpPort))
            copyRow("Username", tunnel.share.user)
            copyRow("Password", tunnel.share.password)
            Text("This covers Safari and most apps. For every app, including games, use the code on the other tab. Turn the proxy off when you stop sharing, or that phone will have no internet.")
                .font(.system(size: 12.5)).foregroundStyle(look.muted).fixedSize(horizontal: false, vertical: true)
            passwordNote
        }
    }

    private var passwordNote: some View {
        HStack(alignment: .firstTextBaseline) {
            Text("Anyone with this code can use your connection.").font(.system(size: 12)).foregroundStyle(look.muted)
            Spacer()
            Button("New password") { tunnel.send(["cmd": "newPassword"]) }.buttonStyle(.plain).font(.system(size: 12, weight: .semibold)).foregroundStyle(look.accent)
        }
    }

    private func step(_ n: Int, _ text: String) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            Text("\(n)").font(.system(size: 12, weight: .bold)).foregroundStyle(look.onAccent).frame(width: 20, height: 20).background(Circle().fill(look.accent))
            Text(text).font(.system(size: 13.5)).foregroundStyle(look.text).fixedSize(horizontal: false, vertical: true)
        }
    }

    private func copyRow(_ label: String, _ value: String, shown: String? = nil) -> some View {
        Button {
            NSPasteboard.general.clearContents()
            NSPasteboard.general.setString(value, forType: .string)
            copied = label
            DispatchQueue.main.asyncAfter(deadline: .now() + 1.4) { if copied == label { copied = "" } }
        } label: {
            HStack {
                Text(label).foregroundStyle(look.muted)
                Spacer()
                Text(shown ?? value).fontWeight(.medium).foregroundStyle(look.text)
                Image(systemName: copied == label ? "checkmark" : "doc.on.doc").foregroundStyle(copied == label ? look.good : look.muted).frame(width: 18)
            }.font(.system(size: 13))
        }.buttonStyle(RowButton()).accessibilityLabel("Copy \(label)")
    }
}

struct QRCode: View {
    let text: String
    var body: some View {
        if let image { Image(nsImage: image).interpolation(.none).resizable().accessibilityLabel("Code to scan") }
    }
    private var image: NSImage? {
        let f = CIFilter.qrCodeGenerator()
        f.message = Data(text.utf8)
        f.correctionLevel = "M"
        guard let out = f.outputImage, let cg = CIContext().createCGImage(out, from: out.extent) else { return nil }
        return NSImage(cgImage: cg, size: out.extent.size)
    }
}

/// Window settings all the apps share.
struct Shell: ViewModifier {
    @ObservedObject var tunnel: Tunnel
    let look: Look
    let width, height: CGFloat
    func body(content: Content) -> some View {
        content
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .ignoresSafeArea()
            .frame(width: width, height: height)
            .environment(\.look, look)
            .onAppear {
                AppDelegate.tunnel = tunnel
                #if SNAP
                Snapshot.run(tunnel)
                #else
                tunnel.start()
                #endif
            }
            .alert("Please check this", isPresented: Binding(get: { tunnel.notice != nil }, set: { if !$0 { tunnel.notice = nil } })) { Button("OK") {} } message: { Text(tunnel.notice ?? "") }
    }
}

/// An app's single window, and its item in the menu bar.
struct MainWindow<Content: View>: Scene {
    let title: String
    @ObservedObject var tunnel: Tunnel
    @ViewBuilder let content: () -> Content
    var body: some Scene {
        Window(title, id: "main") { content() }
            .windowStyle(.hiddenTitleBar)
            .windowResizability(.contentSize)
            .commands { CommandGroup(replacing: .newItem) {} }
        MenuBarExtra {
            BarMenu(title: title, tunnel: tunnel)
        } label: {
            Image(systemName: tunnel.state == .connected || tunnel.share.running ? "lock.shield.fill" : tunnel.state == .connecting ? "ellipsis.circle" : "shield.slash")
                .accessibilityLabel("\(title), \(tunnel.title)")
        }
    }
}

private struct BarMenu: View {
    let title: String
    @ObservedObject var tunnel: Tunnel
    @Environment(\.openWindow) private var openWindow
    var body: some View {
        if let connect = tunnel.connectNow {
            Text(tunnel.state == .connected && !tunnel.country.isEmpty ? "Connected, \(tunnel.country.countryName)" : tunnel.title)
            Button(tunnel.state == .connected ? "Disconnect" : tunnel.state == .connecting ? "Cancel" : "Connect") { tunnel.isOn ? tunnel.disconnect() : connect() }
        }
        if tunnel.connectNow != nil && tunnel.onLine == nil { Toggle("Cover every app", isOn: $tunnel.wholeMac) }
        Toggle("Share with iPhones", isOn: Binding(get: { tunnel.share.on }, set: { on in if let f = tunnel.shareFromMenu { f(on) } else { tunnel.setSharing(on) } }))
        Divider()
        Button("Open \(title)") { openWindow(id: "main"); NSApp.activate(ignoringOtherApps: true) }
        Button("Quit \(title)") { NSApp.terminate(nil) }
    }
}

/// A backdrop that takes on the colour of the connection's state.
struct Backdrop: View {
    let state: ConnectionState
    let look: Look
    var second: Color?
    var body: some View {
        let on = state == .connected
        ZStack {
            look.bg
            RadialGradient(colors: [(on ? look.good : state == .failed ? look.bad : look.accent).opacity(on ? 0.26 : state == .connecting ? 0.22 : 0.13), .clear], center: UnitPoint(x: 0.5, y: 0.16), startRadius: 0, endRadius: 420)
            if let second { RadialGradient(colors: [second.opacity(0.20), .clear], center: UnitPoint(x: 1, y: 0.02), startRadius: 0, endRadius: 360) }
            LinearGradient(colors: [.clear, .black.opacity(0.22)], startPoint: .center, endPoint: .bottom)
        }.animation(.easeInOut(duration: 0.7), value: state)
    }
}

/// A raised panel.
struct Panel: ViewModifier {
    @Environment(\.look) var look
    var padding: CGFloat = 14
    func body(content: Content) -> some View {
        content.padding(padding)
            .background(RoundedRectangle(cornerRadius: look.corner, style: .continuous).fill(look.surface))
            .overlay(RoundedRectangle(cornerRadius: look.corner, style: .continuous).strokeBorder(LinearGradient(colors: [.white.opacity(0.14), .white.opacity(0.03)], startPoint: .top, endPoint: .bottom)))
            .shadow(color: .black.opacity(0.22), radius: 18, y: 8)
    }
}
extension View { func panel(_ padding: CGFloat = 14) -> some View { modifier(Panel(padding: padding)) } }
