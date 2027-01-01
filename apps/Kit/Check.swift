import SwiftUI

struct CheckStatus: Decodable, Equatable {
    var running = false
    var step, country, error: String?
    var ping = 0, jitter = 0, lost = 0, tries = 0
    var mbps = 0.0
    var sites: [TestResult]?
}

/// The second line of choices on every main screen.
struct Tools: View {
    @ObservedObject var tunnel: Tunnel
    var options: Binding<Bool>?
    var about = "Protocol, CDN"
    @State private var checking = false
    @Environment(\.look) var look
    var body: some View {
        HStack(spacing: 8) {
            if let options {
                Button { options.wrappedValue = true } label: { Tile(icon: "slider.horizontal.3", title: "More options", text: about, lit: false, end: "chevron.right") }.buttonStyle(RowButton())
            }
            Button { checking = true } label: {
                Tile(icon: "gauge.with.needle", title: "Connection test", text: result, lit: tunnel.check?.running == false && tunnel.check?.error == nil, end: "chevron.right")
            }.buttonStyle(RowButton())
        }
        .sheet(isPresented: $checking) { CheckSheet(tunnel: tunnel).environment(\.look, look) }
        #if SNAP
        .onAppear { if Snapshot.env["SNAP_OPTIONS"] != nil { options?.wrappedValue = true }; if Snapshot.env["SNAP_CHECK"] != nil { checking = true } }
        #endif
    }
    private var result: String {
        guard let c = tunnel.check, !c.running, c.error == nil else { return "Ping and speed" }
        return "\(c.ping) ms, \(c.mbps.speed) Mbps"
    }
}

extension Double { var speed: String { self >= 10 ? String(format: "%.0f", self) : String(format: "%.1f", self) } }

struct CheckSheet: View {
    @ObservedObject var tunnel: Tunnel
    @Environment(\.look) var look
    private var c: CheckStatus { tunnel.check ?? CheckStatus() }
    private var failed: Bool { c.error != nil }

    var body: some View {
        VStack(spacing: 18) {
            SheetHeader(title: "Connection test")
            Dial(value: c.mbps, running: c.running).frame(height: 196)
            Text(line).font(.system(size: 13)).foregroundStyle(failed ? look.bad : look.muted).multilineTextAlignment(.center).frame(minHeight: 34, alignment: .top)
            HStack(spacing: 8) {
                number("Ping", c.ping > 0 ? "\(c.ping)" : "–", "ms", c.ping == 0 ? look.text : c.ping < 200 ? look.good : c.ping < 500 ? look.accent : look.bad)
                number("Varies by", c.ping > 0 ? "\(c.jitter)" : "–", "ms", look.text)
                number("Lost", c.tries > 0 ? "\(c.lost)/\(c.tries)" : "–", "", c.lost > 0 ? look.bad : look.text)
            }
            VStack(spacing: 0) {
                ForEach(c.sites ?? ["Telegram", "YouTube", "Instagram", "WhatsApp", "X"].map { TestResult(name: $0) }) { s in
                    HStack(spacing: 10) {
                        Image(systemName: c.sites == nil ? "circle.dotted" : s.ok ? "checkmark.circle.fill" : "xmark.circle.fill").foregroundStyle(c.sites == nil ? look.muted : s.ok ? look.good : look.bad)
                        Text(s.name).foregroundStyle(look.text)
                        Spacer()
                        Text(c.sites == nil ? "" : s.ok ? "Opens, \(s.took ?? 0) ms" : "Does not open").font(.system(size: 12)).monospacedDigit().foregroundStyle(look.muted)
                    }.font(.system(size: 13.5)).frame(height: 32)
                }
            }.padding(.horizontal, 14).padding(.vertical, 6).background(RoundedRectangle(cornerRadius: 14, style: .continuous).fill(look.raised))
            Spacer(minLength: 0)
            Button(c.running ? "Stop" : tunnel.check == nil ? "Start" : "Test again") {
                if c.running { tunnel.send(["cmd": "stopTest"]); tunnel.check = nil } else { tunnel.send(["cmd": "check"]) }
            }.buttonStyle(MainButton(filled: !c.running)).keyboardShortcut(.defaultAction)
        }
        .padding(20).frame(width: 400, height: 720).background(look.surface)
        .onDisappear { if c.running { tunnel.send(["cmd": "stopTest"]); tunnel.check = nil } }
    }

    private var line: String {
        if let e = c.error { return e }
        if c.running { return (c.step ?? "Testing") + "…" }
        let through = tunnel.state == .connected ? "Tests the VPN." : "Not connected, so this tests the connection your Mac has now."
        guard tunnel.check != nil else { return through + " Loads up to 10 MB." }
        return (c.country ?? "").isEmpty ? through : "Sites see you in \((c.country ?? "").countryName)."
    }
    private func number(_ title: String, _ value: String, _ unit: String, _ color: Color) -> some View {
        VStack(spacing: 3) {
            HStack(alignment: .firstTextBaseline, spacing: 3) {
                Text(value).font(.system(size: 20, weight: .semibold)).monospacedDigit().foregroundStyle(color)
                if !unit.isEmpty { Text(unit).font(.system(size: 11)).foregroundStyle(look.muted) }
            }
            Text(title).font(.system(size: 11.5)).foregroundStyle(look.muted)
        }.frame(maxWidth: .infinity).padding(.vertical, 10).background(RoundedRectangle(cornerRadius: 14, style: .continuous).fill(look.raised)).accessibilityElement(children: .combine)
    }
}

/// The speed on a dial whose steps grow: 1, 5, 10, 50, 100 and more.
private struct Dial: View {
    let value: Double
    let running: Bool
    @Environment(\.look) var look
    private static let marks: [Double] = [0, 1, 5, 10, 50, 100, 500]
    private var part: Double {
        for i in 1..<Self.marks.count where value < Self.marks[i] { return (Double(i - 1) + (value - Self.marks[i - 1]) / (Self.marks[i] - Self.marks[i - 1])) / Double(Self.marks.count - 1) }
        return 1
    }
    var body: some View {
        ZStack {
            Circle().trim(from: 0, to: 0.75).stroke(look.raised, style: StrokeStyle(lineWidth: 14, lineCap: .round)).rotationEffect(.degrees(135))
            Circle().trim(from: 0, to: value > 0 ? max(0.01, 0.75 * part) : 0)
                .stroke(AngularGradient(colors: [look.accent, look.good], center: .center, startAngle: .degrees(0), endAngle: .degrees(270)), style: StrokeStyle(lineWidth: 14, lineCap: .round))
                .rotationEffect(.degrees(135)).animation(.easeOut(duration: 0.3), value: part)
            VStack(spacing: 2) {
                Text(value > 0 ? value.speed : "–").font(.system(size: 46, weight: .semibold, design: .rounded)).monospacedDigit().foregroundStyle(look.text)
                Text("Mbps download").font(.system(size: 12)).foregroundStyle(look.muted)
            }
        }.padding(7).accessibilityElement(children: .ignore).accessibilityLabel(value > 0 ? "\(value.speed) megabits per second" : "No speed yet")
    }
}
