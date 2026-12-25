import XCTest
@testable import Kept

final class ReminderTests: XCTestCase {
    func testOnlyABillNoticeHasButtons() {
        XCTAssertNil(ReminderScheduler.category(billId: nil, iban: nil))
        XCTAssertEqual(ReminderScheduler.category(billId: "b1", iban: nil), "bill")
        XCTAssertEqual(ReminderScheduler.category(billId: "b1", iban: "TESTIBAN1"), "bill-iban")
    }

    func testSnoozesOfBillsThatAreNotOpenAreStale() {
        let pending = ["snooze:b1", "snooze:b2", "bill-due:b2:2026-03-20:0"]
        XCTAssertEqual(ReminderScheduler.staleSnoozes(pending, openBillIds: ["b1"]), ["snooze:b2"])
    }

    func testTheSnoozedTextNamesTheBillOnly() {
        XCTAssertEqual(ReminderScheduler.snoozeBody(billName: "Example Supplier"), "Remember to pay Example Supplier.")
        XCTAssertEqual(ReminderScheduler.snoozeBody(billName: nil), "Remember to pay a bill.")
    }

    func testTheBadgeNeedsRemindersAndOverdueBills() {
        var preferences = ReminderPreferences()
        XCTAssertEqual(ReminderScheduler.badgeCount(overdue: 3, preferences: preferences), 0)
        preferences.enabled = true
        XCTAssertEqual(ReminderScheduler.badgeCount(overdue: 3, preferences: preferences), 3)
        preferences.billOverdue = false
        XCTAssertEqual(ReminderScheduler.badgeCount(overdue: 3, preferences: preferences), 0)
    }
}
