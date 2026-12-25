import Foundation
import os
import Security

/// The snapshot, in a keychain group that only the app and its widgets can read. The session token stays in the
/// app's own group. Readable after the first unlock, because the system draws widgets while the phone is locked.
enum WidgetStore {
    private static let log = Logger(subsystem: "ch.orellbuehler.kept", category: "widgets")

    /// Nil when there is none, or none this version can read.
    static func read() -> WidgetSnapshot? {
        guard var request = query() else { return nil }
        request[kSecReturnData as String] = true
        request[kSecMatchLimit as String] = kSecMatchLimitOne
        var item: CFTypeRef?
        let status = SecItemCopyMatching(request as CFDictionary, &item)
        guard status == errSecSuccess, let data = item as? Data else {
            if status != errSecItemNotFound { report("read", status) }
            return nil
        }
        do {
            return try JSONDecoder().decode(WidgetSnapshot.self, from: data)
        } catch {
            log.error("The snapshot is from another version of the app.")
            return nil
        }
    }

    static func write(_ snapshot: WidgetSnapshot) -> Bool {
        guard let request = query(), let data = try? JSONEncoder().encode(snapshot) else { return false }
        let values: [String: Any] = [
            kSecValueData as String: data,
            kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly,
        ]
        var status = SecItemUpdate(request as CFDictionary, values as CFDictionary)
        if status == errSecItemNotFound {
            let item = request.merging(values) { _, new in new }
            status = SecItemAdd(item as CFDictionary, nil)
        }
        if status != errSecSuccess { report("write", status) }
        return status == errSecSuccess
    }

    /// True when there was one.
    static func remove() -> Bool {
        guard let request = query() else { return false }
        let status = SecItemDelete(request as CFDictionary)
        if status != errSecSuccess, status != errSecItemNotFound { report("remove", status) }
        return status == errSecSuccess
    }

    private static func query() -> [String: Any]? {
        guard let group = Bundle.main.object(forInfoDictionaryKey: "KeptWidgetKeychainGroup") as? String else { return nil }
        return [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: "ch.orellbuehler.kept.widgets",
            kSecAttrAccount as String: "snapshot",
            kSecAttrAccessGroup as String: group,
        ]
    }

    private static func report(_ what: String, _ status: OSStatus) {
        // Builds that are not signed (simulator, CI) have no keychain group.
        guard status != errSecMissingEntitlement else { return }
        log.error("Could not \(what, privacy: .public) the snapshot: \(status, privacy: .public)")
    }
}
