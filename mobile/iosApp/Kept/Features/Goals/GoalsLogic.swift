import Foundation

/// The decisions of the savings goals screen, following the web. Pure, so they are tested.
enum GoalsLogic {
    /// What the line under a goal says is left.
    enum Left: Equatable {
        case reached
        case overdue(date: String, missing: Int64)
        /// `month` is "yyyy-MM".
        case monthly(Int64, month: String)
        case toGo(Int64, by: String?)
    }

    nonisolated static func left(_ goal: GoalsPage.Goal) -> Left {
        if goal.status == "reached" { return .reached }
        if goal.status == "overdue", let date = goal.targetDate {
            return .overdue(date: date, missing: goal.remaining)
        }
        if let date = goal.targetDate, let monthly = goal.monthly, goal.monthsLeft != 1 {
            return .monthly(monthly, month: String(date.prefix(7)))
        }
        return .toGo(goal.remaining, by: goal.targetDate)
    }

    nonisolated static func sentence(
        _ left: Left,
        money: (Int64) -> String,
        date: (String) -> String,
        month: (String) -> String
    ) -> String {
        switch left {
        case .reached:
            return "Reached"
        case let .overdue(due, missing):
            return "Was due on " + date(due) + ", " + money(missing) + " missing"
        case let .monthly(amount, until):
            return money(amount) + " a month until " + month(until)
        case let .toGo(amount, due):
            let by: String = due.map { " by " + date($0) } ?? ""
            return money(amount) + " to go" + by
        }
    }

    nonisolated static func accountName(_ goal: GoalsPage.Goal) -> String {
        goal.accountArchived == true ? goal.accountName + " (archived)" : goal.accountName
    }

    /// The accounts of the form. A goal can sit on an account that takes no new ones, such as an archived one.
    nonisolated static func accountOptions(
        _ accounts: [GoalsPage.Account],
        editing goal: GoalsPage.Goal?
    ) -> [GoalsPage.Account] {
        guard let goal, !accounts.contains(where: { $0.id == goal.accountId }) else { return accounts }
        let own = GoalsPage.Account(id: goal.accountId, name: accountName(goal), currency: goal.currency)
        return accounts + [own]
    }

    nonisolated static func freeSentence(_ account: GoalsPage.Account, money: (Int64) -> String) -> String? {
        guard let free = account.free else { return nil }
        let joint = account.joint == true ? ". The whole balance counts, not only your share." : ""
        return money(free) + " not yet used by a goal" + joint
    }

    nonisolated static func sharesAccount(_ goals: [GoalsPage.Goal]) -> Bool {
        Set(goals.map(\.accountId)).count < goals.count
    }

    /// The fields of `create`, and with `id` those of `update`.
    nonisolated static func form(
        id: String?,
        name: String,
        accountId: String,
        target: String,
        targetDate: String
    ) -> FormFields {
        var form = FormFields()
        form.set("id", id)
        form.set("name", name)
        form.set("accountId", accountId)
        form.set("target", target)
        form.set("targetDate", targetDate)
        return form
    }
}
