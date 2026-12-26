import Foundation
@testable import Kept
import XCTest

final class PayBillsContractTests: XCTestCase {
    private let today = "2026-12-24"

    func testPayBills() throws {
        let page = try ContractTests.decode(PayBillsPage.self, "bills.pay")
        XCTAssertEqual(page.bills.count, 3)
        XCTAssertEqual(PayBillsLogic.payable(page.bills).count, 1)
        XCTAssertEqual(PayBillsLogic.blocked(page.bills).count, 2)
        XCTAssertTrue(page.accounts.contains { $0.id == page.defaultAccountId })
        XCTAssertFalse(try XCTUnwrap(page.recentFiles).isEmpty)
        let filed = try XCTUnwrap(PayBillsLogic.payable(page.bills).first)
        XCTAssertNotNil(filed.lastFile)
        let ticked = PayBillsLogic.initialSelection(page.bills, preselected: [], today: page.today)
        XCTAssertTrue(ticked.isEmpty)
        XCTAssertEqual(PayBillsLogic.totals(page.bills), [PayBillsLogic.Sum(currency: "CHF", amount: 238_525)])
    }

    func testTicksWhatIsOverdueOrDueWithin30Days() {
        let bills = [
            bill("overdue", dueDate: "2026-11-01", overdue: true),
            bill("soon", dueDate: "2027-01-23"),
            bill("later", dueDate: "2027-01-24"),
            bill("undated", dueDate: nil),
            bill("paid", maybePaid: true),
            bill("filed", lastFile: PayBillsPage.LastFile(createdAt: 0)),
            bill("blocked", problems: ["no_iban"]),
        ]
        XCTAssertEqual(PayBillsLogic.initialSelection(bills, preselected: [], today: today), ["overdue", "soon"])
        XCTAssertEqual(PayBillsLogic.initialSelection(bills, preselected: ["later"], today: today), ["later"])
    }

    func testGroupsAndReadableAddresses() {
        let bills = [
            bill("ok"),
            bill("pdf", documentId: "d", problems: ["no_address"]),
            bill("typed", problems: ["no_address"]),
            bill("more", documentId: "d", problems: ["no_address", "no_iban"]),
        ]
        XCTAssertEqual(PayBillsLogic.payable(bills).map(\.id), ["ok"])
        XCTAssertEqual(PayBillsLogic.blocked(bills).map(\.id), ["pdf", "typed", "more"])
        XCTAssertEqual(PayBillsLogic.readableAddresses(bills), ["pdf"])
    }

    func testTotalsPerCurrency() {
        let bills = [
            bill("a", remaining: 10),
            bill("b", currency: "EUR", remaining: 5),
            bill("c", remaining: 20),
        ]
        XCTAssertEqual(
            PayBillsLogic.totals(bills),
            [PayBillsLogic.Sum(currency: "CHF", amount: 30), PayBillsLogic.Sum(currency: "EUR", amount: 5)]
        )
        XCTAssertTrue(PayBillsLogic.totals([]).isEmpty)
        XCTAssertEqual(PayBillsLogic.convertedCurrencies(bills, accountCurrency: "CHF"), ["EUR"])
        XCTAssertEqual(PayBillsLogic.summary(bills, money: { "\($1) \($0)" }), "3 bills, CHF 30, EUR 5")
        XCTAssertEqual(PayBillsLogic.summary([], money: { "\($1) \($0)" }), "No bill selected")
    }

    func testWeekendsMoveToMonday() {
        XCTAssertEqual(PayBillsLogic.weekendMove("2026-12-26"), "2026-12-28")
        XCTAssertEqual(PayBillsLogic.weekendMove("2026-12-27"), "2026-12-28")
        XCTAssertNil(PayBillsLogic.weekendMove("2026-12-28"))
        XCTAssertNil(PayBillsLogic.weekendMove(""))
        XCTAssertEqual(PayBillsLogic.nextWorkingDay("2026-12-25"), "2026-12-28")
        XCTAssertEqual(PayBillsLogic.nextWorkingDay("2026-12-28"), "2026-12-29")
    }

    func testFileFormFields() {
        let bills = [bill("a"), bill("b", lastFile: PayBillsPage.LastFile(createdAt: 0))]
        let due = PayBillsLogic.fileForm(accountId: "x", chosen: bills, debtorName: "n", when: "due", date: "2026-12-28")
        XCTAssertEqual(due.fields.map { $0.name }, ["accountId", "billIds", "billIds", "repeatBillIds", "debtorName", "when"])
        let one = PayBillsLogic.fileForm(accountId: "x", chosen: bills, debtorName: "n", when: "date", date: "2026-12-28")
        XCTAssertEqual(one.fields.last?.name, "date")
        XCTAssertEqual(one.fields.last?.value, "2026-12-28")
    }

    func testFileName() {
        XCTAssertEqual(PayBillsLogic.fileName("payments-2026.xml"), "payments-2026.xml")
        XCTAssertEqual(PayBillsLogic.fileName("../../a b.xml"), "a-b.xml")
        XCTAssertEqual(PayBillsLogic.fileName(".."), "kept-payments.xml")
        XCTAssertEqual(PayBillsLogic.fileName(nil), "kept-payments.xml")
    }

    func testTexts() {
        XCTAssertTrue(PayBillsLogic.payAgainText(1).hasPrefix("1 of these bills is"))
        XCTAssertTrue(PayBillsLogic.payAgainText(2).hasPrefix("2 of these bills are"))
        let answer = PayBillsFilled(filled: 1, notFound: 2)
        XCTAssertEqual(PayBillsLogic.filledText(answer), "1 address added\n2 addresses could not be read")
        XCTAssertNil(PayBillsLogic.filledText(PayBillsFilled(filled: 0, notFound: 0)))
    }

    private func bill(
        _ id: String,
        documentId: String? = nil,
        currency: String = "CHF",
        remaining: Int64 = 1000,
        dueDate: String? = "2026-12-30",
        overdue: Bool = false,
        problems: [String] = [],
        lastFile: PayBillsPage.LastFile? = nil,
        maybePaid: Bool = false
    ) -> PayBillsPage.Bill {
        PayBillsPage.Bill(
            id: id,
            documentId: documentId,
            currency: currency,
            remaining: remaining,
            dueDate: dueDate,
            overdue: overdue,
            problems: problems.map { PayBillsPage.Problem(code: $0, message: "Add it.") },
            lastFile: lastFile,
            maybePaid: maybePaid
        )
    }
}
