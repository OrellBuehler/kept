import Foundation
@testable import Kept
import XCTest

final class WidgetTests: XCTestCase {
    private let loadedAt = Date(timeIntervalSince1970: 1_795_000_000)

    private var calendar: Calendar {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "Europe/Zurich") ?? .gmt
        return calendar
    }

    private func moment(_ year: Int, _ month: Int, _ day: Int, _ hour: Int = 12, _ minute: Int = 0) throws -> Date {
        let components = DateComponents(year: year, month: month, day: day, hour: hour, minute: minute)
        return try XCTUnwrap(calendar.date(from: components))
    }

    // MARK: What the pages give

    func testOverview() throws {
        let overview = try WidgetPages.overview(from: ContractTests.fixture("dashboard"), loadedAt: loadedAt)
        XCTAssertEqual(overview.loadedAt, loadedAt)
        XCTAssertEqual(overview.overdue, 1)
        XCTAssertEqual(overview.bills.map(\.name), ["Example Dental Clinic", "Example Supplier AG"])
        XCTAssertEqual(overview.bills.first?.remaining, 35000)
        let page = try ContractTests.decode(DashboardPage.self, "dashboard")
        XCTAssertEqual(overview.bills.first?.dueDate, try XCTUnwrap(page.dashboard.bills.upcoming.first?.dueDate))
        XCTAssertEqual(overview.available, [
            WidgetSnapshot.Money(currency: "CHF", amount: 2_930_710),
            WidgetSnapshot.Money(currency: "EUR", amount: 118_650),
        ])
    }

    func testOverviewOfAServerWithoutLiquidity() throws {
        let json = #"{"dashboard":{"bills":{"overdue":{"count":0},"upcoming":[]}}}"#
        let overview = try WidgetPages.overview(from: Data(json.utf8), loadedAt: loadedAt)
        XCTAssertTrue(overview.available.isEmpty)
        XCTAssertTrue(overview.bills.isEmpty)
    }

    func testBudgetsOnlyOfTheCurrentMonthAtTheUsersShare() throws {
        // The fixture is of an earlier month.
        let fixture = try ContractTests.fixture("budgets")
        XCTAssertNil(try WidgetPages.budgets(from: fixture, loadedAt: loadedAt))

        var page = try XCTUnwrap(JSONSerialization.jsonObject(with: fixture) as? [String: Any])
        page["currentMonth"] = page["month"]
        let current = try JSONSerialization.data(withJSONObject: page)
        let budgets = try XCTUnwrap(WidgetPages.budgets(from: current, loadedAt: loadedAt))
        XCTAssertEqual(budgets.month, "2026-10")
        let budget = try XCTUnwrap(budgets.currencies.first)
        XCTAssertEqual(budget.budget, 265_000)
        XCTAssertEqual(budget.spent, 230_655)
        XCTAssertEqual(budget.categories.map(\.name), ["Restaurants", "Housing", "Groceries", "Transport"])

        page["basis"] = "total"
        let total = try JSONSerialization.data(withJSONObject: page)
        XCTAssertNil(try WidgetPages.budgets(from: total, loadedAt: loadedAt))
    }

    func testSnapshot() throws {
        var snapshot = WidgetSnapshot(owner: "u1", localeTag: "de-CH", defaultCurrency: "EUR")
        XCTAssertTrue(snapshot.available.isEmpty)
        XCTAssertNil(snapshot.mainBudget)
        snapshot.overview = try WidgetPages.overview(from: ContractTests.fixture("dashboard"), loadedAt: loadedAt)
        XCTAssertEqual(snapshot.available.map(\.currency), ["EUR", "CHF"])
        let budget = WidgetSnapshot.Budget(currency: "CHF", budget: 100, spent: 40, categories: [])
        snapshot.budgets = WidgetSnapshot.Budgets(loadedAt: loadedAt, month: "2026-11", currencies: [budget])
        XCTAssertEqual(snapshot.mainBudget, budget)
        let stored = try JSONDecoder().decode(WidgetSnapshot.self, from: JSONEncoder().encode(snapshot))
        XCTAssertEqual(stored, snapshot)
        snapshot.hideAmounts = true
        XCTAssertEqual(snapshot.formats.money(123_450, "CHF"), "CHF •••")
    }

    func testBudgetFill() {
        XCTAssertEqual(budgetFill(spent: 50, budget: 200), 0.25, accuracy: 0.0001)
        XCTAssertEqual(budgetFill(spent: 300, budget: 200), 1)
        XCTAssertEqual(budgetFill(spent: -20, budget: 200), 0)
        XCTAssertEqual(budgetFill(spent: 0, budget: 0), 0)
        XCTAssertEqual(budgetFill(spent: 10, budget: 0), 1)
    }

    // MARK: Dates

    func testDue() throws {
        let formats = Formats(localeTag: "de-CH")
        let evening = try moment(2026, 11, 22, 23, 30)
        func due(_ iso: String?) -> String {
            WidgetDates.due(iso, at: evening, formats: formats, calendar: calendar)
        }
        XCTAssertEqual(due("2026-11-21"), "Overdue")
        XCTAssertEqual(due("2026-11-22"), "Today")
        XCTAssertEqual(due("2026-11-23"), "Tomorrow")
        XCTAssertEqual(due("2026-11-27"), "In 5 days")
        XCTAssertEqual(due("2026-12-24"), formats.shortDate("2026-12-24"))
        XCTAssertEqual(due(nil), "No due date")
    }

    /// The night the clocks change has 25 hours.
    func testDaysAcrossTheEndOfSummerTime() throws {
        let before = try moment(2026, 10, 24, 23, 0)
        XCTAssertEqual(WidgetDates.days(until: "2026-10-26", at: before, calendar: calendar), 2)
    }

    func testRedrawsAtMidnight() throws {
        let now = try moment(2026, 11, 22, 18, 15)
        let redraws = WidgetDates.redraws(from: now, days: 2, calendar: calendar)
        XCTAssertEqual(redraws, [now, try moment(2026, 11, 23, 0), try moment(2026, 11, 24, 0)])
    }

    func testBillsBecomeOverdueWithoutNewData() throws {
        let overview = try WidgetPages.overview(from: ContractTests.fixture("dashboard"), loadedAt: loadedAt)
        // The dates of the fixture move when it is written again.
        let due = try XCTUnwrap(overview.bills.first?.dueDate).split(separator: "-").compactMap { Int($0) }
        XCTAssertEqual(WidgetDates.overdue(overview, at: try moment(due[0], due[1], due[2]), calendar: calendar), 1)
        XCTAssertEqual(WidgetDates.overdue(overview, at: try moment(due[0], due[1], due[2] + 1), calendar: calendar), 2)
    }

    func testCurrentMonth() throws {
        XCTAssertTrue(WidgetDates.isCurrent(month: "2026-11", at: try moment(2026, 11, 30, 23), calendar: calendar))
        XCTAssertFalse(WidgetDates.isCurrent(month: "2026-11", at: try moment(2026, 12, 1, 0), calendar: calendar))
    }

    // MARK: Links

    func testLinks() throws {
        for link in [WidgetLink.overview, .bills, .budgets, .bill("f8ecf84e-c559-4056-882a-3b29c004f49d")] {
            XCTAssertEqual(WidgetLink(url: try XCTUnwrap(link.url)), link)
        }
        XCTAssertNil(WidgetLink(url: try XCTUnwrap(URL(string: "https://kept.example.org/bills"))))
        XCTAssertNil(WidgetLink(url: URL(fileURLWithPath: "/tmp/bill.pdf")))
        XCTAssertNil(WidgetLink(url: try XCTUnwrap(URL(string: "ch.orellbuehler.kept.widgets://open/settings"))))
    }
}
