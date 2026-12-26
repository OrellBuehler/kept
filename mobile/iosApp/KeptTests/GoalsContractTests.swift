import Foundation
@testable import Kept
import XCTest

final class GoalsContractTests: XCTestCase {
    func testGoals() throws {
        let page = try ContractTests.decode(GoalsPage.self, "goals")
        XCTAssertEqual(page.goals.count, 3)
        XCTAssertFalse(page.accounts.isEmpty)
        XCTAssertTrue(page.accounts.contains { $0.joint == true })
        XCTAssertTrue(GoalsLogic.sharesAccount(page.goals))
    }

    func testWhatIsLeft() throws {
        let page = try ContractTests.decode(GoalsPage.self, "goals")
        let goals = page.goals
        XCTAssertEqual(GoalsLogic.left(goals[0]), .monthly(124_834, month: "2027-07"))
        XCTAssertEqual(GoalsLogic.left(goals[1]), .toGo(1_500_000, by: nil))
        XCTAssertEqual(GoalsLogic.left(goals[2]), .reached)
        XCTAssertEqual(
            GoalsLogic.left(goal(status: "overdue", targetDate: "2026-01-31")),
            .overdue(date: "2026-01-31", missing: 40)
        )
        XCTAssertEqual(
            GoalsLogic.left(goal(status: "open", targetDate: "2026-01-31", monthsLeft: 1, monthly: 40)),
            .toGo(40, by: "2026-01-31")
        )
    }

    func testSentences() {
        let money: (Int64) -> String = { "\($0)" }
        let same: (String) -> String = { $0 }
        XCTAssertEqual(
            GoalsLogic.sentence(.overdue(date: "d", missing: 5), money: money, date: same, month: same),
            "Was due on d, 5 missing"
        )
        XCTAssertEqual(
            GoalsLogic.sentence(.monthly(5, month: "m"), money: money, date: same, month: same),
            "5 a month until m"
        )
        XCTAssertEqual(GoalsLogic.sentence(.toGo(5, by: "d"), money: money, date: same, month: same), "5 to go by d")
        XCTAssertEqual(GoalsLogic.sentence(.toGo(5, by: nil), money: money, date: same, month: same), "5 to go")
    }

    func testAccountOptions() throws {
        let page = try ContractTests.decode(GoalsPage.self, "goals")
        XCTAssertEqual(GoalsLogic.accountOptions(page.accounts, editing: nil).count, page.accounts.count)
        XCTAssertEqual(GoalsLogic.accountOptions(page.accounts, editing: page.goals[0]).count, page.accounts.count)
        var archived = goal(status: "open", targetDate: nil)
        archived.accountArchived = true
        let options = GoalsLogic.accountOptions(page.accounts, editing: archived)
        XCTAssertEqual(options.count, page.accounts.count + 1)
        XCTAssertEqual(options.last?.name, "Old (archived)")
        XCTAssertNil(options.last?.free)
    }

    func testFormFields() {
        let created = GoalsLogic.form(id: nil, name: "n", accountId: "a", target: "1", targetDate: "")
        XCTAssertEqual(created.fields.map { $0.name }, ["name", "accountId", "target", "targetDate"])
        let updated = GoalsLogic.form(id: "g", name: "n", accountId: "a", target: "1", targetDate: "")
        XCTAssertEqual(updated.fields.map { $0.name }.first, "id")
    }

    private func goal(
        status: String,
        targetDate: String?,
        monthsLeft: Int? = nil,
        monthly: Int64? = nil
    ) -> GoalsPage.Goal {
        GoalsPage.Goal(
            id: "g",
            name: "Goal",
            accountId: "gone",
            accountName: "Old",
            currency: "CHF",
            target: 100,
            targetDate: targetDate,
            saved: 60,
            remaining: 40,
            percent: 60,
            status: status,
            monthsLeft: monthsLeft,
            monthly: monthly
        )
    }
}
