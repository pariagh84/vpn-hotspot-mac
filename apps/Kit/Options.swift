import SwiftUI

/// One address or site that was tested.
struct TestResult: Decodable, Equatable, Identifiable {
    var name = "", ok = false
    var ping, took: Int?
    var why: String?
    var id: String { name }
}

struct TestStatus: Decodable, Equatable {
    var kind = "", running = false
    var total = 0, done = 0, ok = 0
    var results: [TestResult]?
    var error: String?
}

/// A titled group in a sheet.
struct OptionGroup<Content: View>: View {
    let title: String
    var note = ""
    @ViewBuilder var content: Content
    @Environment(\.look) var look
    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            VStack(alignment: .leading, spacing: 3) {
                Text(title).font(.system(size: 14, weight: .semibold)).foregroundStyle(look.text)
                if !note.isEmpty { Text(note).font(.system(size: 12)).foregroundStyle(look.muted).fixedSize(horizontal: false, vertical: true) }
            }
            content
        }.frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// One of several choices, with a line that explains it.
struct ChoiceRow: View {
    let title, note: String
    let picked: Bool
    let pick: () -> Void
    @Environment(\.look) var look
    var body: some View {
        Button(action: pick) {
            HStack(spacing: 12) {
                Image(systemName: picked ? "largecircle.fill.circle" : "circle").font(.system(size: 16)).foregroundStyle(picked ? look.accent : look.muted)
                VStack(alignment: .leading, spacing: 1) {
                    Text(title).font(.system(size: 13.5, weight: .medium)).foregroundStyle(look.text)
                    Text(note).font(.system(size: 11.5)).foregroundStyle(look.muted).fixedSize(horizontal: false, vertical: true)
                }.multilineTextAlignment(.leading)
                Spacer(minLength: 0)
            }
        }.buttonStyle(RowButton()).accessibilityAddTraits(picked ? .isSelected : [])
    }
}

struct SwitchRow: View {
    let title, note: String
    @Binding var on: Bool
    @Environment(\.look) var look
    var body: some View {
        Toggle(isOn: $on) {
            VStack(alignment: .leading, spacing: 1) {
                Text(title).font(.system(size: 13.5, weight: .medium)).foregroundStyle(look.text)
                Text(note).font(.system(size: 11.5)).foregroundStyle(look.muted).fixedSize(horizontal: false, vertical: true)
            }.frame(maxWidth: .infinity, alignment: .leading)
        }.toggleStyle(.switch).tint(look.accent).padding(.horizontal, 12).padding(.vertical, 10)
            .background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(look.raised))
    }
}

struct SmallButton: ButtonStyle {
    var strong = false
    @Environment(\.look) var look
    @Environment(\.isEnabled) var enabled
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.font(.system(size: 12.5, weight: .semibold)).foregroundStyle(strong ? look.onAccent : look.accent)
            .padding(.horizontal, 12).frame(height: 30)
            .background(Capsule().fill(strong ? look.accent : look.accent.opacity(0.14)))
            .opacity(!enabled ? 0.4 : configuration.isPressed ? 0.7 : 1).contentShape(Capsule())
    }
}

/// A number with buttons to change it.
struct NumberRow: View {
    let title, note: String
    @Binding var value: Int
    let range: ClosedRange<Int>
    var step = 1
    var unit = ""
    @Environment(\.look) var look
    var body: some View {
        HStack(spacing: 10) {
            VStack(alignment: .leading, spacing: 1) {
                Text(title).font(.system(size: 13.5, weight: .medium)).foregroundStyle(look.text)
                Text(note).font(.system(size: 11.5)).foregroundStyle(look.muted)
            }
            Spacer()
            Text("\(value)\(unit)").font(.system(size: 14, weight: .semibold)).monospacedDigit().foregroundStyle(look.text)
            Stepper(title, value: $value, in: range, step: step).labelsHidden()
        }.padding(.horizontal, 12).padding(.vertical, 10)
            .background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(look.raised))
    }
}

/// How a test is going, and what it found.
struct TestView: View {
    let test: TestStatus
    let what: String                       // "addresses", "sites"
    var picked = ""
    var pick: ((String) -> Void)?
    @Environment(\.look) var look
    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if let e = test.error {
                Label(e, systemImage: "exclamationmark.triangle.fill").font(.system(size: 12.5)).foregroundStyle(look.bad)
            } else {
                HStack {
                    Text(test.running ? "Testing \(test.done) of \(test.total)" : test.ok == 0 ? "None of \(test.done) \(what) work here" : "\(test.ok) of \(test.done) \(what) work")
                        .font(.system(size: 12.5, weight: .semibold)).monospacedDigit().foregroundStyle(test.ok > 0 ? look.good : test.running ? look.muted : look.bad)
                    Spacer()
                }
                if test.running { ProgressView(value: Double(test.done), total: Double(max(test.total, 1))).tint(look.accent) }
                ForEach((test.results ?? []).prefix(pick == nil ? 8 : 24)) { row($0) }
            }
        }
        .padding(12).background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(look.raised))
    }
    @ViewBuilder private func row(_ r: TestResult) -> some View {
        let line = HStack(spacing: 8) {
            Image(systemName: r.ok ? "checkmark.circle.fill" : "xmark.circle").font(.system(size: 12)).foregroundStyle(r.ok ? look.good : look.muted)
            Text(r.name).font(.system(size: 12.5, design: .monospaced)).foregroundStyle(look.text).lineLimit(1).truncationMode(.middle)
            Spacer()
            Text(r.ok ? "\(r.took ?? 0) ms" : (r.why ?? "")).font(.system(size: 11.5)).monospacedDigit().foregroundStyle(look.muted)
            if pick != nil { Text(r.name == picked ? "In use" : "Use").font(.system(size: 12, weight: .semibold)).foregroundStyle(r.name == picked ? look.good : look.accent).frame(width: 42, alignment: .trailing) }
        }.contentShape(Rectangle())
        if let pick { Button { pick(r.name) } label: { line }.buttonStyle(.plain).padding(.vertical, 2) } else { line }
    }
}

extension String {
    /// The pieces of a pasted list.
    var pieces: [String] { split { $0.isWhitespace || ",;،".contains($0) }.map(String.init) }
}
