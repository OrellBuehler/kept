@testable import Kept
import XCTest

final class IntentTests: XCTestCase {
    private func minor(_ text: String, _ currency: String) -> Int64? {
        Decimal(string: text).flatMap { IntentText.minorUnits($0, currency: currency) }
    }

    private func bill(_ creditor: String, amount: String? = nil, due: String? = nil) -> IntentDueBill {
        IntentDueBill(id: creditor, creditor: creditor, amount: amount, due: due, overdue: false)
    }

    func testMinorUnitsFollowTheCurrency() {
        XCTAssertEqual(minor("12.5", "CHF"), 1250)
        XCTAssertEqual(minor("12.499999999999998", "CHF"), 1250)
        XCTAssertEqual(minor("500", "JPY"), 500)
        XCTAssertEqual(minor("1.234", "KWD"), 1234)
    }

    func testMinorUnitsRefuseWhatTheCurrencyCannotHold() {
        XCTAssertNil(minor("12.505", "CHF"))
        XCTAssertNil(minor("12.5", "JPY"))
        XCTAssertNil(minor("0", "CHF"))
        XCTAssertNil(minor("-3", "CHF"))
    }

    func testAccountsThatTakePayments() throws {
        XCTAssertTrue(IntentText.takesPayments(type: "current", archived: false))
        XCTAssertFalse(IntentText.takesPayments(type: "current", archived: true))
        XCTAssertFalse(IntentText.takesPayments(type: "property", archived: false))
        XCTAssertFalse(IntentText.takesPayments(type: "mortgage", archived: false))
        XCTAssertFalse(IntentText.takesPayments(type: "loan", archived: false))
        let page = try ContractTests.decode(AccountsPage.self, "accounts")
        XCTAssertTrue(page.accounts.contains { IntentText.takesPayments(type: $0.type, archived: $0.archived) })
    }

    func testAdded() {
        XCTAssertEqual(
            IntentText.added(amount: "CHF 12.50", payee: "Example Shop", account: "Checking", received: false),
            "Added CHF 12.50 at Example Shop to Checking."
        )
        XCTAssertEqual(
            IntentText.added(amount: "CHF 12.50", payee: "Example Shop", account: "Checking", received: true),
            "Added CHF 12.50 from Example Shop to Checking."
        )
        XCTAssertEqual(
            IntentText.added(amount: "CHF 12.50", payee: "Example Shop", account: "Checking", received: false, waits: true),
            "Saved CHF 12.50 at Example Shop on this iPhone. It is sent to Checking when your server can be reached."
        )
    }

    func testDueSummary() {
        XCTAssertEqual(IntentText.dueSummary(overdue: [], dueSoon: []), "Nothing is overdue or due soon.")
        XCTAssertEqual(
            IntentText.dueSummary(overdue: [bill("A", amount: "CHF 1.00")], dueSoon: []),
            "1 bill is overdue: A for CHF 1.00."
        )
        XCTAssertEqual(
            IntentText.dueSummary(
                overdue: [bill("A"), bill("B"), bill("C")],
                dueSoon: [bill("D", due: "1 Mar 2026"), bill("E")]
            ),
            "3 bills are overdue: A and B, and 1 more. 2 bills are due soon, the next one is D on 1 Mar 2026."
        )
    }

    func testDueBillsLeaveOutHiddenAmounts() throws {
        let page = try ContractTests.decode(BillsPage.self, "bills")
        let record = try XCTUnwrap((page.groups.overdue + page.groups.dueSoon).first)
        XCTAssertNil(IntentDueBill.from(record, formats: Formats(hideAmounts: true)).amount)
        XCTAssertNotNil(IntentDueBill.from(record, formats: Formats()).amount)
    }
}
