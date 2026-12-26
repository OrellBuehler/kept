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
        XCTAssertNil(Route(webPath: "/payments"))
        router.follow(webPath: "/payments?sort=amount")
        XCTAssertEqual(router.tab, .payments)
        XCTAssertTrue(router.paths[.payments, default: []].isEmpty)
        router.follow(webPath: "/budgets")
        XCTAssertEqual(router.tab, .payments)
        XCTAssertEqual(router.paths[.payments], [.budgets])
    }

    @MainActor
    func testWebPathsOfGoalsPayingAndCalendar() {
        XCTAssertEqual(Route(webPath: "/goals"), .goals)
        XCTAssertEqual(Route(webPath: "/bills/pay?bill=b1"), .payBills)
        XCTAssertEqual(Route(webPath: "/settings/calendar"), .settingsCalendar)
    }

    @MainActor
    func testTheSidebarOpensTabsAndPages() {
        let router = Router()
        XCTAssertEqual(router.sidebarItem, .tab(.overview))
        router.sidebarItem = .page(.taxes)
        XCTAssertEqual(router.tab, .more)
        router.push(.taxYear("2026"))
        XCTAssertEqual(router.sidebarItem, .page(.taxes))
        router.sidebarItem = .tab(.bills)
        XCTAssertEqual(router.tab, .bills)
        router.sidebarItem = .page(.taxes)
        XCTAssertEqual(router.paths[.more], [.taxes])
    }

    @MainActor
    func testAPaymentOpensWithTheListOfPayments() {
        let router = Router()
        router.paths[.payments] = [.recurring]
        router.openPayment(OpenPayment(accountId: "a", id: "p"))
        XCTAssertEqual(router.tab, .payments)
        XCTAssertEqual(router.payment?.id, "p")
        XCTAssertEqual(router.paths[.payments], [])
    }

    @MainActor
    private func opened(byReminder kind: String) -> Route? {
        let router = Router()
        if let path = ReminderScheduler.webPath(kind: kind) { router.openFromReminder(webPath: path) }
        XCTAssertEqual(router.tab, .more)
        return router.paths[.more]?.last
    }
}
