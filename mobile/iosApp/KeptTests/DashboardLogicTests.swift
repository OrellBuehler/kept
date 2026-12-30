import Foundation
@testable import Kept
import XCTest

final class DashboardLogicTests: XCTestCase {
    /// An account as the server sends it, with `fields` in it.
    private func account(_ fields: String) throws -> Dashboard.Account {
        let json = """
        {"id": "a", "name": "Example", "type": "current", "currency": "CHF", "balance": 0, "shareBalance": 0, \(fields)}
        """
        return try JSONDecoder().decode(Dashboard.Account.self, from: Data(json.utf8))
    }

    func testNewFields() throws {
        let page = try ContractTests.decode(DashboardPage.self, "dashboard")
        let dashboard = page.dashboard
        XCTAssertNotNil(dashboard.spendingTotal)
        XCTAssertTrue((dashboard.liquidity ?? []).contains { !$0.ladder.isEmpty && !$0.excluded.isEmpty })
        XCTAssertFalse((dashboard.invested ?? []).isEmpty)
        XCTAssertGreaterThan(dashboard.bills.unmatchedSuggestions ?? 0, 0)
        XCTAssertGreaterThan(dashboard.bills.overdue.count, 0)
        XCTAssertTrue(page.needsAmount.allSatisfy { $0.targetAccountId != nil })
        let items = DashboardLogic.attention(page, includeEmpty: true)
        XCTAssertTrue(items.contains { $0.id == "overdue" && !$0.amounts.isEmpty })
        XCTAssertEqual(page.cancelDeadlines?.first?.inDays, 10)
        XCTAssertEqual(items.filter { $0.target == .recurring }.count, 1)
    }

    func testAttentionWording() {
        let date: (String) -> String = { $0 }
        XCTAssertEqual(DashboardLogic.text(.overdue(count: 2, withoutAmount: 1), date: date), "2 bills overdue (1 without amount)")
        XCTAssertEqual(
            DashboardLogic.text(.cancel(name: "Example Streaming", date: "2026-06-30", days: 1), date: date),
            "Cancel Example Streaming by 2026-06-30, tomorrow"
        )
        XCTAssertEqual(
            DashboardLogic.text(.transfers(name: "Example Euro", count: 1), date: date),
            "1 transfer to Example Euro needs the amount received"
        )
        XCTAssertEqual(DashboardLogic.text(.matches(2), date: date), "2 payments to link to a bill")
        XCTAssertEqual(DashboardLogic.text(.unlinked(1), date: date), "1 payment with a QR reference isn't linked to a bill")
        XCTAssertEqual(DashboardLogic.attentionShown(4, expanded: false), 4)
        XCTAssertEqual(DashboardLogic.attentionShown(5, expanded: false), 3)
        XCTAssertEqual(DashboardLogic.attentionShown(5, expanded: true), 5)
    }

    func testStaleAndEmptyAccounts() throws {
        let stale = try account("""
        "stale": true, "staleDays": 3, "lastImportAt": 1, "lastCheckedAt": 2
        """)
        XCTAssertEqual(DashboardLogic.staleText(stale, today: "2026-03-10"), "last checked 3 days ago")
        let snapshot = try account("""
        "stale": true, "lastSnapshotDate": "2026-03-09"
        """)
        XCTAssertEqual(DashboardLogic.staleText(snapshot, today: "2026-03-10"), "last balance 1 day ago")
        let empty = try account("""
        "stale": false, "noData": true
        """)
        XCTAssertFalse(DashboardLogic.isStarted([empty]))
    }

    func testFigures() {
        XCTAssertEqual(DashboardLogic.gainFraction(gain: 20, value: 100), 0.25)
        XCTAssertNil(DashboardLogic.gainFraction(gain: 100, value: 100))
        XCTAssertEqual(DashboardLogic.barFraction(1, of: 1000), 0.02)
    }
}
