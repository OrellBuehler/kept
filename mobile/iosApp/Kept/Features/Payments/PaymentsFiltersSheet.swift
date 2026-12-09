import SwiftUI

/// Account, direction, category, booking dates and amount range of the payments list.
struct PaymentsFiltersSheet: View {
    let page: PaymentsPage
    let onApply: ([String: String]) -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var account: String
    @State private var direction: String
    @State private var category: String
    @State private var from: String
    @State private var to: String
    @State private var minAmount: String
    @State private var maxAmount: String

    init(page: PaymentsPage, onApply: @escaping ([String: String]) -> Void) {
        self.page = page
        self.onApply = onApply
        let filters = page.filters
        _account = State(initialValue: filters.account.first ?? "")
        _direction = State(initialValue: filters.direction)
        _category = State(initialValue: PaymentsLogic.categorySelection(filters))
        _from = State(initialValue: filters.from)
        _to = State(initialValue: filters.to)
        _minAmount = State(initialValue: filters.min)
        _maxAmount = State(initialValue: filters.max)
    }

    var body: some View {
        NavigationStack {
            Form {
                accountSection
                directionSection
                categorySection
                dateSection
                amountSection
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
        Section("Account") {
            Picker("Account", selection: $account) {
                Text("All accounts").tag("")
                ForEach(page.accounts) { item in
                    Text(PaymentsLogic.accountLabel(item)).tag(item.id)
                }
            }
            .pickerStyle(.menu)
            FieldError(errorText("account"))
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
            DateField("From", value: $from, optional: true)
            FieldError(errorText("from"))
            DateField("To", value: $to, optional: true)
            FieldError(errorText("to"))
        }
    }

    private var amountSection: some View {
        Section {
            AmountField("Minimum, e.g. -100.00", text: $minAmount)
            FieldError(errorText("min"))
            AmountField("Maximum, e.g. 500.00", text: $maxAmount)
            FieldError(errorText("max"))
        } header: {
            Text("Amount")
        } footer: {
            Text("Money out is negative. Each payment is compared in its own currency.")
        }
    }

    private var changes: [String: String] {
        var result: [String: String] = [
            "account": account,
            "direction": direction == "all" ? "" : direction,
            "from": from,
            "to": to,
            "min": minAmount,
            "max": maxAmount,
        ]
        for (key, value) in PaymentsLogic.categoryQuery(category) { result[key] = value }
        return result
    }

    private func errorText(_ key: String) -> String? {
        return page.filterErrors[key]?.first
    }
}
