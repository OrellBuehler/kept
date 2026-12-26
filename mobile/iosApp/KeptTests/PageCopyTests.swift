import Foundation
@testable import Kept
import XCTest

final class PageCopyTests: XCTestCase {
    private var directory = URL(fileURLWithPath: NSTemporaryDirectory())
    /// Stands in for the keychain, which a test run without a signature does not have.
    private let keys = DefaultsStore()

    override func setUp() {
        super.setUp()
        directory = URL.temporaryDirectory.appending(path: UUID().uuidString, directoryHint: .isDirectory)
    }

    override func tearDown() {
        EncryptedFiles(directory: directory, keys: keys).clear()
        super.tearDown()
    }

    private func onlyFile() throws -> URL {
        let files = try FileManager.default.contentsOfDirectory(at: directory, includingPropertiesForKeys: nil)
        XCTAssertEqual(files.count, 1)
        return try XCTUnwrap(files.first)
    }

    func testRoundTrip() throws {
        let files = EncryptedFiles(directory: directory, keys: keys)
        XCTAssertNil(files.read(name: "a"))
        XCTAssertTrue(files.write(name: "a", text: "Example Café"))
        XCTAssertEqual(files.read(name: "a"), "Example Café")
        // The next start of the app.
        XCTAssertEqual(EncryptedFiles(directory: directory, keys: keys).read(name: "a"), "Example Café")
        XCTAssertNil(try Data(contentsOf: onlyFile()).range(of: Data("Example".utf8)))
        XCTAssertTrue(try directory.resourceValues(forKeys: [.isExcludedFromBackupKey]).isExcludedFromBackup ?? false)
        files.remove(name: "a")
        XCTAssertNil(files.read(name: "a"))
    }

    func testChangedOrSwappedFilesAreRemoved() throws {
        let files = EncryptedFiles(directory: directory, keys: keys)
        XCTAssertTrue(files.write(name: "a", text: "one"))
        let file = try onlyFile()
        try FileManager.default.copyItem(at: file, to: directory.appending(path: "b"))
        XCTAssertNil(files.read(name: "b"))
        var data = try Data(contentsOf: file)
        data[data.count - 1] ^= 1
        try data.write(to: file)
        XCTAssertNil(files.read(name: "a"))
        XCTAssertFalse(FileManager.default.fileExists(atPath: file.path))
    }

    /// The copies go with every session, what waits for the server does not.
    func testClearLeavesAnotherStoreAlone() {
        let copies = EncryptedFiles(directory: directory.appending(path: "copies"), keys: keys, keyName: "test-copies.key")
        let waiting = EncryptedFiles(directory: directory.appending(path: "waiting"), keys: keys, keyName: "test-waiting.key")
        XCTAssertTrue(copies.write(name: "a", text: "one"))
        XCTAssertTrue(waiting.write(name: "a", text: "two"))
        copies.clear()
        XCTAssertNil(copies.read(name: "a"))
        XCTAssertEqual(waiting.read(name: "a"), "two")
        waiting.clear()
    }

    func testClearForgetsTheKey() throws {
        let files = EncryptedFiles(directory: directory, keys: keys)
        XCTAssertTrue(files.write(name: "a", text: "one"))
        let data = try Data(contentsOf: onlyFile())
        files.clear()
        XCTAssertFalse(FileManager.default.fileExists(atPath: directory.path))
        XCTAssertTrue(files.write(name: "b", text: "two"))
        try data.write(to: directory.appending(path: "a"))
        XCTAssertNil(files.read(name: "a"))
        XCTAssertEqual(files.read(name: "b"), "two")
    }

    func testAsOf() throws {
        let zone = try XCTUnwrap(TimeZone(identifier: "Europe/Zurich"))
        let locale = Locale(identifier: "de-CH")
        // 2026-11-22, 14:05 in Zurich.
        let loaded = Date(timeIntervalSince1970: 1_795_352_700)
        let later = loaded.addingTimeInterval(60 * 60)
        let nextDay = loaded.addingTimeInterval(24 * 60 * 60)
        XCTAssertEqual(AsOf.time(loaded, now: later, locale: locale, timeZone: zone), "14:05")
        XCTAssertEqual(AsOf.short(loaded, now: later, locale: locale, timeZone: zone), "14:05")
        let full = AsOf.time(loaded, now: nextDay, locale: locale, timeZone: zone)
        XCTAssertTrue(full.contains("2026") && full.contains("14:05"), full)
        XCTAssertEqual(AsOf.short(loaded, now: nextDay, locale: locale, timeZone: zone), "22.11.26")
    }
}
