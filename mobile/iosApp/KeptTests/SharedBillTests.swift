import Foundation
@testable import Kept
import XCTest

/// What "Share" and "Open with" hand the app.
final class SharedBillTests: XCTestCase {
    func testOnlyInboxCopiesAreOurs() {
        let documents = URL(fileURLWithPath: "/private/var/mobile/App/Documents")
        let temporary = URL(fileURLWithPath: "/var/mobile/App/tmp")
        func isCopy(_ path: String) -> Bool {
            SharedBillFile.isInboxCopy(URL(fileURLWithPath: path), documents: documents, temporary: temporary)
        }
        XCTAssertTrue(isCopy("/var/mobile/App/Documents/Inbox/invoice.pdf"))
        XCTAssertTrue(isCopy("/private/var/mobile/App/tmp/ch.orellbuehler.kept-Inbox/invoice.pdf"))
        XCTAssertFalse(isCopy("/var/mobile/App/Documents/invoice.pdf"))
        XCTAssertFalse(isCopy("/var/mobile/App/tmp/invoice.pdf"))
        XCTAssertFalse(isCopy("/private/var/mobile/Library/Mobile Documents/Inbox/invoice.pdf"))
    }

    func testReadsUpToTheLimit() throws {
        let folder = try makeFolder()
        defer { try? FileManager.default.removeItem(at: folder) }
        let small = folder.appendingPathComponent("invoice.pdf")
        try Data("%PDF-1.4".utf8).write(to: small)
        XCTAssertEqual(try SharedBillFile.read(small), Data("%PDF-1.4".utf8))
        let large = folder.appendingPathComponent("large.pdf")
        try Data(count: BillDocumentFile.maxBytes + 1).write(to: large)
        XCTAssertThrowsError(try SharedBillFile.read(large)) { error in
            XCTAssertEqual((error as? BillDocumentError)?.message, "The file is larger than 20 MB.")
        }
    }

    func testDiscardLeavesOriginals() throws {
        let folder = try makeFolder()
        defer { try? FileManager.default.removeItem(at: folder) }
        let inbox = folder.appendingPathComponent("test-Inbox", isDirectory: true)
        try FileManager.default.createDirectory(at: inbox, withIntermediateDirectories: true)
        let copy = inbox.appendingPathComponent("invoice.pdf")
        let original = folder.appendingPathComponent("invoice.pdf")
        try Data("a".utf8).write(to: copy)
        try Data("a".utf8).write(to: original)
        SharedBillFile.discard([copy, original])
        XCTAssertFalse(FileManager.default.fileExists(atPath: copy.path))
        XCTAssertTrue(FileManager.default.fileExists(atPath: original.path))
    }

    @MainActor
    func testOpensTheNewBillScreen() {
        let router = Router()
        let id = UUID()
        router.openSharedBill(id)
        XCTAssertEqual(router.tab, .bills)
        XCTAssertEqual(router.paths[.bills], [.billShared(id)])
    }

    private func makeFolder() throws -> URL {
        let folder = URL.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        return folder
    }
}
