import Foundation

/// Takes what the widgets show out of the JSON of the pages the app loads. Declares only the fields it reads.
enum WidgetPages {
    static let billLimit = 5
    static let categoryLimit = 4

    static func overview(from json: Data, loadedAt: Date) throws -> WidgetSnapshot.Overview {
        let page = try JSONDecoder().decode(DashboardJSON.self, from: json).dashboard
        return WidgetSnapshot.Overview(
            loadedAt: loadedAt,
            bills: page.bills.upcoming.prefix(billLimit).map { bill in
                WidgetSnapshot.Bill(
                    id: bill.id,
                    name: bill.creditorName ?? bill.invoiceNumber ?? "A bill",
                    remaining: bill.remaining,
                    currency: bill.currency,
                    dueDate: bill.dueDate
                )
            },
            overdue: page.bills.overdue.count,
            available: (page.liquidity ?? []).map { entry in
                WidgetSnapshot.Money(currency: entry.currency, amount: entry.now.shareBalance)
            }
        )
    }

    /// Nil for another month than the current one, and for shared accounts counted in full.
    static func budgets(from json: Data, loadedAt: Date) throws -> WidgetSnapshot.Budgets? {
        let page = try JSONDecoder().decode(BudgetsJSON.self, from: json)
        guard page.month == page.currentMonth, page.basis == "share" else { return nil }
        let currencies = page.report.currencies.filter { !$0.rows.isEmpty }
        return WidgetSnapshot.Budgets(loadedAt: loadedAt, month: page.month, currencies: currencies.map(budget))
    }

    private static func budget(_ report: BudgetsJSON.CurrencyReport) -> WidgetSnapshot.Budget {
        let rows = report.rows.sorted { left, right in
            fullness(left) > fullness(right)
        }
        return WidgetSnapshot.Budget(
            currency: report.currency,
            budget: report.totalBudget,
            spent: report.totalSpent,
            categories: rows.prefix(categoryLimit).map { row in
                WidgetSnapshot.Category(id: row.budgetId, name: row.categoryName, budget: row.budget, spent: row.spent)
            }
        )
    }

    private static func fullness(_ row: BudgetsJSON.Row) -> Double {
        guard row.budget > 0 else { return row.spent > 0 ? .infinity : 0 }
        return Double(row.spent) / Double(row.budget)
    }
}

private struct DashboardJSON: Decodable {
    let dashboard: Dashboard

    struct Dashboard: Decodable {
        let bills: Bills
        let liquidity: [Liquidity]?
    }

    struct Bills: Decodable {
        let overdue: Overdue
        let upcoming: [Bill]
    }

    struct Overdue: Decodable {
        let count: Int
    }

    struct Bill: Decodable {
        let id: String
        let creditorName: String?
        let invoiceNumber: String?
        let remaining: Int64?
        let currency: String
        let dueDate: String?
    }

    struct Liquidity: Decodable {
        let currency: String
        let now: Now
    }

    struct Now: Decodable {
        let shareBalance: Int64
    }
}

private struct BudgetsJSON: Decodable {
    let month: String
    let currentMonth: String
    let basis: String
    let report: Report

    struct Report: Decodable {
        let currencies: [CurrencyReport]
    }

    struct CurrencyReport: Decodable {
        let currency: String
        let totalBudget: Int64
        let totalSpent: Int64
        let rows: [Row]
    }

    struct Row: Decodable {
        let budgetId: String
        let categoryName: String
        let budget: Int64
        let spent: Int64
    }
}
