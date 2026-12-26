import Foundation
@testable import Kept
import XCTest

/// Which shared files are statements, and where they open.
final class SharedStatementTests: XCTestCase {
    func testStatementsByExtension() {
        let data = Data("date;amount".utf8)
        for name in ["a.csv", "a.xml", "a.txt", "a.XLSX", "a.sta", "a.mt940", "a.940"] {
            XCTAssertEqual(SharedFileKind.of(data: data, name: name), .statement, name)
        }
    }

    func testContentDecidesForBills() throws {
        XCTAssertEqual(SharedFileKind.of(data: Data("%PDF-1.4".utf8), name: "invoice.txt"), .bill)
        let png = try XCTUnwrap(Data(base64Encoded:
            "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP4z8DwHwAFAAH/VscvDQAAAABJRU5ErkJggg=="))
        XCTAssertEqual(SharedFileKind.of(data: png, name: "scan"), .bill)
    }

    func testRefusesAnythingElse() {
        for name in ["a.zip", "a.docx", "statement", "a.pdf"] {
            XCTAssertEqual(SharedFileKind.of(data: Data("x".utf8), name: name), .unsupported, name)
        }
    }

    @MainActor
    func testOpensTheImportScreenUnderMore() {
        let router = Router()
        let first = UUID()
        let second = UUID()
        router.openSharedStatement(first)
        router.openSharedStatement(second)
        XCTAssertEqual(router.tab, .more)
        XCTAssertEqual(router.paths[.more], [.importShared(second)])
    }
}
