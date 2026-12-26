import XCTest

@testable import Kept

final class BillCodeTests: XCTestCase {
    func testOnlyAnSPCTextIsAQRBill() {
        XCTAssertTrue(BillCode.isSwissQRBill("SPC\r\n0200\r\n1"))
        XCTAssertTrue(BillCode.isSwissQRBill("\n SPC\n0200\n1"))
        XCTAssertFalse(BillCode.isSwissQRBill("https://example.org"))
        XCTAssertFalse(BillCode.isSwissQRBill(""))
    }

    func testAnOlderServerAsksForAnUpdate() {
        let error = KeptError(kind: .notFound, message: "Not found.", status: 404)
        XCTAssertEqual(BillCode.message(for: error), "Update your Kept server to scan codes.")
    }

    func testOtherErrorsKeepTheirMessage() {
        let refused = KeptError(kind: .rejected, message: "This is not a Swiss QR-bill.", status: 422)
        XCTAssertEqual(BillCode.message(for: refused), "This is not a Swiss QR-bill.")
        let offline = KeptError(kind: .network, message: "The server could not be reached.")
        XCTAssertEqual(BillCode.message(for: offline), "The server could not be reached.")
    }

    func testTheAnswerOfReadCodeDecodes() throws {
        let json = """
        {"draft":{"kind":"invoice","creditorName":"Example Energy Ltd","amount":"","currency":"CHF"},
         "extraction":{"source":"qr","warnings":[]}}
        """
        let result = try JSONDecoder().decode(BillCodeResult.self, from: Data(json.utf8))
        XCTAssertEqual(result.draft.creditorName, "Example Energy Ltd")
        XCTAssertEqual(result.extraction?.source, "qr")
    }
}
