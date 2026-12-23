import Foundation
@testable import Kept
import XCTest

final class ForecastContractTests: XCTestCase {
    func testForecast() throws {
        let page = try ContractTests.decode(ForecastPage.self, "forecast")
        XCTAssertEqual(page.days, 60)
        XCTAssertEqual(page.horizons, [30, 60, 90])
        XCTAssertFalse(page.forecast.accounts.isEmpty)
        XCTAssertFalse(page.forecast.items.isEmpty)
        XCTAssertFalse(page.forecast.unassigned.isEmpty)
        XCTAssertTrue(page.forecast.accounts.contains { $0.warning != nil })
        XCTAssertTrue(page.forecast.accounts.contains { $0.warning == nil })
        XCTAssertTrue(page.forecast.accounts.contains { $0.negativeDate != nil })
        XCTAssertTrue(page.forecast.accounts.contains { !$0.hasBalance })
        XCTAssertTrue(page.forecast.accounts.contains { $0.threshold == nil })
        XCTAssertTrue(page.forecast.accounts.allSatisfy { $0.points.count >= 2 })
        XCTAssertTrue(page.planned.contains { $0.accountId == nil })
        XCTAssertFalse(page.settings.isEmpty)
        XCTAssertEqual(page.forecast.unprojectedBills.noDueDate, 0)
        XCTAssertTrue(page.planned.allSatisfy { $0.over == false })
    }

    func testRecurringPayments() throws {
        let page = try ContractTests.decode(ForecastPage.self, "forecast")
        XCTAssertNotNil(page.suggestedRecurring)
        XCTAssertTrue(page.forecast.items.contains { $0.source == "recurring" })
        XCTAssertEqual(ForecastLogic.sourceLabel("recurring"), "Recurring")
        XCTAssertEqual(PaymentsLogic.sourceLabel("recurring"), "Recurring")
        XCTAssertNil(ForecastLogic.suggestedText(0))
        XCTAssertEqual(ForecastLogic.suggestedText(1), "1 detected recurring payment is not counted.")
        XCTAssertEqual(ForecastLogic.suggestedText(3), "3 detected recurring payments are not counted.")
    }

    func testPastPlannedItemsComeLast() throws {
        let json = """
        [{"id":"a","accountId":null,"date":"2026-01-01","amount":-1,"currency":"CHF","label":"Past","over":true},
        {"id":"b","accountId":null,"date":"2026-02-01","amount":-1,"currency":"CHF","label":"Next","over":false},
        {"id":"c","accountId":null,"date":"2026-03-01","amount":-1,"currency":"CHF","label":"Older server"}]
        """
        let planned = try JSONDecoder().decode([ForecastPage.Planned].self, from: Data(json.utf8))
        XCTAssertEqual(ForecastLogic.plannedInOrder(planned).map(\.id), ["b", "c", "a"])
    }

    func testLogic() throws {
        let page = try ContractTests.decode(ForecastPage.self, "forecast")
        XCTAssertEqual(ForecastLogic.sourceLabel("bill"), "Bill")
        XCTAssertEqual(ForecastLogic.sourceLabel("other"), "other")
        XCTAssertEqual(ForecastLogic.direction(500), "income")
        XCTAssertEqual(ForecastLogic.direction(-500), "expense")
        XCTAssertEqual(ForecastLogic.amountText(-45_000, "CHF"), "450.00")
        XCTAssertEqual(ForecastLogic.accountName(nil, in: page.forecast.accounts), "No account")
        XCTAssertEqual(ForecastLogic.accountName("unknown", in: page.forecast.accounts), "Account")
        let first = try XCTUnwrap(page.forecast.accounts.first)
        XCTAssertEqual(ForecastLogic.accountName(first.accountId, in: page.forecast.accounts), first.name)
        XCTAssertFalse(ForecastLogic.warnings(page.forecast.accounts).isEmpty)
    }
}
