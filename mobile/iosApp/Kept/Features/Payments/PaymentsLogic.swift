import Foundation

struct PaymentsSortOption: Identifiable {
    let value: String
    let label: String
    var id: String { value }
}

/// Pure helpers of the payments screen (no UI, no state), so tests can call them.
enum PaymentsLogic {
    /// The query value of the category filter that means "no category".
    static let uncategorized = "uncategorized"

    static let sorts: [PaymentsSortOption] = [
        PaymentsSortOption(value: "date", label: "Date"),
        PaymentsSortOption(value: "amount", label: "Amount"),
        PaymentsSortOption(value: "counterparty", label: "Counterparty"),
        PaymentsSortOption(value: "account", label: "Account"),
    ]

    /// The query keys the filter sheet and "Clear" set; the search text `q` is handled by the search field.
    static let filterKeys = ["account", "category", "uncategorized", "direction", "from", "to", "min", "max"]

    /// The `account` query value for the selected ids: comma-joined in the accounts' own order, "" for none.
    static func accountQuery(selected: Set<String>, order: [String]) -> String {
        return order.filter { selected.contains($0) }.joined(separator: ",")
    }

    /// The query changes that drop every filter and the search, keeping the sort.
    static var clearChanges: [String: String] {
        var changes: [String: String] = ["q": ""]
        for key in filterKeys { changes[key] = "" }
        return changes
    }

    static func title(_ transaction: PaymentsPage.Tx) -> String {
        if let name = transaction.counterpartyName, !name.isEmpty { return name }
        if let description = transaction.description, !description.isEmpty { return description }
        return "No description"
    }

    /// The description under the counterparty, when both exist.
    static func subtitle(_ transaction: PaymentsPage.Tx) -> String? {
        guard let name = transaction.counterpartyName, !name.isEmpty else { return nil }
        guard let description = transaction.description, !description.isEmpty else { return nil }
        return description
    }

    static func countText(_ count: Int) -> String {
        return count == 1 ? "1 payment" : "\(count) payments"
    }

    static func sourceLabel(_ source: String) -> String {
        if source == "bill" { return "Bill" }
        if source == "planned" { return "Planned" }
        return source
    }

    /// "Parent / Child" for subcategories, otherwise the name.
    static func categoryLabel(_ category: PaymentsPage.Category, _ all: [PaymentsPage.Category]) -> String {
        if let parentId = category.parentId, let parent = all.first(where: { $0.id == parentId }) {
            return parent.name + " / " + category.name
        }
        return category.name
    }

    static func sortedCategories(_ all: [PaymentsPage.Category]) -> [PaymentsPage.Category] {
        return all.sorted { left, right in
            categoryLabel(left, all).localizedCaseInsensitiveCompare(categoryLabel(right, all)) == .orderedAscending
        }
    }

    static func accountLabel(_ account: PaymentsPage.Account) -> String {
        return account.archived ? account.name + " (archived)" : account.name
    }

    /// The value of the filter sheet's category picker for what the server echoed: "" (any), "uncategorized" or an id.
    static func categorySelection(_ filters: PaymentsPage.Filters) -> String {
        if !filters.category.isEmpty { return filters.category }
        return filters.uncategorized ? uncategorized : ""
    }

    /// The query changes for the category picker's value.
    static func categoryQuery(_ selection: String) -> [String: String] {
        if selection == uncategorized { return ["category": "", "uncategorized": "true"] }
        return ["category": selection, "uncategorized": ""]
    }

    /// One short phrase per active filter, for the line under the list's header.
    static func activeFilters(_ page: PaymentsPage, formats: Formats) -> [String] {
        let filters = page.filters
        var result: [String] = []
        let names = filters.account.compactMap { id in page.accounts.first(where: { $0.id == id })?.name }
        if names.count == 1 {
            result.append(names[0])
        } else if names.count > 1 {
            result.append("\(names.count) accounts")
        }
        if filters.direction == "in" { result.append("Money in") }
        if filters.direction == "out" { result.append("Money out") }
        if filters.uncategorized {
            result.append("Uncategorized")
        } else if let category = page.categories.first(where: { $0.id == filters.category }) {
            result.append(categoryLabel(category, page.categories))
        }
        if !filters.from.isEmpty { result.append("From " + formats.date(filters.from)) }
        if !filters.to.isEmpty { result.append("Until " + formats.date(filters.to)) }
        if !filters.min.isEmpty { result.append("Min " + filters.min) }
        if !filters.max.isEmpty { result.append("Max " + filters.max) }
        if !filters.q.isEmpty { result.append("Search: " + filters.q) }
        return result
    }
}
