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

    func testComingUpKeepsLaterAndPastPlannedPaymentsApart() throws {
        let json = """
        [{"id":"gone","accountId":null,"date":"2026-01-01","amount":-1,"currency":"CHF","label":"Past","over":true},
        {"id":"in","accountId":null,"date":"2026-02-01","amount":-1,"currency":"CHF","label":"Next","over":false},
        {"id":"after","accountId":null,"date":"2026-09-01","amount":-1,"currency":"CHF","label":"Older server"}]
        """
        let planned = try JSONDecoder().decode([ForecastPage.Planned].self, from: Data(json.utf8))
        let items = """
        [{"date":"2026-03-01","amount":-1,"currency":"CHF","accountId":null,"source":"bill","label":"B","ref":"b"},
        {"date":"2026-02-03","amount":-1,"currency":"CHF","accountId":null,"source":"planned","label":"Next","ref":"in"}]
        """
        let decoded = try JSONDecoder().decode([ForecastPage.Item].self, from: Data(items.utf8))
        let coming = ForecastLogic.comingUp(decoded, planned: planned)
        XCTAssertEqual(coming.rows.map(\.date), ["2026-02-01", "2026-03-01"])
        XCTAssertEqual(coming.rows.first?.planned?.id, "in")
        XCTAssertEqual(coming.later.map(\.id), ["after"])
        XCTAssertEqual(coming.past.map(\.id), ["gone"])
    }

    func testAnswer() throws {
        let page = try ContractTests.decode(ForecastPage.self, "forecast")
        let answer = ForecastLogic.answer(page)
        XCTAssertEqual(answer.tone, .danger)
        let first = try XCTUnwrap(answer.risks.first)
        XCTAssertTrue(first.negative)
        let headline = ForecastLogic.headline(answer, days: page.days) { $0 }
        XCTAssertTrue(headline.hasPrefix(first.account.name))
        XCTAssertFalse(answer.uncounted.isEmpty)
    }

    func testRiskWording() throws {
        let page = try ContractTests.decode(ForecastPage.self, "forecast")
        let account = try XCTUnwrap(page.forecast.accounts.first)
        let date: (String) -> String = { $0 }
        var risk = ForecastRisk(
            account: account, date: "2026-05-03", balance: -1, negative: true, today: false, already: false
        )
        XCTAssertEqual(ForecastLogic.riskPhrase(risk, date: date), "goes below zero on 2026-05-03")
        risk = ForecastRisk(account: account, date: "2026-05-03", balance: 1, negative: false, today: true, already: true)
        XCTAssertEqual(ForecastLogic.riskPhrase(risk, date: date), "is below your limit today")
        let row = ForecastUncounted(currency: "USD", bills: 1, planned: 2, outflow: -5, inflow: 0, payers: [])
        XCTAssertEqual(
            ForecastLogic.uncountedText(row) { amount, currency in "\(currency) \(amount)" },
            "1 bill and 2 planned payments (USD -5) are not counted: there is no USD account."
        )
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
        XCTAssertFalse(ForecastLogic.accountGroups(page.forecast).changing.isEmpty)
    }
}
