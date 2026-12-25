@testable import Kept
import XCTest

final class BillReadingTests: XCTestCase {
    private func line(_ text: String, x: CGFloat, y: CGFloat) -> BillTextLine {
        BillTextLine(text: text, box: CGRect(x: x, y: y, width: 0.2, height: 0.02))
    }

    private let bill = """
    Example Energy Ltd
    Invoice INV-0815 1 December 2026
    Payable by 31.12.2026
    Total CHF 1'949.75
    """

    func testRowsReadTopToBottomAndLeftToRight() {
        let rows = BillTextLayer.rows([
            line("CHF 120.00", x: 0.7, y: 0.502),
            line("Invoice", x: 0.1, y: 0.9),
            line("Total", x: 0.1, y: 0.5),
        ])
        XCTAssertEqual(BillTextLayer.text(rows), "Invoice\nTotal CHF 120.00")
    }

    func testKeepsOnlyWhatTheTextSays() {
        let reading = BillReading(
            creditorName: "Example Energy Ltd",
            amount: "1949.75",
            currency: "chf",
            issueDate: "2026-12-01",
            dueDate: "2026-12-31",
            invoiceNumber: "INV-0815"
        )
        let checked = BillReadingCheck.validated(reading, in: bill)
        XCTAssertEqual(checked.creditorName, "Example Energy Ltd")
        XCTAssertEqual(checked.amount, "1949.75")
        XCTAssertEqual(checked.currency, "CHF")
        XCTAssertEqual(checked.issueDate, "2026-12-01")
        XCTAssertEqual(checked.dueDate, "2026-12-31")
        XCTAssertEqual(checked.invoiceNumber, "INV-0815")
    }

    func testDropsInventedValues() {
        let reading = BillReading(
            creditorName: "Sample Water AG",
            amount: "31.12",
            currency: "EUR",
            issueDate: "2026-02-30",
            dueDate: "2027-01-30",
            invoiceNumber: "INV-08"
        )
        XCTAssertEqual(BillReadingCheck.validated(reading, in: bill), BillReading())
    }

    func testAmounts() {
        XCTAssertEqual(BillReadingCheck.decimal("CHF 1'949.75"), "1949.75")
        XCTAssertEqual(BillReadingCheck.decimal("1.949,7"), "1949.70")
        XCTAssertEqual(BillReadingCheck.decimal("120.-"), "120.00")
        XCTAssertEqual(BillReadingCheck.decimal("1,200"), "1200.00")
        XCTAssertNil(BillReadingCheck.decimal("about 12"))
        XCTAssertEqual(BillReadingCheck.amount("120", in: "Total Fr. 120.\u{2013}"), "120.00")
        XCTAssertNil(BillReadingCheck.amount("8000", in: "8000 Zurich"))
    }

    func testFillsOnlyEmptyFields() {
        var values = BillFormValues.empty(currency: "CHF")
        values.creditorName = "Typed"
        let reading = BillReading(creditorName: "Example Energy Ltd", amount: "12.00", currency: "EUR")
        let filled = BillReadingCheck.filled(values, with: reading, replacingCurrency: true)
        XCTAssertEqual(filled.creditorName, "Typed")
        XCTAssertEqual(filled.amount, "12.00")
        XCTAssertEqual(filled.currency, "EUR")
        XCTAssertEqual(BillReadingCheck.filled(values, with: reading, replacingCurrency: false).currency, "CHF")
    }
}
