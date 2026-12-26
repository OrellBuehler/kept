import SwiftUI

/// Every filter and the sort of the payments list, in one place.
struct PaymentsFiltersSheet: View {
    let page: PaymentsPage
    let onApply: ([String: String]) -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var accounts: Set<String>
    @State private var direction: String
    @State private var category: String
    @State private var from: String
    @State private var to: String
    @State private var minAmount: String
    @State private var maxAmount: String
    @State private var atLeast: String
    @State private var atMost: String
    @State private var order: String

    init(page: PaymentsPage, onApply: @escaping ([String: String]) -> Void) {
        self.page = page
        self.onApply = onApply
        let filters = page.filters
        _accounts = State(initialValue: Set(filters.account))
        _direction = State(initialValue: filters.direction)
        _category = State(initialValue: PaymentsLogic.categorySelection(filters))
        _from = State(initialValue: filters.from)
        _to = State(initialValue: filters.to)
        _minAmount = State(initialValue: filters.min)
        _maxAmount = State(initialValue: filters.max)
        _atLeast = State(initialValue: filters.atLeast ?? "")
        _atMost = State(initialValue: filters.atMost ?? "")
        _order = State(initialValue: page.sort.key + ":" + page.sort.order)
    }

    var body: some View {
        NavigationStack {
            Form {
                directionSection
                accountSection
                categorySection
                dateSection
                amountSection
                sortSection
                Section {
                    Button("Clear all filters", role: .destructive) {
                        onApply(PaymentsLogic.clearChanges)
                        dismiss()
                    }
                }
            }
            .navigationTitle("Filters")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Apply") {
                        onApply(changes)
                        dismiss()
                    }
                }
            }
        }
    }

    private var accountSection: some View {
        Section("Accounts") {
            Button {
                accounts = []
            } label: {
                checkRow("All accounts", selected: accounts.isEmpty)
            }
            ForEach(page.accounts) { item in
                Button {
                    toggle(item.id)
                } label: {
                    checkRow(PaymentsLogic.accountLabel(item), selected: accounts.contains(item.id))
                }
            }
            FieldError(errorText("account"))
        }
    }

    private func checkRow(_ title: String, selected: Bool) -> some View {
        HStack {
            Text(title).foregroundStyle(Color.primary)
            Spacer()
            if selected {
                Image(systemName: "checkmark").foregroundStyle(Color.accentColor)
            }
        }
    }

    private func toggle(_ id: String) {
        if accounts.contains(id) {
            accounts.remove(id)
        } else {
            accounts.insert(id)
        }
    }

    private var directionSection: some View {
        Section("Direction") {
            Picker("Direction", selection: $direction) {
                Text("All").tag("all")
                Text("Money in").tag("in")
                Text("Money out").tag("out")
            }
            .pickerStyle(.segmented)
        }
    }

    private var categorySection: some View {
        Section("Category") {
            Picker("Category", selection: $category) {
                Text("All categories").tag("")
                Text("Uncategorized").tag(PaymentsLogic.uncategorized)
                ForEach(PaymentsLogic.sortedCategories(page.categories)) { item in
                    Text(PaymentsLogic.categoryLabel(item, page.categories)).tag(item.id)
                }
            }
            .pickerStyle(.menu)
            FieldError(errorText("category"))
        }
    }

    private var dateSection: some View {
        Section("Booking date") {
            presetRow
            DateField("From", value: $from, optional: true)
            FieldError(errorText("from"))
            DateField("To", value: $to, optional: true)
            FieldError(errorText("to"))
        }
    }

    private var presetRow: some View {
        HStack(spacing: 6) {
            ForEach(PaymentsDatePreset.allCases) { preset in
                Button(preset.label) {
                    if let range = preset.range(today: page.today) {
                        from = range.from
                        to = range.to
                    }
                }
            }
        }
        .buttonStyle(.bordered)
        .buttonBorderShape(.capsule)
        .controlSize(.small)
    }

    /// An older server does not know the plain amounts and keeps the signed ones.
    private var plainAmounts: Bool {
        return page.filters.atLeast != nil
    }

    @ViewBuilder
    private var amountSection: some View {
        if plainAmounts {
            Section("Amount") {
                AmountField("At least", text: $atLeast)
                FieldError(errorText("atLeast"))
                AmountField("At most", text: $atMost)
                FieldError(errorText("atMost"))
            }
        } else {
            Section {
                AmountField("Minimum, e.g. -100.00", text: $minAmount)
                FieldError(errorText("min"))
                AmountField("Maximum, e.g. 500.00", text: $maxAmount)
                FieldError(errorText("max"))
            } header: {
                Text("Amount")
            } footer: {
                Text("Money out is negative.")
            }
        }
    }

    private var sortSection: some View {
        Section {
            Picker("Sort", selection: $order) {
                ForEach(PaymentsLogic.orders) { option in
                    Text(option.label).tag(option.value)
                }
            }
            .pickerStyle(.menu)
        }
    }

    private var changes: [String: String] {
        var result: [String: String] = [
            "account": PaymentsLogic.accountQuery(selected: accounts, order: page.accounts.map { $0.id }),
            "direction": direction == "all" ? "" : direction,
            "from": from,
            "to": to,
        ]
        if plainAmounts {
            result["atLeast"] = atLeast
            result["atMost"] = atMost
        } else {
            result["min"] = minAmount
            result["max"] = maxAmount
        }
        for (key, value) in PaymentsLogic.orderChanges(order) { result[key] = value }
        let previous = PaymentsLogic.categorySelection(page.filters)
        for (key, value) in PaymentsLogic.categoryQuery(category, previous: previous) { result[key] = value }
        return result
    }

    private func errorText(_ key: String) -> String? {
        return page.filterErrors[key]?.first
    }
}
