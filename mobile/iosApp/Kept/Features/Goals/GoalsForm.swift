import SwiftUI

/// Adds a goal or edits one, which can also be deleted here.
struct GoalsFormSheet: View {
    let store: PageStore<GoalsPage>
    let goal: GoalsPage.Goal?
    let options: [GoalsPage.Account]

    @State private var name: String
    @State private var accountId: String
    @State private var target: String
    @State private var targetDate: String
    @State private var confirmDelete = false
    @Environment(\.dismiss) private var dismiss
    @Environment(\.formats) private var formats

    init(store: PageStore<GoalsPage>, editor: GoalsEditor) {
        self.store = store
        goal = editor.goal
        options = GoalsLogic.accountOptions(editor.accounts, editing: editor.goal)
        var amount = ""
        if let goal = editor.goal { amount = Formats.amountInput(goal.target, goal.currency) }
        _name = State(initialValue: editor.goal?.name ?? "")
        _accountId = State(initialValue: editor.goal?.accountId ?? editor.accounts.first?.id ?? "")
        _target = State(initialValue: amount)
        _targetDate = State(initialValue: editor.goal?.targetDate ?? "")
    }

    private var account: GoalsPage.Account? {
        options.first { $0.id == accountId }
    }

    private var messageBinding: Binding<String?> {
        Binding(
            get: { store.message },
            set: { store.message = $0 }
        )
    }

    var body: some View {
        FormSheet(
            goal == nil ? "Add goal" : "Edit goal",
            busy: store.busy,
            error: store.formErrors["form"],
            submitLabel: goal == nil ? "Add goal" : "Save",
            onSubmit: { await save() },
            content: {
                fields
                if goal != nil { deleteSection }
            }
        )
        .messageAlert(messageBinding)
    }

    @ViewBuilder
    private var fields: some View {
        Section {
            TextField("Name", text: $name, prompt: Text("Name, such as Holiday"))
                .autocorrectionDisabled()
            FieldError(store.formErrors["name"])
            Picker("Account", selection: $accountId) {
                ForEach(options) { option in
                    Text(option.name).tag(option.id)
                }
            }
            freeLine
            FieldError(store.formErrors["accountId"])
            AmountField("Target amount", text: $target, currency: account?.currency)
            FieldError(store.formErrors["target"])
            DateField("Date (optional)", value: $targetDate, optional: true)
            FieldError(store.formErrors["targetDate"])
        } footer: {
            Text("An amount to reach with the balance of an account.")
        }
    }

    @ViewBuilder
    private var freeLine: some View {
        if let account,
           let text = GoalsLogic.freeSentence(account, money: { formats.money($0, account.currency) }) {
            Text(text).font(.caption).foregroundStyle(.secondary)
        }
    }

    private var deleteSection: some View {
        Section {
            Button("Delete goal", role: .destructive) { confirmDelete = true }
                .disabled(store.busy)
                .confirmationDialog(
                    "Delete \(goal?.name ?? "this goal")?",
                    isPresented: $confirmDelete,
                    titleVisibility: .visible
                ) {
                    Button("Delete", role: .destructive) { Task { await delete() } }
                } message: {
                    Text("Your account and payments are not affected.")
                }
        }
    }

    private func save() async -> Bool {
        let form = GoalsLogic.form(
            id: goal?.id,
            name: name,
            accountId: accountId,
            target: target,
            targetDate: targetDate
        )
        let result = await store.submit(goal == nil ? "create" : "update", form: form)
        return result != nil
    }

    private func delete() async {
        guard let goal else { return }
        var form = FormFields()
        form.set("id", goal.id)
        let result = await store.submit("delete", form: form)
        if result != nil { dismiss() }
    }
}
