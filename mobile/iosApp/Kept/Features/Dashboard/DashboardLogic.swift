import Foundation

/// One row of "Needs attention".
struct DashboardAttention: Identifiable, Sendable {
    enum Kind: Equatable, Sendable {
        case lowBalance(name: String, date: String)
        case overdue(count: Int, withoutAmount: Int)
        case cancel(name: String, date: String, days: Int)
        case transfers(name: String, count: Int)
        case matches(Int)
        case unlinked(Int)
        case stale(name: String, note: String)
        case empty(name: String, spending: Bool)
    }

    enum Target: Equatable, Sendable {
        case forecast, bills, importFiles, recurring
        case account(String)
    }

    let id: String
    let kind: Kind
    let target: Target
    var amounts: [Dashboard.Money] = []
    /// A stale account with an import can be confirmed as up to date.
    var checkable: String?
}

/// A step of the first steps of an empty account.
struct DashboardStartStep: Identifiable, Equatable, Sendable {
    enum Kind: Sendable { case account, data, bill }

    let kind: Kind
    let done: Bool
    var id: Kind { kind }
}

enum DashboardLogic {
    /// Rows of the attention list shown before "Show more", when there are more than one above that.
    static let attentionLimit = 3
    /// Categories of the month shown before "Show all".
    static let topCategories = 5

    /// True once an account has something to show. Until then the overview shows the first steps.
    nonisolated static func isStarted(_ accounts: [Dashboard.Account]) -> Bool {
        accounts.contains { $0.noData != true || $0.balance != 0 }
    }

    /// Why an account counts as out of date.
    nonisolated static func staleText(_ account: Dashboard.Account, today: String) -> String {
        if let imported = account.lastImportAt, let days = account.staleDays {
            let prefix = (account.lastCheckedAt ?? 0) > imported ? "last checked " : "last import "
            return prefix + plural(days, "day") + " ago"
        }
        if let snapshot = account.lastSnapshotDate, let days = daysBetween(snapshot, today) {
            return "last balance " + plural(days, "day") + " ago"
        }
        return "no recent data"
    }

    nonisolated static func daysBetween(_ from: String, _ to: String) -> Int? {
        guard let start = Formats.parseDate(from), let end = Formats.parseDate(to) else { return nil }
        return Int((end.timeIntervalSince(start) / 86400).rounded())
    }

    nonisolated static func plural(_ count: Int, _ one: String) -> String {
        count == 1 ? "\(count) \(one)" : "\(count) \(one)s"
    }

    /// The web's `Attention` list, in its order. `includeEmpty` is off while the first steps are shown.
    nonisolated static func attention(_ page: DashboardPage, includeEmpty: Bool) -> [DashboardAttention] {
        var items = page.forecastAlerts.map { alert in
            DashboardAttention(
                id: "forecast-" + alert.accountId,
                kind: .lowBalance(name: alert.name, date: alert.date),
                target: .forecast,
                amounts: [Dashboard.Money(currency: alert.currency, amount: alert.balance)]
            )
        }
        items += billItems(page.dashboard, deadlines: page.cancelDeadlines ?? [], transfers: page.needsAmount)
        items += accountItems(page.dashboard.accounts, today: page.today, includeEmpty: includeEmpty)
        return items
    }

    private nonisolated static func billItems(
        _ dashboard: Dashboard,
        deadlines: [DashboardPage.CancelDeadline],
        transfers: [DashboardPage.NeedsAmount]
    ) -> [DashboardAttention] {
        var items: [DashboardAttention] = []
        let overdue = dashboard.bills.overdue
        if overdue.count > 0 {
            let totals = overdue.totals ?? []
            items.append(
                DashboardAttention(
                    id: "overdue",
                    kind: .overdue(count: overdue.count, withoutAmount: overdue.openAmountCount ?? 0),
                    target: .bills,
                    amounts: totals.filter { $0.amount != 0 || totals.count == 1 }
                )
            )
        }
        items += deadlines.map { deadline in
            DashboardAttention(
                id: "cancel-" + deadline.seriesId,
                kind: .cancel(name: deadline.name, date: deadline.cancelBy, days: deadline.inDays),
                target: .recurring
            )
        }
        var targets: [String] = []
        for transfer in transfers {
            let target = transfer.targetAccountId ?? transfer.sourceAccountId
            if !targets.contains(target) { targets.append(target) }
        }
        for target in targets {
            let own = transfers.filter { ($0.targetAccountId ?? $0.sourceAccountId) == target }
            items.append(
                DashboardAttention(
                    id: "transfer-" + target,
                    kind: .transfers(name: own.first?.targetAccountName ?? "", count: own.count),
                    target: .account(target)
                )
            )
        }
        let matches = dashboard.bills.unmatchedSuggestions ?? 0
        if matches > 0 {
            items.append(DashboardAttention(id: "matches", kind: .matches(matches), target: .bills))
        }
        // The counts cannot be paired up, so this only shows when there is more than the matches explain.
        if dashboard.unmatched.count > matches {
            items.append(DashboardAttention(id: "unmatched", kind: .unlinked(dashboard.unmatched.count), target: .bills))
        }
        return items
    }

    private nonisolated static func accountItems(
        _ accounts: [Dashboard.Account],
        today: String,
        includeEmpty: Bool
    ) -> [DashboardAttention] {
        var items: [DashboardAttention] = []
        for account in accounts where account.stale && account.noData != true {
            let byBalance = account.lastImportAt == nil && account.lastSnapshotDate != nil
            var item = DashboardAttention(
                id: "stale-" + account.id,
                kind: .stale(name: account.name, note: staleText(account, today: today)),
                target: byBalance ? .account(account.id) : .importFiles
            )
            if account.lastImportAt != nil { item.checkable = account.id }
            items.append(item)
        }
        if !includeEmpty { return items }
        for account in accounts where account.noData == true && account.balance == 0 {
            let spending = AccountsLogic.isSpending(account.type)
            items.append(
                DashboardAttention(
                    id: "empty-" + account.id,
                    kind: .empty(name: account.name, spending: spending),
                    target: spending ? .importFiles : .account(account.id)
                )
            )
        }
        return items
    }

    /// The sentence of a row; `date` formats a day.
    nonisolated static func text(_ kind: DashboardAttention.Kind, date: (String) -> String) -> String {
        switch kind {
        case let .lowBalance(name, day):
            return name + " below zero on " + date(day)
        case let .overdue(count, withoutAmount):
            let base = plural(count, "bill") + " overdue"
            return withoutAmount > 0 ? base + " (\(withoutAmount) without amount)" : base
        case let .cancel(name, day, days):
            return "Cancel \(name) by \(date(day)), \(RecurringLogic.daysAhead(days))"
        case let .transfers(name, count):
            let verb = count == 1 ? "needs" : "need"
            return "\(plural(count, "transfer")) to \(name) \(verb) the amount received"
        case let .matches(count):
            return plural(count, "payment") + " to link to a bill"
        case let .unlinked(count):
            let verb = count == 1 ? "isn't" : "aren't"
            return "\(plural(count, "payment")) with a QR reference \(verb) linked to a bill"
        case let .stale(name, note):
            return name + ": " + note
        case let .empty(name, spending):
            return name + (spending ? " has no payments or balance yet" : " has no balance yet")
        }
    }

    /// The word at the end of a row without an amount.
    nonisolated static func actionWord(_ kind: DashboardAttention.Kind) -> String? {
        switch kind {
        case .transfers: return "Enter"
        case .matches: return "Review"
        case .unlinked: return "Check"
        case let .empty(_, spending): return spending ? "Import statement" : "Enter balance"
        case .lowBalance, .overdue, .cancel, .stale: return nil
        }
    }

    /// How many rows are shown; one row too many is shown rather than folded.
    nonisolated static func attentionShown(_ count: Int, expanded: Bool) -> Int {
        expanded || count <= attentionLimit + 1 ? count : attentionLimit
    }

    /// When an upcoming bill is due; `date` formats a day.
    nonisolated static func dueText(_ bill: Dashboard.Bills.Upcoming, date: (String) -> String) -> String {
        guard let day = bill.dueDate else { return "No due date" }
        guard let days = bill.dueInDays else { return "Due " + date(day) }
        if days == 0 { return "Due today" }
        if days == 1 { return "Due tomorrow" }
        return "Due in \(days) days, \(date(day))"
    }

    nonisolated static func startSteps(_ dashboard: Dashboard) -> [DashboardStartStep] {
        let bills = dashboard.bills
        let hasBill = !bills.upcoming.isEmpty || bills.overdue.count > 0 || bills.dueSoon.count > 0
            || bills.awaitingRefund.count > 0
        return [
            DashboardStartStep(kind: .account, done: !dashboard.accounts.isEmpty),
            DashboardStartStep(kind: .data, done: isStarted(dashboard.accounts)),
            DashboardStartStep(kind: .bill, done: hasBill),
        ]
    }

    /// What the "Available now" figure leaves out.
    nonisolated static func notCounted(_ dashboard: Dashboard) -> [String] {
        let reasons = (dashboard.liquidity ?? []).flatMap(\.excluded).map(\.reason)
        var names: [String] = []
        if !(dashboard.invested ?? []).isEmpty { names.append("securities") }
        if reasons.contains("pension") { names.append("pension and pillar 3a accounts") }
        if reasons.contains("investment_cash") { names.append("cash in investment accounts") }
        if dashboard.accounts.contains(where: { !AccountsLogic.isSpending($0.type) }) {
            names.append("property, mortgages and loans")
        }
        return names
    }

    /// The money available now; nil when it says nothing beyond the net worth `value`.
    nonisolated static func availableNow(_ liquidity: Dashboard.Liquidity?, value: Int64, share: Bool) -> Int64? {
        guard let liquidity else { return nil }
        let now = share ? liquidity.now.shareBalance : liquidity.now.balance
        return now != value || !liquidity.ladder.isEmpty ? now : nil
    }

    /// The gain as a fraction of what was paid; nil without a cost to compare with.
    nonisolated static func gainFraction(gain: Int64, value: Int64) -> Double? {
        let cost = value - gain
        return cost <= 0 ? nil : Double(gain) / Double(cost)
    }

    /// The share of a category's bar, never invisible.
    nonisolated static func barFraction(_ spent: Int64, of total: Int64) -> Double {
        total <= 0 ? 1 : max(Double(spent) / Double(total), 0.02)
    }

    /// By institution (accounts without one last), then by name.
    nonisolated static func sorted(_ accounts: [Dashboard.Account]) -> [Dashboard.Account] {
        accounts.sorted { first, second in
            let a = first.institution?.name
            let b = second.institution?.name
            if a == b { return first.name.localizedCaseInsensitiveCompare(second.name) == .orderedAscending }
            guard let a else { return false }
            guard let b else { return true }
            return a.localizedCaseInsensitiveCompare(b) == .orderedAscending
        }
    }

    /// The payments behind a row of the spending by category; nil for a month that is not one.
    nonisolated static func paymentsQuery(
        _ item: Dashboard.Spending.Item,
        currency: String,
        month: String
    ) -> [String: String]? {
        guard let range = PaymentsLogic.monthRange(month) else { return nil }
        // What has no category is listed across currencies, money out only.
        if item.categoryId == nil {
            return PaymentsLogic.linkQuery(categoryId: nil, currency: nil, from: range.from, to: range.to, direction: "out")
        }
        return PaymentsLogic.linkQuery(categoryId: item.categoryId, currency: currency, from: range.from, to: range.to)
    }
}
