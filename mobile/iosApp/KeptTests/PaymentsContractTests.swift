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

    func testRoute() {
        XCTAssertEqual(Route(webPath: "/payments"), .payments)
        XCTAssertEqual(Route(webPath: "/payments?sort=amount"), .payments)
    }
}
