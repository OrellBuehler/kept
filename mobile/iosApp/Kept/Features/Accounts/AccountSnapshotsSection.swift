import SwiftUI

/// Recorded balances: the balance on a given day, for accounts that are not imported.
struct AccountSnapshotsSection: View {
    let page: AccountPage
    let onAdd: () -> Void
    let onDelete: (AccountDetailConfirm) -> Void

    @Environment(\.formats) private var formats

    var body: some View {
        Section {
            if page.snapshots.isEmpty {
                Text("No balance recorded yet.").foregroundStyle(.secondary)
            }
            ForEach(page.snapshots) { snapshot in
                row(snapshot)
            }
            Button(action: onAdd) {
                Label("Record balance", systemImage: "plus")
            }
        } header: {
            Text("Recorded balances")
        } footer: {
            Text(footer)
        }
    }

    private var footer: String {
        if page.showPortfolios {
            return "Once a portfolio has a value, the account is worth its portfolios. Recorded balances then only shape the history before that."
        }
        if page.hasHoldings {
            return "Record the cash balance only. Holdings are added on top."
        }
        return "The balance on a given day, for accounts you do not import."
    }

    @ViewBuilder
    private func row(_ snapshot: AccountPage.Snapshot) -> some View {
        let manual = snapshot.source == "manual"
        ValueRow(
            formats.date(snapshot.date),
            subtitle: snapshot.note ?? (manual ? nil : "From a statement")
        ) {
            AmountText(snapshot.amount, page.account.currency)
        }
        .swipeActions(edge: .trailing, allowsFullSwipe: false) {
            if manual {
                Button(role: .destructive) {
                    onDelete(deleteConfirm(snapshot))
                } label: {
                    Label("Delete", systemImage: "trash")
                }
            }
        }
    }

    private func deleteConfirm(_ snapshot: AccountPage.Snapshot) -> AccountDetailConfirm {
        return AccountDetailConfirm(
            action: "deleteSnapshot",
            field: "snapshotId",
            targetId: snapshot.id,
            title: "Delete this balance?",
            message: "The balance recorded on \(formats.date(snapshot.date)) will be removed. Your payments are not affected.",
            button: "Delete"
        )
    }
}

/// The recorded balances of an account that does not show them on its page.
struct AccountBalancesSheet: View {
    let store: PageStore<AccountPage>

    @Environment(\.dismiss) private var dismiss
    @State private var adding = false
    @State private var confirm: AccountDetailConfirm?

    var body: some View {
        NavigationStack {
            List {
                if let page = store.state.value {
                    AccountSnapshotsSection(page: page, onAdd: { adding = true }, onDelete: { confirm = $0 })
                }
            }
            .navigationTitle("Recorded balances")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }
                }
            }
        }
        .sheet(isPresented: $adding) {
            if let page = store.state.value {
                AccountSnapshotSheet(store: store, account: page.account)
            }
        }
        .confirmationDialog(
            confirm?.title ?? "Are you sure?",
            isPresented: confirmBinding,
            titleVisibility: .visible
        ) {
            if let item = confirm {
                Button(item.button, role: .destructive) {
                    Task { await run(item) }
                }
            }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text(confirm?.message ?? "")
        }
        .messageAlert(messageBinding)
    }

    private var confirmBinding: Binding<Bool> {
        Binding(
            get: { confirm != nil },
            set: { shown in
                if !shown { confirm = nil }
            }
        )
    }

    private var messageBinding: Binding<String?> {
        Binding(
            get: { store.message },
            set: { store.message = $0 }
        )
    }

    private func run(_ item: AccountDetailConfirm) async {
        var form = FormFields()
        form.set(item.field, item.targetId)
        await store.submit(item.action, form: form, showRefusal: true)
    }
}

/// Record the balance of the account on a day ("addSnapshot").
struct AccountSnapshotSheet: View {
    let store: PageStore<AccountPage>
    let account: AccountPage.Account

    @State private var date = Formats.isoDate(Date())
    @State private var amount = ""
    @State private var note = ""

    private var isLoan: Bool { AccountsLogic.isLoan(account.type) }

    private var hint: String {
        if isLoan { return "What you owed at the end of the chosen day." }
        return "The balance at the end of the chosen day. Use a minus sign for a negative balance."
    }

    var body: some View {
        FormSheet("Record balance", busy: store.busy, error: store.formErrors["form"], submitLabel: "Record balance") {
            await save()
        } content: {
            Section {
                DateField("Date", value: $date)
                FieldError(store.formErrors["date"])
                AmountField(isLoan ? "Amount owed" : "Balance", text: $amount, currency: account.currency)
                FieldError(store.formErrors["amount"])
                TextField("Note (optional)", text: $note)
                FieldError(store.formErrors["note"])
            } footer: {
                Text(hint)
            }
        }
    }

    private func save() async -> Bool {
        var form = FormFields()
        form.set("date", date)
        form.set("amount", amount)
        form.set("note", note)
        let result = await store.submit("addSnapshot", form: form)
        return result != nil
    }
}

/// Delete the account after typing its name ("deleteAccount").
struct AccountDeleteSheet: View {
    let store: PageStore<AccountPage>
    let account: AccountPage.Account

    @Environment(\.dismiss) private var dismiss
    @State private var typed = ""

    private var matches: Bool {
        return typed.trimmingCharacters(in: .whitespaces) == account.name
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Text("All payments, recorded balances, portfolios and pension certificates of this account are deleted permanently, including imported ones. This cannot be undone. Archive the account instead to hide it and keep its history.")
                } footer: {
                    Text("Type the account name to confirm: \(account.name)")
                }
                Section {
                    TextField("Account name", text: $typed)
                        .autocorrectionDisabled()
                    FieldError(store.formErrors["form"])
                }
                Section {
                    Button("Delete account", role: .destructive) {
                        Task { await delete() }
                    }
                    .disabled(!matches || store.busy)
                }
            }
            .navigationTitle("Delete account")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
            }
        }
    }

    private func delete() async {
        let result = await store.submit("deleteAccount", showRefusal: true, reload: false)
        if result != nil { dismiss() }
    }
}
