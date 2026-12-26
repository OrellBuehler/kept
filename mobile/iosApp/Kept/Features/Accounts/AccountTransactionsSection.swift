import SwiftUI

/// The heading of the account's payments: what the filters match, and what to do while there are none.
struct AccountPaymentsSection: View {
    let page: AccountPage
    let onFilters: () -> Void
    let onClear: () -> Void
    let onImport: () -> Void
    let onAdd: () -> Void

    var body: some View {
        Section {
            if page.filters.isActive { summary }
            errors
            if page.transactions.total == 0 { emptyState }
        } header: {
            header
        }
    }

    private var header: some View {
        HStack {
            Text("Payments")
            Spacer()
            if !AccountsLogic.hasNoPayments(page) {
                Button(action: onFilters) {
                    Image(systemName: page.filters.isActive
                        ? "line.3.horizontal.decrease.circle.fill"
                        : "line.3.horizontal.decrease.circle")
                }
                .accessibilityLabel("Filters")
            }
        }
    }

    private var summary: some View {
        let total = page.transactions.total
        let text: String = total == 1 ? "1 payment matches" : "\(total) payments match"
        return HStack {
            Text(text).font(.footnote).foregroundStyle(.secondary)
            Spacer()
            Button("Clear", action: onClear).font(.footnote).buttonStyle(.borderless)
        }
    }

    @ViewBuilder
    private var errors: some View {
        let messages: [String] = page.filterErrors.keys.sorted().flatMap { page.filterErrors[$0] ?? [] }
        ForEach(messages, id: \.self) { message in
            Text(message).font(.footnote).foregroundStyle(.red)
        }
    }

    @ViewBuilder
    private var emptyState: some View {
        if page.filters.isActive {
            Text("No matching payments. Try another search or a wider date range.").foregroundStyle(.secondary)
        } else {
            Text("No payments yet. Import a bank statement, or add a payment by hand.").foregroundStyle(.secondary)
            Button("Import statement", action: onImport)
            Button("Add by hand", action: onAdd)
        }
    }
}

/// The payments of the account, one section per day.
struct AccountPaymentDays: View {
    let page: AccountPage
    let onOpen: (String) -> Void
    let onDelete: (AccountDetailConfirm) -> Void

    @Environment(\.formats) private var formats

    var body: some View {
        ForEach(AccountsLogic.days(page.transactions.items)) { group in
            Section {
                ForEach(group.items) { transaction in
                    row(transaction)
                }
            } header: {
                Text(formats.date(group.day)).textCase(nil)
            }
        }
    }

    private func row(_ transaction: AccountPage.Tx) -> some View {
        Button {
            onOpen(transaction.id)
        } label: {
            AccountDetailTxRow(
                transaction: transaction,
                category: page.category(withId: transaction.categoryId)?.name,
                receipts: page.receipts?[transaction.id]?.count ?? 0,
                currency: page.account.currency
            )
        }
        .tint(.primary)
        .swipeActions(edge: .trailing, allowsFullSwipe: false) {
            if transaction.source != "import" {
                Button(role: .destructive) {
                    onDelete(deleteConfirm(transaction))
                } label: {
                    Label("Delete", systemImage: "trash")
                }
            }
        }
    }

    private func deleteConfirm(_ transaction: AccountPage.Tx) -> AccountDetailConfirm {
        let mirror = transaction.source == "mirror"
        return AccountDetailConfirm(
            action: "deleteTransaction",
            field: "transactionId",
            targetId: transaction.id,
            title: mirror ? "Remove this payment?" : "Delete this payment?",
            message: AccountTransactionSheet.deleteMessage(mirror: mirror),
            button: mirror ? "Remove" : "Delete"
        )
    }
}

/// One payment row: who, the category or transfer, the amount.
struct AccountDetailTxRow: View {
    let transaction: AccountPage.Tx
    let category: String?
    let receipts: Int
    let currency: String

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            VStack(alignment: .leading, spacing: 3) {
                titleLine
                metaLine
                if let warning = AccountsLogic.warning(transaction) {
                    Text(warning).font(.caption).foregroundStyle(KeptColor.warning)
                }
            }
            Spacer(minLength: 8)
            AmountText(transaction.amount, currency, tone: .signed, showPlus: true)
                .fontWeight(.medium)
        }
    }

    private var metaLine: some View {
        let parts = transaction.splits?.count ?? 0
        let name = TransactionSplitLogic.listCategory(category, parts: parts)
        return HStack(spacing: 4) {
            Text(AccountsLogic.meta(transaction, category: name)).lineLimit(1)
            if parts > 0 {
                Text("+\(parts)").accessibilityLabel("and \(parts) more")
            }
        }
        .font(.caption)
        .foregroundStyle(.secondary)
    }

    private var titleLine: some View {
        HStack(spacing: 4) {
            Text(AccountsLogic.title(transaction)).lineLimit(1)
            if !(transaction.note ?? "").isEmpty {
                Image(systemName: "note.text")
                    .font(.caption2)
                    .foregroundStyle(.secondary)
                    .accessibilityLabel("Has a note")
            }
            if receipts > 0 {
                Image(systemName: "paperclip")
                    .font(.caption2)
                    .foregroundStyle(.secondary)
                    .accessibilityLabel(TransactionReceiptLogic.countLabel(receipts))
            }
        }
    }
}

/// Dates and amounts of the payment list. The amounts are plain ("atLeast", "atMost"); an older server
/// only knows the signed "min" and "max".
struct AccountFiltersSheet: View {
    let store: PageStore<AccountPage>
    let filters: AccountPage.Filters
    let onApply: ([String: String]) -> Void

    nonisolated static let cleared: [String: String] = [
        "q": "", "from": "", "to": "", "min": "", "max": "", "atLeast": "", "atMost": "",
    ]

    @Environment(\.dismiss) private var dismiss
    @State private var from: String
    @State private var to: String
    @State private var lower: String
    @State private var upper: String

    init(store: PageStore<AccountPage>, filters: AccountPage.Filters, onApply: @escaping ([String: String]) -> Void) {
        self.store = store
        self.filters = filters
        self.onApply = onApply
        _from = State(initialValue: filters.from)
        _to = State(initialValue: filters.to)
        _lower = State(initialValue: filters.atLeast ?? filters.min)
        _upper = State(initialValue: filters.atLeast == nil ? filters.max : (filters.atMost ?? ""))
    }

    private var plain: Bool { filters.atLeast != nil }

    var body: some View {
        NavigationStack {
            Form {
                Section("Booking date") {
                    DateField("From", value: $from, optional: true)
                    FieldError(errorText("from"))
                    DateField("To", value: $to, optional: true)
                    FieldError(errorText("to"))
                }
                Section("Amount") {
                    AmountField(plain ? "At least" : "Minimum, e.g. -100.00", text: $lower)
                    FieldError(errorText(plain ? "atLeast" : "min"))
                    AmountField(plain ? "At most" : "Maximum, e.g. 500.00", text: $upper)
                    FieldError(errorText(plain ? "atMost" : "max"))
                }
                Section {
                    Button("Clear filters", role: .destructive) {
                        onApply(Self.cleared)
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
                        onApply(changes())
                        dismiss()
                    }
                }
            }
        }
    }

    private func changes() -> [String: String] {
        var result: [String: String] = ["from": from, "to": to]
        if plain {
            result["atLeast"] = lower.replacingOccurrences(of: "-", with: "")
            result["atMost"] = upper.replacingOccurrences(of: "-", with: "")
        } else {
            result["min"] = lower
            result["max"] = upper
        }
        return result
    }

    private func errorText(_ key: String) -> String? {
        let page = store.state.value
        return page?.filterErrors[key]?.first
    }
}
