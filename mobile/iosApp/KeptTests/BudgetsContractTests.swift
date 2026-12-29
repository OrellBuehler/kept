import Foundation
@testable import Kept
import XCTest

final class BudgetsContractTests: XCTestCase {
    func testBudgets() throws {
        let page = try ContractTests.decode(BudgetsPage.self, "budgets")
        XCTAssertEqual(page.month, "2026-10")
        XCTAssertTrue(page.hasShared)
        XCTAssertEqual(page.basis, "share")
        let report = try XCTUnwrap(page.report.currencies.first)
        XCTAssertEqual(report.currency, "CHF")
        XCTAssertFalse(report.rows.isEmpty)
        XCTAssertFalse(report.unbudgeted.isEmpty)
        XCTAssertTrue(report.rows.contains { $0.over })
        XCTAssertTrue(report.rows.contains { $0.parentName == nil })
        XCTAssertTrue(page.categories.contains { $0.kind == "income" })
        XCTAssertEqual(page.currencies, ["CHF", "EUR"])
    }

    func testCategoryLabel() throws {
        let page = try ContractTests.decode(BudgetsPage.self, "budgets")
        let groceries = try XCTUnwrap(page.categories.first { $0.name == "Groceries" })
        XCTAssertEqual(BudgetsLogic.categoryLabel(groceries, in: page.categories), "Food / Groceries")
        let housing = try XCTUnwrap(page.categories.first { $0.name == "Housing" })
        XCTAssertEqual(BudgetsLogic.categoryLabel(housing, in: page.categories), "Housing")
    }

    func testPaymentLinks() throws {
        let page = try ContractTests.decode(BudgetsPage.self, "budgets")
        let row = try XCTUnwrap(page.report.currencies.first?.rows.first)
        let expected: [String: String] = [
            "category": row.categoryId, "currency": "CHF", "transfers": "false",
            "from": "2026-10-01", "to": "2026-10-31",
        ]
        XCTAssertEqual(BudgetsLogic.paymentsQuery(row, currency: "CHF", month: page.month), expected)
        let parent = try unbudgeted(parentName: "null")
        XCTAssertEqual(BudgetsLogic.paymentsQuery(parent, currency: "EUR", month: "2026-10")?["direct"], "true")
        XCTAssertEqual(BudgetsLogic.paymentsQuery(parent, currency: "EUR", month: "2026-10")?["currency"], "EUR")
        let child = try unbudgeted(parentName: #""Food""#)
        XCTAssertNil(BudgetsLogic.paymentsQuery(child, currency: "EUR", month: "2026-10")?["direct"])
        XCTAssertNil(BudgetsLogic.paymentsQuery(child, currency: "EUR", month: ""))
    }

    private func unbudgeted(parentName: String) throws -> BudgetsPage.Unbudgeted {
        let json = #"{"categoryId":"c1","categoryName":"Gifts","spent":1,"parentName":"# + parentName + "}"
        return try JSONDecoder().decode(BudgetsPage.Unbudgeted.self, from: Data(json.utf8))
    }

    func testOrderAndPreset() throws {
        let page = try ContractTests.decode(BudgetsPage.self, "budgets")
        let report = try XCTUnwrap(page.report.currencies.first)
        let sorted = BudgetsLogic.closestToLimit(report.rows)
        XCTAssertEqual(sorted.count, report.rows.count)
        XCTAssertEqual(sorted.first?.over, true)
        let preset = BudgetsLogic.unusedCategory(page.report, categories: page.categories, currency: "CHF")
        XCTAssertFalse(report.rows.contains { $0.categoryId == preset })
    }

    func testYearly() throws {
        let page = try ContractTests.decode(BudgetsPage.self, "budgets.yearly")
        let report = try XCTUnwrap(page.report.currencies.first)
        let yearly = try XCTUnwrap(report.yearly)
        XCTAssertEqual(yearly.rows.map(\.categoryName), ["Food"])
        XCTAssertEqual(yearly.totalBudget, 500_000)
        XCTAssertGreaterThan(yearly.totalSpent, 0)
        XCTAssertFalse(report.rows.contains { $0.categoryName == "Food" })
        XCTAssertEqual(report.monthly.rows.count, report.rows.count)
        XCTAssertTrue(page.hasPeriods)

        let food = try XCTUnwrap(yearly.rows.first)
        let query = BudgetsLogic.paymentsQuery(food, currency: "CHF", month: "2026-10", period: .year)
        XCTAssertEqual(query?["from"], "2026-01-01")
        XCTAssertEqual(query?["to"], "2026-10-31")
        let preset = BudgetsLogic.unusedCategory(page.report, categories: page.categories, currency: "CHF")
        XCTAssertNotEqual(preset, food.categoryId)

        // Groceries has a budget of its own below Food.
        XCTAssertEqual(BudgetsLogic.leftOut(food, yearly: report.rows), "Groceries, Restaurants")
        XCTAssertEqual(BudgetsLogic.leftOut(food, yearly: yearly.rows), "")
    }

    func testAServerWithoutYearlyBudgets() throws {
        let json = #"""
        {"month":"2026-10","basis":"share","hasShared":false,"currentMonth":"2026-10","previousMonth":"2026-09",
        "nextMonth":"2026-11","categories":[],"currencies":["CHF"],"report":{"month":"2026-10","currencies":[
        {"currency":"CHF","rows":[],"unbudgeted":[],"totalBudget":0,"totalSpent":0}]}}
        """#
        let page = try JSONDecoder().decode(BudgetsPage.self, from: Data(json.utf8))
        XCTAssertFalse(page.hasPeriods)
        XCTAssertNil(page.report.currencies.first?.yearly)
    }

    func testFractionAndName() {
        XCTAssertEqual(BudgetsLogic.fraction(spent: 50, budget: 200), 0.25, accuracy: 0.0001)
        XCTAssertEqual(BudgetsLogic.fraction(spent: 50, budget: 0), 0)
        XCTAssertEqual(BudgetsLogic.rowName(category: "Groceries", parent: "Food"), "Food / Groceries")
        XCTAssertEqual(BudgetsLogic.rowName(category: "Housing", parent: nil), "Housing")
    }
}
