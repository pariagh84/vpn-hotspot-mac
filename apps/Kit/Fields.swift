import Security
import SwiftUI

/// A labelled text field.
struct Field: View {
    let label: String
    @Binding var text: String
    var hint = ""
    var secret = false
    var mono = false
    @Environment(\.look) var look
    @FocusState private var focused: Bool
    var body: some View {
        VStack(alignment: .leading, spacing: 5) {
            Text(label).font(.system(size: 12, weight: .medium)).foregroundStyle(look.muted)
            Group { if secret { SecureField(hint, text: $text) } else { TextField(hint, text: $text) } }
                .textFieldStyle(.plain).font(.system(size: 14, design: mono ? .monospaced : .default)).foregroundStyle(look.text).focused($focused)
                .padding(.horizontal, 12).frame(height: 38)
                .background(RoundedRectangle(cornerRadius: 11, style: .continuous).fill(look.raised))
                .overlay(RoundedRectangle(cornerRadius: 11, style: .continuous).strokeBorder(focused ? look.accent : .clear, lineWidth: 1.5))
                .accessibilityLabel(label)
        }
    }
}

/// Server details hold passwords, so they live in the Mac's keychain.
enum Secrets {
    private static func query(_ service: String) -> [CFString: Any] { [kSecClass: kSecClassGenericPassword, kSecAttrService: service, kSecAttrAccount: "servers"] }
    static func load<T: Decodable>(_ service: String, _ type: T.Type) -> T? {
        var q = query(service), out: CFTypeRef?
        q[kSecReturnData] = true
        guard SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess, let d = out as? Data else { return nil }
        return try? JSONDecoder().decode(type, from: d)
    }
    static func save<T: Encodable>(_ service: String, _ value: T) {
        #if SNAP
        return // pictures must not change anyone's settings
        #else
        guard let d = try? JSONEncoder().encode(value) else { return }
        let q = query(service)
        if SecItemUpdate(q as CFDictionary, [kSecValueData: d] as CFDictionary) == errSecItemNotFound {
            SecItemAdd(q.merging([kSecValueData: d]) { a, _ in a } as CFDictionary, nil)
        }
        #endif
    }
}
