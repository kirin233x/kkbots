import Foundation
import Link
import Security

/// 绑定信息存在钥匙串里，只在这台手机上，不进备份。
final class SafeVault: NSObject, LinkVaultProtocol {
    private let query: [CFString: Any] = [kSecClass: kSecClassGenericPassword, kSecAttrService: "com.kirin233x.kkbots", kSecAttrAccount: "bond"]

    func load() -> String {
        var q = query, out: CFTypeRef?
        q[kSecReturnData] = true
        guard SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess, let d = out as? Data else { return "" }
        return String(decoding: d, as: UTF8.self)
    }

    func save(_ text: String?) throws {
        SecItemDelete(query as CFDictionary)
        guard let text, !text.isEmpty else { return }
        var q = query
        q[kSecValueData] = Data(text.utf8)
        q[kSecAttrAccessible] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        let s = SecItemAdd(q as CFDictionary, nil)
        if s != errSecSuccess { throw NSError(domain: NSOSStatusErrorDomain, code: Int(s)) }
    }
}
