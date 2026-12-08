import CityRaceAPI
import Foundation
import Security

/// Keeps the session in the keychain: it survives relaunches, never leaves this device, and can be
/// read after the first unlock so background sync can use it.
struct KeychainTokenStore: TokenStore {
    struct Failure: Error {
        let status: OSStatus
    }

    private var query: [String: Any] {
        [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: "app.cityrace.session",
            kSecAttrAccount as String: "tokens",
        ]
    }

    func load() async throws -> AuthTokens? {
        var query = query
        query[kSecReturnData as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitOne
        var item: CFTypeRef?
        guard SecItemCopyMatching(query as CFDictionary, &item) == errSecSuccess, let data = item as? Data else {
            return nil
        }
        // A session written by an older build that no longer decodes is the same as no session.
        return try? CityRaceJSON.decoder().decode(AuthTokens.self, from: data)
    }

    func save(_ tokens: AuthTokens?) async throws {
        SecItemDelete(query as CFDictionary)
        guard let tokens else { return }
        var item = query
        item[kSecValueData as String] = try CityRaceJSON.encoder().encode(tokens)
        item[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        let status = SecItemAdd(item as CFDictionary, nil)
        guard status == errSecSuccess else { throw Failure(status: status) }
    }
}
