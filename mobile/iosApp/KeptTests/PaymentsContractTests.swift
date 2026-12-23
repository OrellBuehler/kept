import Foundation
@testable import Kept
import XCTest

final class PaymentsContractTests: XCTestCase {
    func testPayments() throws {
        let page = try ContractTests.decode(PaymentsPage.self, "payments")
        XCTAssertFalse(page.transactions.items.isEmpty)
        XCTAssertGreaterThan(page.transactions.total, page.transactions.items.count)
        XCTAssertGreaterThan(page.transactions.pageCount, 1)
        XCTAssertEqual(page.transactions.page, 1)
        XCTAssertTrue(page.transactions.items.contains { $0.counterpartyName == nil })
        XCTAssertTrue(page.transactions.items.contains { $0.categoryName == nil })
        XCTAssertTrue(page.transactions.items.contains { $0.categoryName != nil })
        XCTAssertTrue(page.transactions.items.contains { $0.transfer != nil })
        XCTAssertGreaterThan(page.totals.count, 1)
        XCTAssertTrue(page.totals.allSatisfy { $0.inflow >= 0 && $0.outflow <= 0 })
        XCTAssertTrue(page.upcoming.contains { $0.source == "bill" && $0.ref != nil })
        XCTAssertTrue(page.upcoming.contains { $0.source == "planned" })
        XCTAssertTrue(page.upcoming.contains { $0.accountName == nil })
        XCTAssertEqual(page.upcomingDays, 90)
        XCTAssertFalse(page.accounts.isEmpty)
        XCTAssertFalse(page.categories.isEmpty)
        XCTAssertFalse(page.filters.isActive)
        XCTAssertEqual(page.filters.direction, "all")
        XCTAssertEqual(page.filters.currency, "")
        XCTAssertEqual(page.filters.direct, false)
        XCTAssertEqual(page.filters.transfers, true)
        XCTAssertTrue(PaymentsLogic.linkChips(page.filters).isEmpty)
        XCTAssertTrue(page.filterErrors.isEmpty)
        XCTAssertEqual(page.sort.key, "date")
        XCTAssertEqual(page.sort.order, "desc")
    }

    func testLogic() throws {
        let page = try ContractTests.decode(PaymentsPage.self, "payments")
        let named = try XCTUnwrap(page.transactions.items.first { $0.counterpartyName != nil })
        XCTAssertEqual(PaymentsLogic.title(named), named.counterpartyName)
        let unnamed = try XCTUnwrap(page.transactions.items.first { $0.counterpartyName == nil })
        XCTAssertEqual(PaymentsLogic.title(unnamed), unnamed.description ?? "No description")
        XCTAssertNil(PaymentsLogic.subtitle(unnamed))
        XCTAssertEqual(PaymentsLogic.countText(1), "1 payment")
        XCTAssertEqual(PaymentsLogic.countText(71), "71 payments")
        XCTAssertEqual(PaymentsLogic.sourceLabel("bill"), "Bill")
        XCTAssertEqual(PaymentsLogic.categoryQuery("uncategorized"), ["category": "", "uncategorized": "true"])
        XCTAssertEqual(PaymentsLogic.categoryQuery("abc"), ["category": "abc", "uncategorized": ""])
        XCTAssertEqual(PaymentsLogic.categorySelection(page.filters), "")
        XCTAssertEqual(PaymentsLogic.accountQuery(selected: ["b", "a"], order: ["a", "b", "c"]), "a,b")
        XCTAssertEqual(PaymentsLogic.accountQuery(selected: [], order: ["a", "b"]), "")
        XCTAssertEqual(PaymentsLogic.accountQuery(selected: ["x"], order: ["a"]), "")
        XCTAssertEqual(PaymentsLogic.clearChanges["q"], "")
        XCTAssertEqual(PaymentsLogic.clearChanges["account"], "")
        XCTAssertNil(PaymentsLogic.clearChanges["sort"])
        XCTAssertTrue(PaymentsLogic.activeFilters(page, formats: Formats()).isEmpty)
    }

    func testLinkQuery() throws {
        let category: [String: String] = [
            "category": "c1", "currency": "CHF", "direct": "true", "transfers": "false",
            "from": "2026-01-01", "to": "2026-01-31",
        ]
        XCTAssertEqual(
            PaymentsLogic.linkQuery(categoryId: "c1", currency: "CHF", from: "2026-01-01", to: "2026-01-31", direct: true),
            category
        )
        let uncategorized: [String: String] = [
            "uncategorized": "true", "direction": "out", "from": "2026-01-01", "to": "2026-12-31",
        ]
        XCTAssertEqual(
            PaymentsLogic.linkQuery(categoryId: nil, currency: nil, from: "2026-01-01", to: "2026-12-31", direction: "out"),
            uncategorized
        )
        let february = try XCTUnwrap(PaymentsLogic.monthRange("2028-02"))
        XCTAssertEqual(february.from, "2028-02-01")
        XCTAssertEqual(february.to, "2028-02-29")
        XCTAssertEqual(PaymentsLogic.monthRange("2026-04")?.to, "2026-04-30")
        XCTAssertNil(PaymentsLogic.monthRange("2026-13"))
        XCTAssertNil(PaymentsLogic.monthRange(""))
    }

    func testLinkFilters() throws {
        let linked = try filters(#","currency":"CHF","direct":true,"transfers":false"#)
        XCTAssertTrue(linked.isActive)
        let chips = PaymentsLogic.linkChips(linked)
        XCTAssertEqual(chips.map(\.label), ["Without subcategories", "CHF", "Without own transfers"])
        let changes: [[String: String]] = [["direct": ""], ["currency": ""], ["transfers": ""]]
        XCTAssertEqual(chips.map(\.changes), changes)
        XCTAssertEqual(PaymentsLogic.transfersNote(linked), "Transfers between your own accounts are left out.")
        for key in ["currency", "direct", "transfers"] {
            XCTAssertEqual(PaymentsLogic.clearChanges[key], "")
        }

        let older = try filters("")
        XCTAssertFalse(older.isActive)
        XCTAssertTrue(PaymentsLogic.linkChips(older).isEmpty)
        XCTAssertEqual(PaymentsLogic.transfersNote(older), "Transfers between your accounts count on both sides.")

        XCTAssertNil(PaymentsLogic.categoryQuery("abc", previous: "abc")["direct"])
        XCTAssertEqual(PaymentsLogic.categoryQuery("def", previous: "abc")["direct"], "")
    }

    private func filters(_ extra: String) throws -> PaymentsPage.Filters {
        let json = #"{"account":[],"category":"","uncategorized":false,"from":"","to":"","q":"","min":"","max":"","#
            + #""direction":"all""# + extra + "}"
        return try JSONDecoder().decode(PaymentsPage.Filters.self, from: Data(json.utf8))
    }

    func testCategorize() throws {
        let form = PaymentsLogic.categorizeForm(ids: ["t1", "t2"], categoryId: "c1")
        XCTAssertEqual(form.fields.filter { $0.name == "transactionId" }.map(\.value), ["t1", "t2"])
        XCTAssertEqual(form.fields.first { $0.name == "categoryId" }?.value, "c1")
        let cleared = PaymentsLogic.categorizeForm(ids: ["t1"], categoryId: nil)
        XCTAssertEqual(cleared.fields.first { $0.name == "categoryId" }?.value, "")
        let answer = try JSONDecoder().decode(
            PaymentsCategorized.self,
            from: Data(#"{"success":true,"action":"categorize","categorized":2}"#.utf8)
        )
        XCTAssertEqual(PaymentsLogic.categorizedText(answer.categorized, cleared: false), "2 payments categorized")
        XCTAssertEqual(PaymentsLogic.categorizedText(1, cleared: true), "1 payment left without a category")
    }

    func testRoute() {
        XCTAssertEqual(Route(webPath: "/payments"), .payments)
        XCTAssertEqual(Route(webPath: "/payments?sort=amount"), .payments)
    }
}
