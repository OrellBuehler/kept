import Foundation

/// What the widgets show: the few figures the app takes out of the pages it loads. The app writes it, the widget
/// extension reads it (`WidgetStore`); this folder is compiled into both.
struct WidgetSnapshot: Codable, Sendable, Equatable {
    /// The id of the user it belongs to.
    let owner: String
    var localeTag = "en-GB"
    var defaultCurrency = ""
    /// "Blur amounts" in Kept's preferences.
    var hideAmounts = false
    var overview: Overview?
    var budgets: Budgets?

    /// From the overview page.
    struct Overview: Codable, Sendable, Equatable {
        let loadedAt: Date
        /// The open bills that are due next, soonest first. Overdue ones are only counted.
        let bills: [Bill]
        let overdue: Int
        /// What can be spent now, at the user's share.
        let available: [Money]
    }

    struct Bill: Codable, Sendable, Equatable, Identifiable {
        let id: String
        let name: String
        /// Minor units; nil when the bill has no amount yet.
        let remaining: Int64?
        let currency: String
        /// YYYY-MM-DD
        let dueDate: String?
    }

    struct Money: Codable, Sendable, Equatable, Identifiable {
        let currency: String
        let amount: Int64
        var id: String { currency }
    }

    /// From the budgets page of the current month.
    struct Budgets: Codable, Sendable, Equatable {
        let loadedAt: Date
        /// YYYY-MM
        let month: String
        let currencies: [Budget]
    }

    struct Budget: Codable, Sendable, Equatable, Identifiable {
        let currency: String
        let budget: Int64
        let spent: Int64
        /// The categories closest to their limit, fullest first.
        let categories: [Category]
        var id: String { currency }
    }

    struct Category: Codable, Sendable, Equatable, Identifiable {
        let id: String
        let name: String
        let budget: Int64
        let spent: Int64
    }

    var formats: Formats { Formats(localeTag: localeTag, hideAmounts: hideAmounts) }

    /// The amounts with the user's own currency first.
    var available: [Money] {
        let all = overview?.available ?? []
        return all.filter { $0.currency == defaultCurrency } + all.filter { $0.currency != defaultCurrency }
    }

    /// The budget to show where there is room for one currency.
    var mainBudget: Budget? {
        let all = budgets?.currencies ?? []
        return all.first { $0.currency == defaultCurrency } ?? all.first
    }
}

/// How full a budget is, from 0 to 1.
func budgetFill(spent: Int64, budget: Int64) -> Double {
    guard budget > 0 else { return spent > 0 ? 1 : 0 }
    return min(max(Double(spent) / Double(budget), 0), 1)
}

/// Where a tap on a widget leads. The system hands these addresses to the app; no other app can open them.
enum WidgetLink: Sendable, Equatable {
    case overview, bills, budgets
    case bill(String)

    private static let scheme = "ch.orellbuehler.kept.widgets"

    var url: URL? {
        URL(string: "\(Self.scheme)://open\(webPath)")
    }

    var webPath: String {
        switch self {
        case .overview: return "/"
        case .bills: return "/bills"
        case .budgets: return "/budgets"
        case let .bill(id): return "/bills/\(id)"
        }
    }

    init?(url: URL) {
        guard url.scheme == Self.scheme else { return nil }
        let parts = url.path.split(separator: "/").map(String.init)
        switch (parts.first ?? "", parts.count) {
        case ("", 0): self = .overview
        case ("bills", 1): self = .bills
        case ("bills", 2): self = .bill(parts[1])
        case ("budgets", 1): self = .budgets
        default: return nil
        }
    }
}
