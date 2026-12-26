import Foundation

/// An account that goes below zero (`negative`) or below its limit.
struct ForecastRisk: Identifiable {
    let account: ForecastPage.Account
    let date: String
    /// The balance on `date`.
    let balance: Int64
    let negative: Bool
    /// `date` is the first day of the forecast.
    let today: Bool
    /// The balance is already below before anything moves.
    let already: Bool
    var id: String { account.accountId }
}

/// Money of a currency that no account takes.
struct ForecastUncounted: Identifiable {
    let currency: String
    let bills: Int
    let planned: Int
    let outflow: Int64
    let inflow: Int64
    let payers: [ForecastPage.Account]
    var id: String { currency }
}

/// Whether the money lasts, and what the answer leaves out. The web's `ForecastAnswer`.
struct ForecastAnswer {
    enum Tone: Equatable { case danger, warn, unknown, incomplete, ok }

    let tone: Tone
    /// Below zero first, then below a limit, each soonest first. The first one is the headline.
    let risks: [ForecastRisk]
    let uncounted: [ForecastUncounted]
    let suggested: Int
    let unprojected: Int
    /// Accounts that cannot be checked; empty when no account has a balance.
    let withoutBalance: [ForecastPage.Account]
    let hasLimit: Bool
}

/// One line of "Coming up".
struct ForecastComingRow: Identifiable {
    let id: String
    let date: String
    let label: String
    let accountId: String?
    let amount: Int64
    let currency: String
    /// "bill", "planned" or "recurring".
    let source: String
    var ref: String?
    /// The planned payment behind the line, which can be edited and deleted.
    var planned: ForecastPage.Planned?
}

struct ForecastComingUp {
    let rows: [ForecastComingRow]
    /// Planned payments after the period.
    let later: [ForecastComingRow]
    /// Planned payments whose date has passed; they no longer count.
    let past: [ForecastComingRow]
}

extension ForecastLogic {
    /// Rows of "Coming up" shown before "Show all".
    static let comingUpPreview = 8

    nonisolated static func answer(_ page: ForecastPage) -> ForecastAnswer {
        let forecast = page.forecast
        let accounts = forecast.accounts
        let negative = negativeRisks(accounts, from: forecast.from)
        let underLimit = limitRisks(accounts, from: forecast.from)
        let uncounted = uncounted(forecast)
        let withoutBalance = accounts.filter { !$0.hasBalance }
        let noBalances = withoutBalance.count == accounts.count
        let unprojected = forecast.unprojectedBills.noDueDate + forecast.unprojectedBills.noAmount
        let tone: ForecastAnswer.Tone
        if !negative.isEmpty {
            tone = .danger
        } else if !underLimit.isEmpty {
            tone = .warn
        } else if noBalances {
            tone = .unknown
        } else if !uncounted.isEmpty || unprojected > 0 || !withoutBalance.isEmpty {
            tone = .incomplete
        } else {
            tone = .ok
        }
        return ForecastAnswer(
            tone: tone,
            risks: negative + underLimit,
            uncounted: uncounted,
            suggested: page.suggestedRecurring ?? 0,
            unprojected: unprojected,
            withoutBalance: noBalances ? [] : withoutBalance,
            hasLimit: accounts.contains { ($0.threshold ?? 0) != 0 }
        )
    }

    private nonisolated static func negativeRisks(_ accounts: [ForecastPage.Account], from: String) -> [ForecastRisk] {
        var risks: [ForecastRisk] = []
        for account in accounts {
            guard let date = account.negativeDate else { continue }
            let balance = account.points.first { $0.date == date }?.balance ?? account.lowest.balance
            risks.append(
                ForecastRisk(
                    account: account,
                    date: date,
                    balance: balance,
                    negative: true,
                    today: date == from,
                    already: account.startBalance < 0
                )
            )
        }
        return risks.sorted { $0.date < $1.date }
    }

    private nonisolated static func limitRisks(_ accounts: [ForecastPage.Account], from: String) -> [ForecastRisk] {
        var risks: [ForecastRisk] = []
        for account in accounts where account.negativeDate == nil {
            guard let warning = account.warning else { continue }
            risks.append(
                ForecastRisk(
                    account: account,
                    date: warning.date,
                    balance: warning.balance,
                    negative: false,
                    today: warning.date == from,
                    already: account.startBalance < warning.limit
                )
            )
        }
        return risks.sorted { $0.date < $1.date }
    }

    private nonisolated static func uncounted(_ forecast: ForecastPage.Forecast) -> [ForecastUncounted] {
        forecast.unassigned.map { row in
            let bills = forecast.items.filter {
                $0.accountId == nil && $0.source == "bill" && $0.currency == row.currency
            }.count
            return ForecastUncounted(
                currency: row.currency,
                bills: bills,
                planned: max(row.count - bills, 0),
                outflow: row.outflow,
                inflow: row.inflow,
                payers: forecast.accounts.filter { $0.currency == row.currency }
            )
        }
    }

    /// "goes below zero on 3 May", "is below your limit today".
    nonisolated static func riskPhrase(_ risk: ForecastRisk, date: (String) -> String) -> String {
        let future: String = risk.negative ? "goes below zero" : "drops below your limit"
        if !risk.today { return future + " on " + date(risk.date) }
        let now: String = risk.negative ? "is below zero" : "is below your limit"
        return (risk.already ? now : future) + " today"
    }

    nonisolated static func headline(_ answer: ForecastAnswer, days: Int, date: (String) -> String) -> String {
        if let risk = answer.risks.first { return risk.account.name + " " + riskPhrase(risk, date: date) }
        switch answer.tone {
        case .unknown: return "No balances yet"
        case .incomplete:
            return "Nothing counted so far goes below zero" + (answer.hasLimit ? " or your limit" : "")
        default: return "You stay covered for the next \(days) days"
        }
    }

    /// The balance behind a risk; the first one belongs to the headline.
    nonisolated static func riskLine(
        _ risk: ForecastRisk,
        first: Bool,
        date: (String) -> String,
        money: (Int64, String) -> String
    ) -> String {
        var amount: String = money(risk.balance, risk.account.currency)
        if !risk.negative {
            let limit: String = money(risk.account.warning?.limit ?? 0, risk.account.currency)
            amount += " (limit " + limit + ")"
        }
        let lead: String = first ? "Balance that day" : risk.account.name + " " + riskPhrase(risk, date: date)
        return lead + ": " + amount
    }

    /// "1 bill and 2 planned payments (…) are not counted: no account chosen."
    nonisolated static func uncountedText(_ row: ForecastUncounted, money: (Int64, String) -> String) -> String {
        var what: [String] = []
        if row.bills > 0 { what.append(DashboardLogic.plural(row.bills, "bill")) }
        if row.planned > 0 { what.append(DashboardLogic.plural(row.planned, "planned payment")) }
        var sums: [String] = []
        if row.outflow != 0 { sums.append(money(row.outflow, row.currency)) }
        if row.outflow == 0 || row.inflow != 0 {
            let sign: String = row.inflow > 0 ? "+" : ""
            sums.append(sign + money(row.inflow, row.currency))
        }
        let verb: String = row.bills + row.planned == 1 ? "is" : "are"
        let why: String = row.payers.isEmpty ? "there is no \(row.currency) account" : "no account chosen"
        let subject: String = what.joined(separator: " and ") + " (" + sums.joined(separator: ", ") + ")"
        return subject + " " + verb + " not counted: " + why + "."
    }

    /// The mark of an account at risk.
    nonisolated static func badge(_ account: ForecastPage.Account) -> String? {
        if account.negativeDate != nil { return "Below zero" }
        return account.warning == nil ? nil : "Below limit"
    }

    nonisolated static func unprojectedText(_ count: Int) -> String {
        let verb: String = count == 1 ? "is" : "are"
        return DashboardLogic.plural(count, "bill") + " " + verb + " not counted: no due date or amount."
    }

    /// Accounts that something happens to, the ones at risk first, and the quiet rest.
    nonisolated static func accountGroups(
        _ forecast: ForecastPage.Forecast
    ) -> (changing: [ForecastPage.Account], quiet: [ForecastPage.Account]) {
        let moving = Set(forecast.items.compactMap(\.accountId))
        var risky: [ForecastPage.Account] = []
        var warned: [ForecastPage.Account] = []
        var moved: [ForecastPage.Account] = []
        var quiet: [ForecastPage.Account] = []
        for account in forecast.accounts {
            if account.negativeDate != nil {
                risky.append(account)
            } else if account.warning != nil {
                warned.append(account)
            } else if moving.contains(account.accountId) {
                moved.append(account)
            } else {
                quiet.append(account)
            }
        }
        return (risky + warned + moved, quiet)
    }

    nonisolated static func comingUp(
        _ items: [ForecastPage.Item],
        planned: [ForecastPage.Planned]
    ) -> ForecastComingUp {
        var byId: [String: ForecastPage.Planned] = [:]
        for item in planned { byId[item.id] = item }
        var rows: [ForecastComingRow] = []
        for (index, item) in items.enumerated() {
            var own: ForecastPage.Planned?
            if item.source == "planned", let ref = item.ref { own = byId[ref] }
            rows.append(
                ForecastComingRow(
                    // A recurring series has several items with the same ref.
                    id: "\(item.source)-\(item.ref ?? "")-\(index)",
                    date: own?.date ?? item.date,
                    label: item.label,
                    accountId: item.accountId,
                    amount: item.amount,
                    currency: item.currency,
                    source: item.source,
                    ref: item.ref,
                    planned: own
                )
            )
        }
        rows.sort { $0.date < $1.date }
        let shown = Set(rows.compactMap { $0.planned?.id })
        return ForecastComingUp(
            rows: rows,
            later: planned.filter { $0.over != true && !shown.contains($0.id) }.map(plannedRow),
            past: planned.filter { $0.over == true }.map(plannedRow)
        )
    }

    private nonisolated static func plannedRow(_ item: ForecastPage.Planned) -> ForecastComingRow {
        ForecastComingRow(
            id: item.id,
            date: item.date,
            label: item.label,
            accountId: item.accountId,
            amount: item.amount,
            currency: item.currency,
            source: "planned",
            ref: item.id,
            planned: item
        )
    }
}
