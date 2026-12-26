@testable import Kept
import XCTest

/// Where web paths and tapped reminders lead.
final class RouterTests: XCTestCase {
    @MainActor
    func testATappedReminderOpensItsPage() {
        XCTAssertEqual(opened(byReminder: "budget"), .budgets)
        XCTAssertEqual(opened(byReminder: "stale-import"), .importFiles)
        XCTAssertEqual(opened(byReminder: "low-balance"), .forecast)
        XCTAssertEqual(opened(byReminder: "pillar3a"), .pillar3a)
        XCTAssertNil(ReminderScheduler.webPath(kind: "bill-due"))
    }

    @MainActor
    func testTabsAreSelectedAndOtherPagesPushed() {
        let router = Router()
        router.follow(webPath: "/payments")
        XCTAssertEqual(router.tab, .payments)
        router.follow(webPath: "/budgets")
        XCTAssertEqual(router.tab, .payments)
        XCTAssertEqual(router.paths[.payments], [.budgets])
    }

    @MainActor
    private func opened(byReminder kind: String) -> Route? {
        let router = Router()
        if let path = ReminderScheduler.webPath(kind: kind) { router.openFromReminder(webPath: path) }
        XCTAssertEqual(router.tab, .more)
        return router.paths[.more]?.last
    }
}
