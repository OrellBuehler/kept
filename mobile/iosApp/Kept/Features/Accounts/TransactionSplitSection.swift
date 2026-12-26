import SwiftUI

/// The split of a payment below its category: the parts, or the button that starts one. One list row, so
/// that the sheet and the dialog have one place to start from.
struct TransactionSplitSection: View {
    let store: PageStore<AccountPage>
    let page: AccountPage
    let transaction: AccountPage.Tx

    @State private var editing = false
    @State private var confirmRemove = false

    private var parts: [AccountPage.Split] { transaction.splits ?? [] }

    private var mainName: String? {
        guard let category = page.category(withId: transaction.categoryId) else { return nil }
        return AccountsLogic.categoryLabel(category, page.categories)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            if parts.isEmpty {
                Button("Split between categories") { editing = true }
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .buttonStyle(.borderless)
            } else {
                list
                actions
            }
        }
        .sheet(isPresented: $editing) {
            TransactionSplitEditor(store: store, page: page, transaction: transaction)
        }
        .confirmationDialog("Remove this split?", isPresented: $confirmRemove, titleVisibility: .visible) {
            Button("Remove split", role: .destructive) {
                Task { await remove() }
            }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("The whole payment counts in its own category again.")
        }
    }

    @ViewBuilder
    private var list: some View {
        row(
            (mainName ?? "No category") + " (the rest)",
            note: nil,
            amount: TransactionSplitLogic.savedRest(transaction.amount, parts: parts)
        )
        ForEach(parts) { part in
            row(name(of: part), note: part.note, amount: part.amount)
        }
    }

    private func name(of part: AccountPage.Split) -> String {
        if let category = page.category(withId: part.categoryId) {
            return AccountsLogic.categoryLabel(category, page.categories)
        }
        return part.categoryName ?? "No category"
    }

    private func row(_ name: String, note: String?, amount: Int64) -> some View {
        HStack(alignment: .top, spacing: 10) {
            VStack(alignment: .leading, spacing: 2) {
                Text(name)
                if let note, !note.isEmpty {
                    Text(note).font(.caption).foregroundStyle(.secondary)
                }
            }
            Spacer(minLength: 8)
            AmountText(amount, transaction.currency, tone: .signed, showPlus: true)
        }
        .font(.subheadline)
        .accessibilityElement(children: .combine)
    }

    private var actions: some View {
        HStack(spacing: 20) {
            if TransactionSplitLogic.offered(transaction, page: page) {
                Button("Change") { editing = true }
                    .accessibilityLabel("Change split")
            }
            Button("Remove split") { confirmRemove = true }
                .foregroundStyle(.secondary)
                .disabled(store.busy)
        }
        .font(.subheadline)
        .buttonStyle(.borderless)
    }

    private func remove() async {
        let form = TransactionSplitLogic.form(transactionId: transaction.id, rows: [])
        await store.submit("setSplits", form: form, showRefusal: true)
    }
}

/// Per part a category, an amount and a note; what is left stays in the payment's own category.
struct TransactionSplitEditor: View {
    let store: PageStore<AccountPage>
    let page: AccountPage
    let transaction: AccountPage.Tx

    @Environment(\.formats) private var formats
    @State private var rows: [TransactionSplitRow]
    @State private var tried = false

    init(store: PageStore<AccountPage>, page: AccountPage, transaction: AccountPage.Tx) {
        self.store = store
        self.page = page
        self.transaction = transaction
        let start = TransactionSplitLogic.rows(of: transaction.splits ?? [], currency: transaction.currency)
        _rows = State(initialValue: start)
    }

    private var check: TransactionSplitCheck {
        TransactionSplitLogic.checkSplit(
            amount: transaction.amount,
            categoryId: transaction.categoryId,
            rows: rows,
            currency: transaction.currency
        )
    }

    private var refusal: String? {
        let messages = Set(store.formErrors.values)
        return messages.isEmpty ? nil : messages.sorted().joined(separator: " ")
    }

    var body: some View {
        FormSheet("Split between categories", busy: store.busy, error: refusal, submitLabel: "Save split") {
            await save()
        } content: {
            ForEach(rows) { row in
                part(row.id)
            }
            footer
        }
        .onAppear { store.formErrors = [:] }
    }

    /// A binding by id, which stays valid while a row is being removed.
    private func binding(_ id: UUID) -> Binding<TransactionSplitRow> {
        Binding(
            get: { rows.first { $0.id == id } ?? TransactionSplitRow(id: id) },
            set: { value in
                if let index = rows.firstIndex(where: { $0.id == id }) { rows[index] = value }
            }
        )
    }

    private func part(_ id: UUID) -> some View {
        let row = binding(id)
        let index = rows.firstIndex { $0.id == id } ?? 0
        let number = index + 1
        let errors = TransactionSplitLogic.shownErrors(check, rows: rows, index: index, tried: tried)
        return Section("Part \(number)") {
            categoryPicker(row.categoryId, index: index)
            FieldError(errors.category)
            AmountField("Amount of part \(number)", text: row.amount, currency: transaction.currency, prompt: "Amount")
            FieldError(errors.amount)
            noteField(row, number: number)
            Button(role: .destructive) {
                rows.removeAll { $0.id == id }
            } label: {
                Label("Remove part", systemImage: "trash")
            }
            .accessibilityLabel("Remove part \(number)")
        }
    }

    private func categoryPicker(_ selection: Binding<String>, index: Int) -> some View {
        let choices = TransactionSplitLogic.categoriesForRow(
            AccountsLogic.sortedCategories(page.categories),
            mainCategoryId: transaction.categoryId,
            rows: rows,
            index: index
        )
        return Picker("Category", selection: selection) {
            Text("Choose").tag("")
            ForEach(choices) { category in
                Text(AccountsLogic.categoryLabel(category, page.categories)).tag(category.id)
            }
        }
        .pickerStyle(.menu)
    }

    @ViewBuilder
    private func noteField(_ row: Binding<TransactionSplitRow>, number: Int) -> some View {
        if row.wrappedValue.noteOpen {
            TextField("Note", text: row.note)
                .accessibilityLabel("Note for part \(number)")
                .onChange(of: row.wrappedValue.note) { _, note in
                    let limited = TransactionSplitLogic.limitNote(note)
                    if limited != note { row.wrappedValue.note = limited }
                }
        } else {
            Button("Add a note") { row.wrappedValue.noteOpen = true }
                .foregroundStyle(.secondary)
        }
    }

    private var footer: some View {
        let rest = check.rest
        let money = formats.money(rest, transaction.currency)
        let text = TransactionSplitLogic.restText(rest, money: money, mainName: mainName)
        return Section {
            if TransactionSplitLogic.canAdd(page.categories, mainCategoryId: transaction.categoryId, rows: rows) {
                Button {
                    rows.append(TransactionSplitRow())
                } label: {
                    Label("Add another part", systemImage: "plus")
                }
            }
            Text(text)
                .font(.subheadline)
                .foregroundStyle(rest > 0 ? Color.primary : KeptColor.negative)
        }
    }

    private var mainName: String? {
        guard let category = page.category(withId: transaction.categoryId) else { return nil }
        return AccountsLogic.categoryLabel(category, page.categories)
    }

    private func save() async -> Bool {
        tried = true
        guard TransactionSplitLogic.canSave(check, rowCount: rows.count) else {
            store.formErrors = [:]
            return false
        }
        let form = TransactionSplitLogic.form(transactionId: transaction.id, rows: rows)
        return await store.submit("setSplits", form: form) != nil
    }
}
