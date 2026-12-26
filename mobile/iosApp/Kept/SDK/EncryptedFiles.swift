import CryptoKit
import Foundation
import os
import shared

/// The copies of loaded pages, and the payments waiting for the server: one file each, encrypted with a key that only
/// this device's keychain holds. Readable after the first unlock, like the session token, so that the background
/// refresh can replace them.
final class EncryptedFiles: SecretFiles, @unchecked Sendable {
    private static let log = Logger(subsystem: "ch.orellbuehler.kept", category: "copies")
    private let directory: URL
    private let keys: any KeyValueStore
    private let keyName: String
    private let lock = NSLock()
    private var loadedKey: SymmetricKey?

    init(
        directory: URL = URL.applicationSupportDirectory.appending(path: "copies", directoryHint: .isDirectory),
        keys: any KeyValueStore = KeychainStore(),
        keyName: String = "copies.key"
    ) {
        self.directory = directory
        self.keys = keys
        self.keyName = keyName
    }

    /// What the server does not have yet. Apart from the copies, which go with every session.
    static func waiting() -> EncryptedFiles {
        EncryptedFiles(
            directory: URL.applicationSupportDirectory.appending(path: "waiting", directoryHint: .isDirectory),
            keyName: "waiting.key"
        )
    }

    func read(name: String) -> String? {
        lock.withLock {
            guard let data = try? Data(contentsOf: file(name)), let key = storedKey() else { return nil }
            do {
                let box = try AES.GCM.SealedBox(combined: data)
                let plain = try AES.GCM.open(box, using: key, authenticating: Data(name.utf8))
                return String(decoding: plain, as: UTF8.self)
            } catch {
                Self.log.error("A copy could not be decrypted and was removed.")
                try? FileManager.default.removeItem(at: file(name))
                return nil
            }
        }
    }

    func write(name: String, text: String) -> Bool {
        lock.withLock {
            guard let key = storedKey() ?? newKey() else {
                Self.log.error("There is no key to encrypt a copy with.")
                return false
            }
            do {
                try prepareDirectory()
                let box = try AES.GCM.seal(Data(text.utf8), using: key, authenticating: Data(name.utf8))
                guard let data = box.combined else { return false }
                try data.write(to: file(name), options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
                return true
            } catch {
                Self.log.error("A copy could not be written.")
                return false
            }
        }
    }

    func remove(name: String) {
        lock.withLock {
            _ = try? FileManager.default.removeItem(at: file(name))
        }
    }

    func clear() {
        lock.withLock {
            loadedKey = nil
            keys.set(key: keyName, value: nil)
            guard FileManager.default.fileExists(atPath: directory.path) else { return }
            do {
                try FileManager.default.removeItem(at: directory)
            } catch {
                Self.log.error("The copies could not be removed; without their key they are unreadable.")
            }
        }
    }

    private func file(_ name: String) -> URL {
        directory.appending(path: name, directoryHint: .notDirectory)
    }

    private func prepareDirectory() throws {
        guard !FileManager.default.fileExists(atPath: directory.path) else { return }
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        var folder = directory
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try folder.setResourceValues(values)
    }

    private func storedKey() -> SymmetricKey? {
        if let loadedKey { return loadedKey }
        guard let text = keys.get(key: keyName), let data = Data(base64Encoded: text) else { return nil }
        loadedKey = SymmetricKey(data: data)
        return loadedKey
    }

    /// Nil when the keychain does not take it: files written with a key that is gone at the next start help nobody.
    private func newKey() -> SymmetricKey? {
        let key = SymmetricKey(size: .bits256)
        let text = key.withUnsafeBytes { Data($0) }.base64EncodedString()
        keys.set(key: keyName, value: text)
        guard keys.get(key: keyName) == text else { return nil }
        loadedKey = key
        return key
    }
}
