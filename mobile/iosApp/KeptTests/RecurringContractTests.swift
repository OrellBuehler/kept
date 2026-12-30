import Foundation
@testable import Kept
import XCTest

final class RecurringContractTests: XCTestCase {
    func testRecurring() throws {
        let page = try ContractTests.decode(RecurringPage.self, "recurring")
        XCTAssertFalse(page.series.isEmpty)
        XCTAssertEqual(page.totals.first?.currency, "CHF")
        XCTAssertFalse(RecurringLogic.series(page.series, status: "suggested").isEmpty)
        XCTAssertFalse(RecurringLogic.series(page.series, status: "confirmed").isEmpty)
        XCTAssertFalse(RecurringLogic.series(page.series, status: "dismissed").isEmpty)
        let out = RecurringLogic.confirmed(page.series, outgoing: true)
        let income = RecurringLogic.confirmed(page.series, outgoing: false)
        XCTAssertEqual(out.count + income.count, RecurringLogic.series(page.series, status: "confirmed").count)
        XCTAssertTrue(page.series.contains { $0.priceChange != nil })
        XCTAssertTrue(page.series.contains { $0.priceChange == nil })
        XCTAssertTrue(page.series.contains { $0.counterpartyIban == nil })
        XCTAssertTrue(page.series.contains { $0.overdue })
        XCTAssertTrue(page.series.contains { $0.amount > 0 })
        XCTAssertTrue(page.series.allSatisfy { $0.accountClosed == false })
        XCTAssertEqual(RecurringLogic.archivedText("confirmed"), "account archived, not counted")
        XCTAssertEqual(RecurringLogic.archivedText("suggested"), "account archived")
    }

    func testCancelBy() throws {
        let page = try ContractTests.decode(RecurringPage.self, "recurring")
        XCTAssertEqual(page.cancelByDays, 14)
        let series = try XCTUnwrap(page.series.first { $0.cancelBy != nil })
        let day = try XCTUnwrap(series.cancelBy)
        XCTAssertEqual(series.cancelInDays, 10)
        XCTAssertEqual(RecurringLogic.cancelText(series) { $0 }, "Cancel by \(day), in 10 days")
        XCTAssertTrue(RecurringLogic.cancelSoon(series, cancelByDays: 10))
        XCTAssertFalse(RecurringLogic.cancelSoon(series, cancelByDays: 9))
        XCTAssertTrue(RecurringLogic.asksCancelBy(series, cancelByDays: 14))
        XCTAssertFalse(RecurringLogic.asksCancelBy(series, cancelByDays: nil), "an older server ignores the date")
        let income = try XCTUnwrap(page.series.first { $0.amount > 0 })
        XCTAssertFalse(RecurringLogic.asksCancelBy(income, cancelByDays: 14))
        XCTAssertNil(RecurringLogic.cancelText(income) { $0 })
        XCTAssertEqual([0, 1, 2].map(RecurringLogic.daysAhead), ["today", "tomorrow", "in 2 days"])
    }

    func testAnOlderServerKnowsNoCancelDates() throws {
        let page = try JSONDecoder().decode(RecurringPage.self, from: Data(#"{"series": [], "totals": []}"#.utf8))
        XCTAssertNil(page.cancelByDays)
    }

    func testLogic() {
        XCTAssertEqual(RecurringLogic.cadenceLabel("quarterly"), "Quarterly")
        XCTAssertEqual(RecurringLogic.cadenceLabel("odd"), "odd")
        XCTAssertEqual(RecurringLogic.amountText(-1290, "CHF"), "12.90")
        XCTAssertEqual(RecurringLogic.amountText(950_000, "CHF"), "9500.00")
    }
}
