import Foundation

/// `GET pages/recurring`. Amounts are minor units; payments are negative, income positive.
struct RecurringPage: Decodable, Sendable {
    let series: [Series]
    let totals: [Total]
    /// How many days before a cancel-by date the reminder comes; nil from a server that knows no such dates.
    let cancelByDays: Int?

    struct Series: Decodable, Sendable, Identifiable {
        let id: String
        /// "suggested", "confirmed" or "dismissed".
        let status: String
        let name: String
        let counterpartyIban: String?
        /// "weekly", "monthly", "quarterly" or "yearly".
        let cadence: String
        let currency: String
        let amount: Int64
        let annualCost: Int64
        let monthlyCost: Int64
        let firstDate: String
        let lastDate: String
        let lastAmount: Int64
        let occurrences: Int
        let nextExpected: String
        let overdue: Bool
        /// nil from older servers.
        let accountClosed: Bool?
        let priceChange: PriceChange?
        /// The last day to cancel, if the user entered one.
        let cancelBy: String?
        /// 0 on the last day, negative once it has passed.
        let cancelInDays: Int?
    }

    struct PriceChange: Decodable, Sendable {
        let previous: Int64
        let latest: Int64
        let delta: Int64
    }

    struct Total: Decodable, Sendable, Identifiable {
        let currency: String
        let outflowMonthly: Int64
        let outflowAnnual: Int64
        let inflowMonthly: Int64
        let inflowAnnual: Int64
        var id: String { currency }
    }
}

enum RecurringLogic {
    nonisolated static let cadences: [String] = ["weekly", "monthly", "quarterly", "yearly"]

    nonisolated static func cadenceLabel(_ cadence: String) -> String {
        switch cadence {
        case "weekly": return "Weekly"
        case "monthly": return "Monthly"
        case "quarterly": return "Quarterly"
        case "yearly": return "Yearly"
        default: return cadence
        }
    }

    nonisolated static func series(_ all: [RecurringPage.Series], status: String) -> [RecurringPage.Series] {
        all.filter { $0.status == status }
    }

    /// Confirmed series that are money out (`outgoing`) or money in.
    nonisolated static func confirmed(_ all: [RecurringPage.Series], outgoing: Bool) -> [RecurringPage.Series] {
        all.filter { $0.status == "confirmed" && ($0.amount < 0) == outgoing }
    }

    /// What stands in place of the next date when the account of a series is archived.
    nonisolated static func archivedText(_ status: String) -> String {
        status == "confirmed" ? "account archived, not counted" : "account archived"
    }

    /// Whether to ask for a cancel-by date: for what the user pays, on a server that knows such dates.
    nonisolated static func asksCancelBy(_ series: RecurringPage.Series, cancelByDays: Int?) -> Bool {
        cancelByDays != nil && (series.amount < 0 || series.cancelBy != nil)
    }

    /// The date is near enough for a warning: the reminder is out and it has not passed.
    nonisolated static func cancelSoon(_ series: RecurringPage.Series, cancelByDays: Int?) -> Bool {
        guard let days = series.cancelInDays else { return false }
        return days >= 0 && days <= (cancelByDays ?? 0)
    }

    /// The line about the cancel-by date; `date` formats a day.
    nonisolated static func cancelText(_ series: RecurringPage.Series, date: (String) -> String) -> String? {
        guard series.status != "dismissed", let day = series.cancelBy, let days = series.cancelInDays else { return nil }
        if days < 0 { return "Could be cancelled until " + date(day) }
        return "Cancel by " + date(day) + ", " + daysAhead(days)
    }

    /// "today", "tomorrow" or "in 5 days".
    nonisolated static func daysAhead(_ days: Int) -> String {
        switch days {
        case 0: return "today"
        case 1: return "tomorrow"
        default: return "in \(days) days"
        }
    }

    /// The text of the amount field: positive, the series keeps its direction.
    nonisolated static func amountText(_ amount: Int64, _ currency: String) -> String {
        let magnitude = amount < 0 ? -amount : amount
        return Formats.amountInput(magnitude, currency)
    }
}
