import Foundation

/// `GET pages/budgets`. Amounts are minor units of the currency of the group they sit in.
struct BudgetsPage: Decodable, Sendable {
    let month: String
    /// "share" or "total": how spending on shared accounts is counted.
    let basis: String
    let hasShared: Bool
    let currentMonth: String
    let previousMonth: String
    let nextMonth: String
    let report: Report
    let categories: [Category]
    let currencies: [String]

    struct Report: Decodable, Sendable {
        let month: String
        let currencies: [CurrencyReport]
    }

    /// The monthly budgets of a currency, with the yearly ones apart.
    struct CurrencyReport: Decodable, Sendable, Identifiable {
        let currency: String
        let rows: [Row]
        let unbudgeted: [Unbudgeted]
        let totalBudget: Int64
        let totalSpent: Int64
        /// Spent is from January to the end of the month; nil from older servers, which only know monthly budgets.
        let yearly: Budgets?
        var id: String { currency }

        var monthly: Budgets { Budgets(rows: rows, totalBudget: totalBudget, totalSpent: totalSpent) }
    }

    /// The budgets of one period.
    struct Budgets: Decodable, Sendable {
        let rows: [Row]
        let totalBudget: Int64
        let totalSpent: Int64
    }

    /// What the amount of a budget is for; the raw value is what the form sends.
    enum Period: String, Sendable, CaseIterable {
        case month, year
    }

    struct Row: Decodable, Sendable, Identifiable {
        let budgetId: String
        let categoryId: String
        let categoryName: String
        let parentName: String?
        let color: String?
        let icon: String?
        let budget: Int64
        let spent: Int64
        let remaining: Int64
        let over: Bool
        var id: String { budgetId }
    }

    struct Unbudgeted: Decodable, Sendable, Identifiable {
        let categoryId: String
        let categoryName: String
        let parentName: String?
        let color: String?
        let icon: String?
        let spent: Int64
        var id: String { categoryId }
    }

    struct Category: Decodable, Sendable, Identifiable {
        let id: String
        let name: String
        let parentId: String?
        let kind: String
        let color: String?
        let icon: String?
    }
}

enum BudgetsLogic {
    /// "Parent / Child" for a subcategory, otherwise the name.
    nonisolated static func categoryLabel(_ category: BudgetsPage.Category, in all: [BudgetsPage.Category]) -> String {
        guard let parentId = category.parentId else { return category.name }
        for candidate in all where candidate.id == parentId {
            return candidate.name + " / " + category.name
        }
        return category.name
    }

    /// How much of the budget is used, 0 when the budget is not positive.
    nonisolated static func fraction(spent: Int64, budget: Int64) -> Double {
        if budget <= 0 { return 0 }
        return Double(spent) / Double(budget)
    }

    /// The budgets closest to or furthest over their limit first.
    nonisolated static func closestToLimit(_ rows: [BudgetsPage.Row]) -> [BudgetsPage.Row] {
        return rows.sorted { left, right in
            fraction(spent: left.spent, budget: left.budget) > fraction(spent: right.spent, budget: right.budget)
        }
    }

    /// The first expense category without a budget in this currency (in any when `currency` is empty), for a new one.
    nonisolated static func unusedCategory(
        _ report: BudgetsPage.Report,
        categories: [BudgetsPage.Category],
        currency: String
    ) -> String? {
        var used: Set<String> = []
        for group in report.currencies where currency.isEmpty || group.currency == currency {
            used.formUnion(group.rows.map { $0.categoryId })
            used.formUnion((group.yearly?.rows ?? []).map { $0.categoryId })
        }
        return categories.first(where: { !used.contains($0.id) })?.id
    }

    /// The name of a budget row: "Food / Groceries" for a subcategory.
    nonisolated static func rowName(category: String, parent: String?) -> String {
        if let parent, !parent.isEmpty { return parent + " / " + category }
        return category
    }

    /// Whether the server knows yearly budgets. Without any budget there is no telling, so they are offered.
    nonisolated static func hasPeriods(_ report: BudgetsPage.Report) -> Bool {
        report.currencies.isEmpty || report.currencies.contains { $0.yearly != nil }
    }

    /// The subcategories a monthly budget leaves out because they have one of the `yearly` budgets.
    nonisolated static func leftOut(_ row: BudgetsPage.Row, yearly: [BudgetsPage.Row]) -> String {
        guard row.parentName == nil else { return "" }
        let names = yearly.filter { $0.parentName == row.categoryName }.map { $0.categoryName }
        return names.joined(separator: ", ")
    }

    /// The payments behind a budget row, of the month or from January to its end; nil for a month that is not one.
    nonisolated static func paymentsQuery(
        _ row: BudgetsPage.Row,
        currency: String,
        month: String,
        period: BudgetsPage.Period = .month
    ) -> [String: String]? {
        guard let range = PaymentsLogic.monthRange(month) else { return nil }
        let from: String = period == .year ? String(month.prefix(4)) + "-01-01" : range.from
        return PaymentsLogic.linkQuery(categoryId: row.categoryId, currency: currency, from: from, to: range.to)
    }

    /// The payments behind spending without a budget, where a parent counts its own payments only.
    nonisolated static func paymentsQuery(
        _ item: BudgetsPage.Unbudgeted,
        currency: String,
        month: String
    ) -> [String: String]? {
        guard let range = PaymentsLogic.monthRange(month) else { return nil }
        return PaymentsLogic.linkQuery(
            categoryId: item.categoryId,
            currency: currency,
            from: range.from,
            to: range.to,
            direct: item.parentName == nil
        )
    }
}
