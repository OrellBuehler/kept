import XCTest

@testable import Kept

final class BillSharePDFTests: XCTestCase {
    func testKeepsANameThatSaysPDF() {
        XCTAssertEqual(BillSharePDFButton.pdfName("invoice.pdf"), "invoice.pdf")
        XCTAssertEqual(BillSharePDFButton.pdfName("Invoice.PDF"), "Invoice.PDF")
    }

    func testAddsTheExtension() {
        XCTAssertEqual(BillSharePDFButton.pdfName("download"), "download.pdf")
        XCTAssertEqual(BillSharePDFButton.pdfName("invoice.2024"), "invoice.2024.pdf")
    }
}
