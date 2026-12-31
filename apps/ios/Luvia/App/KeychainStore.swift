import Foundation
import LuviaCore
import Security

/// Stores per-rule access keys in the app's default Keychain access group.
/// Intentionally omits `kSecAttrAccessGroup` so free Apple ID sideloading tools
/// can re-sign without entitlement mismatches.
final class KeychainSecretStore: EnvironmentProvider, @unchecked Sendable {
    private static let service = "app.luvia.ios.secrets"

    private let lock = NSLock()
    private var cache: [String: String] = [:]
    private let processEnv: any EnvironmentProvider
    private let bundledSecrets: [String: String]

    init(
        processEnv: any EnvironmentProvider = ProcessEnvironmentProvider(),
        bundledSecrets: [String: String] = [:]
    ) {
        self.processEnv = processEnv
        self.bundledSecrets = bundledSecrets
    }

    func value(for key: String) -> String? {
        if let envValue = processEnv.value(for: key)?
            .trimmingCharacters(in: .whitespacesAndNewlines),
           !envValue.isEmpty
        {
            return envValue
        }
        if let keychainValue = readKeychain(for: key) {
            return keychainValue
        }
        if let seeded = bundledSecrets[key]?
            .trimmingCharacters(in: .whitespacesAndNewlines),
           !seeded.isEmpty
        {
            return seeded
        }
        return nil
    }

    func readKeychain(for key: String) -> String? {
        lock.lock()
        if let cached = cache[key] {
            lock.unlock()
            return cached.isEmpty ? nil : cached
        }
        lock.unlock()

        let query: [CFString: Any] = [
            kSecClass: kSecClassGenericPassword,
            kSecAttrService: Self.service,
            kSecAttrAccount: key,
            kSecReturnData: true,
            kSecMatchLimit: kSecMatchLimitOne,
        ]
        var result: AnyObject?
        let status = SecItemCopyMatching(query as CFDictionary, &result)
        guard status == errSecSuccess,
              let data = result as? Data,
              let value = String(data: data, encoding: .utf8)
        else {
            lock.lock()
            cache[key] = ""
            lock.unlock()
            return nil
        }
        let trimmed = value.trimmingCharacters(in: .whitespacesAndNewlines)
        lock.lock()
        cache[key] = trimmed
        lock.unlock()
        return trimmed.isEmpty ? nil : trimmed
    }

    @discardableResult
    func set(_ value: String, for key: String) -> Bool {
        let trimmed = value.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.isEmpty {
            return delete(for: key)
        }
        let data = Data(trimmed.utf8)
        let lookup: [CFString: Any] = [
            kSecClass: kSecClassGenericPassword,
            kSecAttrService: Self.service,
            kSecAttrAccount: key,
        ]
        let update: [CFString: Any] = [
            kSecValueData: data,
            kSecAttrAccessible: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly,
        ]
        var status = SecItemUpdate(lookup as CFDictionary, update as CFDictionary)
        if status == errSecItemNotFound {
            var create = lookup
            create[kSecValueData] = data
            create[kSecAttrAccessible] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
            status = SecItemAdd(create as CFDictionary, nil)
        }
        if status == errSecSuccess {
            lock.lock()
            cache[key] = trimmed
            lock.unlock()
            return true
        }
        return false
    }

    @discardableResult
    func delete(for key: String) -> Bool {
        let lookup: [CFString: Any] = [
            kSecClass: kSecClassGenericPassword,
            kSecAttrService: Self.service,
            kSecAttrAccount: key,
        ]
        let status = SecItemDelete(lookup as CFDictionary)
        if status == errSecSuccess || status == errSecItemNotFound {
            lock.lock()
            cache[key] = ""
            lock.unlock()
            return true
        }
        return false
    }

    func hasValue(for key: String) -> Bool {
        value(for: key) != nil
    }
}
