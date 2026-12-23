import Foundation

struct PaymentsSortOption: Identifiable {
    let value: String
    let label: String
    var id: String { value }
}

/// A filter only a link from a figure sets, shown as a chip that removes it.
struct PaymentsFilterChip: Identifiable {
    let label: String
    /// The query changes that drop it.
    let changes: [String: String]
    var id: String { label }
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

    /// The query keys of the filters, which "Clear" empties; the search text `q` is handled by the search field.
    static let filterKeys = [
        "account", "category", "uncategorized", "direct", "currency", "transfers", "direction", "from", "to", "min", "max",
    ]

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
        if source == "recurring" { return "Recurring" }
        return source
    }

    /// The query of a link into Payments, as the web's `paymentsQuery` builds it: the list shows what the figure
    /// counted. `categoryId` nil is "no category", `currency` nil a figure across currencies, and `direct` a
    /// category without its subcategories.
    static func linkQuery(
        categoryId: String?,
        currency: String?,
        from: String,
        to: String,
        direction: String? = nil,
        direct: Bool = false
    ) -> [String: String] {
        var query = ["from": from, "to": to]
        if let categoryId {
            query["category"] = categoryId
            query["transfers"] = "false"
        } else {
            // This list leaves transfers out already.
            query["uncategorized"] = "true"
        }
        if direct { query["direct"] = "true" }
        if let currency { query["currency"] = currency }
        if let direction { query["direction"] = direction }
        return query
    }

    /// The chips for the filters that have no field in the filter sheet, in the web's order.
    static func linkChips(_ filters: PaymentsPage.Filters) -> [PaymentsFilterChip] {
        var chips: [PaymentsFilterChip] = []
        if filters.direct == true {
            chips.append(PaymentsFilterChip(label: "Without subcategories", changes: ["direct": ""]))
        }
        if let currency = filters.currency, !currency.isEmpty {
            chips.append(PaymentsFilterChip(label: currency, changes: ["currency": ""]))
        }
        if filters.transfers == false {
            chips.append(PaymentsFilterChip(label: "Without own transfers", changes: ["transfers": ""]))
        }
        return chips
    }

    /// What the totals do with transfers between own accounts.
    static func transfersNote(_ filters: PaymentsPage.Filters) -> String {
        let both = "Transfers between your accounts count on both sides."
        // An older server counts them always and does not send the field.
        guard let transfers = filters.transfers else { return both }
        if filters.uncategorized { return "Transfers between your own accounts need no category and are left out." }
        return transfers ? both : "Transfers between your own accounts are left out."
    }

    /// The first and last day of a month "YYYY-MM"; nil when it is not one.
    static func monthRange(_ month: String) -> (from: String, to: String)? {
        let parts = month.split(separator: "-")
        guard parts.count == 2, let year = Int(parts[0]), let number = Int(parts[1]), (1 ... 12).contains(number) else {
            return nil
        }
        let last = ReportsLogic.daysInMonth(year: year, month: number)
        return (month + "-01", month + "-" + String(last))
    }

    /// The fields of `categorize`; no category clears theirs.
    static func categorizeForm(ids: [String], categoryId: String?) -> FormFields {
        var form = FormFields()
        for id in ids { form.add("transactionId", id) }
        form.set("categoryId", categoryId ?? "")
        return form
    }

    static func categorizedText(_ count: Int, cleared: Bool) -> String {
        let what = countText(count)
        return cleared ? what + " left without a category" : what + " categorized"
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

    /// The query changes for the category picker's value. A category other than `previous` counts its
    /// subcategories again.
    static func categoryQuery(_ selection: String, previous: String? = nil) -> [String: String] {
        var query: [String: String] = selection == uncategorized
            ? ["category": "", "uncategorized": "true"]
            : ["category": selection, "uncategorized": ""]
        if let previous, previous != selection { query["direct"] = "" }
        return query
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
