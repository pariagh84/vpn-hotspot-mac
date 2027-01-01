import AppKit
import SwiftUI

/// How one app differs from the others.
struct AppInfo {
    let name: String            // also the settings folder
    let port: Int               // first of two local ports, different for every app
    var arguments: [String] = []

    static func helper(_ name: String) -> String { Bundle.main.bundlePath + "/Contents/Helpers/" + name }
    static func resource(_ name: String) -> String { Bundle.main.bundlePath + "/Contents/Resources/" + name }
}

enum ConnectionState: String { case off, connecting, connected, failed }

/// What may be shown about a file from another app.
struct FileStatus: Decodable, Equatable {
    var path = "", app = "", kind = ""
    var note: String?, error: String?
    var expires: Int64?
}

struct ShareStatus: Decodable, Equatable {
    var on = false, running = false
    var why: String?, link: String?
    var iphone = false, hosting = false
    var ip = "", httpPort = 0, ssPort = 0, user = "", password = ""
}

/// Talks to vpn-engine, which does the networking in a process of its own.
@MainActor final class Tunnel: ObservableObject {
    @Published var state = ConnectionState.off
    @Published var detail = ""
    @Published var country = ""
    @Published var ping = 0
    @Published var regions: [String] = []
    @Published var sent: Int64 = 0
    @Published var received: Int64 = 0
    @Published var share = ShareStatus() { didSet { if share.running != oldValue.running { stayAwake(share.running) } } }
    @Published var since: Date?
    @Published var notice: String?
    @Published var progress = ""      // what it is doing while it connects
    @Published var test: TestStatus?
    @Published var check: CheckStatus?

    let info: AppInfo
    /// What the menu bar item does; each app sets it.
    var connectNow: (() -> Void)?
    var onFile: ((FileStatus) -> Void)?
    /// For an app whose screens are a page: every line of the engine, and sharing from the menu.
    var onLine: ((String) -> Void)?
    var shareFromMenu: ((Bool) -> Void)?
    private var process: Process?
    private var input: FileHandle?
    private var pending = Data()
    private var awake: NSObjectProtocol?

    /// Phones lose the connection when the Mac sleeps, so it stays awake while sharing.
    private func stayAwake(_ on: Bool) {
        if let awake { ProcessInfo.processInfo.endActivity(awake) }
        awake = on ? ProcessInfo.processInfo.beginActivity(options: .idleSystemSleepDisabled, reason: "Sharing the VPN with phones") : nil
    }

    init(_ info: AppInfo) {
        self.info = info
        regions = UserDefaults.standard.stringArray(forKey: "regions") ?? []
    }

    var isOn: Bool { state == .connecting || state == .connected }
    /// For the original Azadi views and anything else that needs plain words.
    var title: String {
        switch state {
        case .off: return "Not connected"
        case .connecting: return detail.isEmpty ? "Connecting" : detail
        case .connected: return "Connected"
        case .failed: return "Could not connect"
        }
    }

    func send(_ command: [String: Any]) {
        start()
        guard let input, var data = try? JSONSerialization.data(withJSONObject: command) else { return }
        data.append(10)
        try? input.write(contentsOf: data)
    }

    /// Covers every app, not only those that follow the Mac's proxy settings.
    @Published var wholeMac = UserDefaults.standard.object(forKey: "wholeMac") as? Bool ?? true {
        didSet {
            #if !SNAP
            UserDefaults.standard.set(wholeMac, forKey: "wholeMac")
            #endif
            if isOn, let last { connect(last) }
        }
    }
    private var last: [String: Any]?

    func connect(_ command: [String: Any]) {
        detail = ""
        state = .connecting
        last = command
        send(command.merging(["cmd": "connect", "full": wholeMac]) { a, _ in a })
    }

    func disconnect() { send(["cmd": "disconnect"]) }

    func setSharing(_ on: Bool) {
        UserDefaults.standard.set(on, forKey: "share")
        send(["cmd": "share", "on": on, "name": "Mac VPN"])
    }

    /// Starts the engine, which also undoes anything a crash left behind.
    func start() {
        #if SNAP
        if Snapshot.env["SNAP_LIVE"] != nil || Snapshot.env["SNAP_ADD"] != nil { launch() }
        #else
        launch()
        #endif
    }

    private func launch() {
        guard process == nil else { return }
        let p = Process(), toEngine = Pipe(), fromEngine = Pipe()
        let dir = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0].appendingPathComponent(info.name).path
        p.executableURL = URL(fileURLWithPath: AppInfo.helper("vpn-engine"))
        p.arguments = ["-name", info.name, "-dir", dir, "-port", String(info.port)] + info.arguments
        #if SNAP
        p.arguments = ["-dir", Snapshot.env["SNAP_LIVE"] ?? dir, "-port", "21900", "-keep-system-proxy"] + info.arguments
        #endif
        p.standardInput = toEngine
        p.standardOutput = fromEngine
        p.standardError = FileHandle.nullDevice
        fromEngine.fileHandleForReading.readabilityHandler = { [weak self] h in
            let data = h.availableData
            if data.isEmpty { h.readabilityHandler = nil; return }
            Task { @MainActor in self?.receive(data) }
        }
        p.terminationHandler = { [weak self] _ in
            Task { @MainActor in
                guard let self, self.process === p else { return }
                self.process = nil
                self.input = nil
                self.share.running = false
                if self.isOn { self.state = .failed; self.detail = "The connection stopped unexpectedly. Try again." }
            }
        }
        do { try p.run() } catch {
            state = .failed
            detail = "The app is damaged. Install it again."
            return
        }
        process = p
        input = toEngine.fileHandleForWriting
        if UserDefaults.standard.bool(forKey: "share") { setSharing(true) }
    }

    /// Ends the engine and waits until it has put the Mac's settings back.
    func quit() {
        guard let p = process else { return }
        process = nil
        try? input?.close()
        let limit = Date().addingTimeInterval(6)
        while p.isRunning && Date() < limit { usleep(30_000) }
        if p.isRunning { p.terminate() }
    }

    private struct Event: Decodable {
        let event: String
        var state, detail, country: String?
        var ms: Int?
        var regions: [String]?
        var up, down: Int64?
        var share: ShareStatus?
        var file: FileStatus?
        var test: TestStatus?
        var check: CheckStatus?
    }

    private func receive(_ data: Data) {
        pending.append(data)
        while let end = pending.firstIndex(of: 10) {
            let line = Data(pending[pending.startIndex..<end])
            pending = Data(pending[pending.index(after: end)...])
            if let onLine, let text = String(data: line, encoding: .utf8) { onLine(text) }
            guard let e = try? JSONDecoder().decode(Event.self, from: line) else { continue }
            switch e.event {
            case "state":
                let new = ConnectionState(rawValue: e.state ?? "") ?? .off
                withAnimation(.easeInOut(duration: 0.35)) { state = new; detail = (e.detail ?? "").sentence }
                if new != .connecting || detail != "Covering every app" { progress = "" }
                if new == .connected { since = since ?? Date() }
                if new == .off || new == .failed { since = nil; country = ""; sent = 0; received = 0 }
            case "country":
                withAnimation(.easeInOut(duration: 0.35)) { country = e.country ?? ""; ping = e.ms ?? 0 }
            case "regions":
                regions = e.regions ?? []
                UserDefaults.standard.set(regions, forKey: "regions")
            case "traffic": sent = e.up ?? 0; received = e.down ?? 0
            case "share": withAnimation(.easeInOut(duration: 0.3)) { share = e.share ?? ShareStatus() }
            case "file": if let f = e.file { onFile?(f) }
            case "progress": progress = e.detail ?? ""
            case "test": test = e.test
            case "check": withAnimation(.easeOut(duration: 0.25)) { check = e.check }
            case "notice": notice = e.detail
            default: break
            }
        }
    }
}

extension String {
    /// Errors from the engine start in lower case.
    var sentence: String { prefix(1).uppercased() + dropFirst() }
    var flag: String {
        guard count == 2 else { return "🌐" }
        return String(String.UnicodeScalarView(uppercased().unicodeScalars.compactMap { Unicode.Scalar(127_397 + $0.value) }))
    }
    var countryName: String { Locale(identifier: "en_US").localizedString(forRegionCode: self) ?? self }
}

extension Int64 {
    private static let format: ByteCountFormatter = {
        let f = ByteCountFormatter()
        f.countStyle = .binary
        f.allowsNonnumericFormatting = false
        return f
    }()
    var bytes: String { Self.format.string(fromByteCount: self) }
}

/// Ends the engine before the app goes, so the Mac's settings are always put back.
final class AppDelegate: NSObject, NSApplicationDelegate {
    static var tunnel: Tunnel?
    /// Closing the window keeps a live connection or sharing going in the menu bar.
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
        MainActor.assumeIsolated { !(Self.tunnel.map { $0.isOn || $0.share.on } ?? false) }
    }
    func applicationWillTerminate(_ notification: Notification) { MainActor.assumeIsolated { Self.tunnel?.quit() } }
}
