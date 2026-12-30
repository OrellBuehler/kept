import Foundation

struct PaymentsSortOption: Identifiable {
    let value: String
    let label: String
    var id: String { value }
}

/// A filter or the sort in effect, shown as a chip that removes it.
struct PaymentsFilterChip: Identifiable {
    let label: String
    /// The query changes that drop it.
    let changes: [String: String]
    var id: String { changes.keys.sorted().joined() + label }
}

/// A category of the "Add payment" form, with the text its picker shows.
struct PaymentCategoryChoice: Identifiable {
    let id: String
    let label: String
}

/// A new payment as the short form edits it. The amount is typed without sign; `outgoing` says which way it goes.
struct PaymentDraft: Sendable {
    var outgoing = true
    var amount = ""
    var bookingDate = ""
    var valueDate = ""
    var counterpartyName = ""
    var counterpartyIban = ""
    var description = ""
    var reference = ""
    var note = ""
    /// "" leaves it to the rules.
    var categoryId = ""

    /// The sign of the direction in front of what was typed; a typed sign wins.
    var signedAmount: String {
        var text = amount.trimmingCharacters(in: .whitespaces)
        if text.isEmpty { return "" }
        if text.hasPrefix("-") { return text }
        if text.hasPrefix("+") {
            text.removeFirst()
            return text
        }
        return outgoing ? "-" + text : text
    }

    /// The fields of `addTransaction`, as the web's form sends them.
    var form: FormFields {
        var form = FormFields()
        form.set("bookingDate", bookingDate)
        form.set("valueDate", valueDate)
        form.set("amount", signedAmount)
        form.set("counterpartyName", counterpartyName)
        form.set("counterpartyIban", counterpartyIban)
        form.set("description", description)
        form.set("reference", reference)
        form.set("note", note)
        if !categoryId.isEmpty { form.set("categoryId", categoryId) }
        return form
    }
}

extension PaymentDraft {
    /// What `form` sent, back in the form.
    init(fields: [String: String]) {
        let signed = fields["amount"] ?? ""
        let outgoing = signed.isEmpty || signed.hasPrefix("-")
        self.init(
            outgoing: outgoing,
            amount: outgoing ? String(signed.dropFirst()) : signed,
            bookingDate: fields["bookingDate"] ?? "",
            valueDate: fields["valueDate"] ?? "",
            counterpartyName: fields["counterpartyName"] ?? "",
            counterpartyIban: fields["counterpartyIban"] ?? "",
            description: fields["description"] ?? "",
            reference: fields["reference"] ?? "",
            note: fields["note"] ?? "",
            categoryId: fields["categoryId"] ?? ""
        )
    }
}

/// A date range the filters set with one tap.
enum PaymentsDatePreset: String, CaseIterable, Identifiable {
    case thisMonth, lastMonth, thisYear

    var id: String { rawValue }

    var label: String {
        switch self {
        case .thisMonth: return "This month"
        case .lastMonth: return "Last month"
        case .thisYear: return "This year"
        }
    }

    /// The first and last day of the preset, seen from `today` ("YYYY-MM-DD"); nil when that is no date.
    func range(today: String) -> (from: String, to: String)? {
        let parts = today.split(separator: "-")
        guard parts.count == 3, var year = Int(parts[0]), var month = Int(parts[1]), (1 ... 12).contains(month) else {
            return nil
        }
        if self == .thisYear {
            let first = String(format: "%04d-01-01", year)
            let last = String(format: "%04d-12-31", year)
            return (first, last)
        }
        if self == .lastMonth {
            month -= 1
            if month == 0 {
                month = 12
                year -= 1
            }
        }
        return PaymentsLogic.monthRange(String(format: "%04d-%02d", year, month))
    }
}

/// Rows shown together: the payments of one day, or all of them without a day when the list is not sorted by date.
struct PaymentsGroup: Identifiable {
    let day: String?
    var items: [PaymentsPage.Tx]
    var id: String { day ?? "all" }
}

/// Pure helpers of the payments screen (no UI, no state), so tests can call them.
enum PaymentsLogic {
    static func groups(_ items: [PaymentsPage.Tx], byDay: Bool) -> [PaymentsGroup] {
        guard byDay else { return items.isEmpty ? [] : [PaymentsGroup(day: nil, items: items)] }
        var groups: [PaymentsGroup] = []
        for item in items {
            if groups.last?.day == item.bookingDate {
                groups[groups.count - 1].items.append(item)
            } else {
                groups.append(PaymentsGroup(day: item.bookingDate, items: [item]))
            }
        }
        return groups
    }

    /// The query value of the category filter that means "no category".
    static let uncategorized = "uncategorized"

    /// The sort choices of the filters, worded as the web words them; the value is "key:order".
    static let orders: [PaymentsSortOption] = [
        PaymentsSortOption(value: "date:desc", label: "Date, newest first"),
        PaymentsSortOption(value: "date:asc", label: "Date, oldest first"),
        PaymentsSortOption(value: "amount:desc", label: "Amount, high to low"),
        PaymentsSortOption(value: "amount:asc", label: "Amount, low to high"),
        PaymentsSortOption(value: "counterparty:asc", label: "Name, A to Z"),
        PaymentsSortOption(value: "counterparty:desc", label: "Name, Z to A"),
        PaymentsSortOption(value: "account:asc", label: "Account, A to Z"),
        PaymentsSortOption(value: "account:desc", label: "Account, Z to A"),
    ]

    static let defaultOrder = "date:desc"

    /// The query changes for a sort choice; the default one leaves the query without a sort.
    static func orderChanges(_ value: String) -> [String: String] {
        let parts = value.split(separator: ":").map(String.init)
        if value == defaultOrder || parts.count != 2 { return ["sort": "", "order": ""] }
        return ["sort": parts[0], "order": parts[1]]
    }

    /// The query keys of the filters, which "Clear" empties; the search text `q` is handled by the search field.
    static let filterKeys = [
        "account", "category", "uncategorized", "direct", "currency", "transfers", "direction", "from", "to", "min", "max",
        "atLeast", "atMost",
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

    /// The figures to show: without the transfers between own accounts, when the server says how much they are.
    static func shownFigures(_ total: PaymentsPage.Total) -> (inflow: Int64, outflow: Int64) {
        guard let transfers = total.transfers, transfers.count > 0 else { return (total.inflow, total.outflow) }
        return (total.inflow - transfers.inflow, total.outflow - transfers.outflow)
    }

    /// The small line under the totals; nil when there is nothing to say.
    static func totalsNote(_ totals: [PaymentsPage.Total], filters: PaymentsPage.Filters) -> String? {
        let leftOut = totals.reduce(0) { $0 + ($1.transfers?.count ?? 0) }
        if leftOut > 0 { return "Transfers between your own accounts are left out (\(leftOut))." }
        let older = totals.allSatisfy { $0.transfers == nil }
        let excluded = filters.uncategorized || filters.transfers == false
        return older || excluded ? transfersNote(filters) : nil
    }

    /// The accounts a new payment can go to: the active ones, or all when every account is archived.
    static func paymentAccounts(_ accounts: [PaymentsPage.Account], keep: String? = nil) -> [PaymentsPage.Account] {
        let active = accounts.filter { !$0.archived || $0.id == keep }
        return active.isEmpty ? accounts : active
    }

    /// The account the form starts with: the one last used there, else the first; "" without accounts.
    static func defaultAccountId(_ accounts: [PaymentsPage.Account], last: String) -> String {
        let offered = paymentAccounts(accounts)
        if offered.contains(where: { $0.id == last }) { return last }
        return offered.first?.id ?? ""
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

    /// One removable chip per filter in effect, in the web's order, then the sort when it is not the default.
    static func chips(_ page: PaymentsPage, formats: Formats) -> [PaymentsFilterChip] {
        let filters = page.filters
        var chips: [PaymentsFilterChip] = []
        func add(_ label: String, _ keys: [String]) {
            var changes: [String: String] = [:]
            for key in keys { changes[key] = "" }
            chips.append(PaymentsFilterChip(label: label, changes: changes))
        }
        for id in filters.account {
            let name = page.accounts.first(where: { $0.id == id })?.name ?? "Account"
            let rest = filters.account.filter { $0 != id }.joined(separator: ",")
            chips.append(PaymentsFilterChip(label: name, changes: ["account": rest]))
        }
        if filters.direction == "in" { add("Money in", ["direction"]) }
        if filters.direction == "out" { add("Money out", ["direction"]) }
        if filters.uncategorized { add("Uncategorized", ["uncategorized"]) }
        if !filters.category.isEmpty {
            let category = page.categories.first(where: { $0.id == filters.category })
            let label = category.map { categoryLabel($0, page.categories) } ?? "Category"
            add(label, ["category", "direct"])
        }
        if filters.direct == true { add("Without subcategories", ["direct"]) }
        if let currency = filters.currency, !currency.isEmpty { add(currency, ["currency"]) }
        if filters.transfers == false { add("Without own transfers", ["transfers"]) }
        if !filters.from.isEmpty { add("From " + formats.date(filters.from), ["from"]) }
        if !filters.to.isEmpty { add("Until " + formats.date(filters.to), ["to"]) }
        if !filters.min.isEmpty { add("Min " + filters.min, ["min"]) }
        if !filters.max.isEmpty { add("Max " + filters.max, ["max"]) }
        if let atLeast = filters.atLeast, !atLeast.isEmpty { add("At least " + atLeast, ["atLeast"]) }
        if let atMost = filters.atMost, !atMost.isEmpty { add("At most " + atMost, ["atMost"]) }
        if !filters.q.isEmpty { add("\u{201C}" + filters.q + "\u{201D}", ["q"]) }
        let order = page.sort.key + ":" + page.sort.order
        if order != defaultOrder, let option = orders.first(where: { $0.value == order }) {
            add("Sorted: " + option.label, ["sort", "order"])
        }
        return chips
    }
}
