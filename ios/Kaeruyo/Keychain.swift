import Foundation
import KaeruyoCore
import Security

/// 端末IDと秘密の値をキーチェーンに置く。この端末から出さず、別の端末のバックアップへ移さない
enum Keychain {
    private static var query: [String: Any] { [
        kSecClass as String: kSecClassGenericPassword,
        kSecAttrService as String: "work.okamyuji.kaeruyo",
        kSecAttrAccount as String: "device",
    ] }

    static func load() -> Credentials? {
        var q = query
        q[kSecReturnData as String] = true
        var out: CFTypeRef?
        guard SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess, let data = out as? Data else { return nil }
        return try? JSONDecoder().decode(Credentials.self, from: data)
    }

    static func save(_ credentials: Credentials) throws {
        delete()
        var q = query
        q[kSecValueData as String] = try JSONEncoder().encode(credentials)
        q[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        let status = SecItemAdd(q as CFDictionary, nil)
        guard status == errSecSuccess else {
            throw NSError(domain: NSOSStatusErrorDomain, code: Int(status))
        }
    }

    static func delete() {
        SecItemDelete(query as CFDictionary)
    }
}
