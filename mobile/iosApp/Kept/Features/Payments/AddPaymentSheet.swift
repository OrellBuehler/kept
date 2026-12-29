import SwiftUI

/// "Add payment" from anywhere in the app, or a change of one that `waits` for the server. The accounts and categories
/// come from the page `payments`.
struct AddPaymentSheet: View {
    let waits: WaitingPayment?
    /// Gets whether the payment waits on this device, because the server could not be reached.
    let onAdded: (Bool) -> Void

    @State private var store = PageStore<PaymentsPage>(path: "payments", query: ["pageSize": "1"])
    @State private var draft: PaymentDraft
    /// The account the user chose here; "" until then.
    @State private var picked = ""
    @AppStorage("payments.lastAccount") private var lastAccount = ""
    @Environment(\.formats) private var formats

    init(waits: WaitingPayment? = nil, onAdded: @escaping (Bool) -> Void) {
        self.waits = waits
        self.onAdded = onAdded
        let draft = waits.map { PaymentDraft(fields: $0.fields) } ?? PaymentDraft(bookingDate: Formats.isoDate(Date()))
        _draft = State(initialValue: draft)
    }

    var body: some View {
        FormSheet(
            waits == nil ? "Add payment" : "Edit payment",
            busy: store.busy,
            error: store.formErrors["form"],
            submitLabel: waits == nil ? "Add" : "Save",
            submitDisabled: account == nil
        ) {
            await save()
        } content: {
            waitingInfo
            content
            if let waits { RemoveWaitingPayment(payment: waits) }
        }
        .task { await store.loadIfNeeded() }
        .messageAlert($store.message)
    }

    private var offered: [PaymentsPage.Account] {
        PaymentsLogic.paymentAccounts(store.state.value?.accounts ?? [], keep: waits?.accountId)
    }

    private var accountId: String {
        if !picked.isEmpty { return picked }
        if let waits { return waits.accountId }
        return PaymentsLogic.defaultAccountId(offered, last: lastAccount)
    }

    private var account: PaymentsPage.Account? {
        let id = accountId
        return offered.first { $0.id == id }
    }

    @ViewBuilder
    private var waitingInfo: some View {
        if let waits, waits.problem != nil || waits.paid != nil {
            Section {
                if let paid = waits.paid { LabeledContent("Paid", value: formats.hideAmounts ? "•••" : paid) }
                if let problem = waits.problem { WaitingPaymentProblem(problem) }
            }
        }
        if store.asOf != nil, !store.loading {
            Section {
                Text("Your server cannot be reached. The payment is saved on this iPhone and sent later.")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
        }
    }

    @ViewBuilder
    private var content: some View {
        switch store.state {
        case .loading:
            ProgressView()
        case let .failed(message, _):
            Section {
                Text(message)
                Button("Try again") { Task { await store.load() } }
            }
        case let .ready(page):
            if offered.isEmpty {
                Text("Add an account first.")
            } else {
                fields(page, currency: account?.currency ?? waits?.currency ?? "")
            }
        }
    }

    private func fields(_ page: PaymentsPage, currency: String) -> some View {
        let choices: [PaymentCategoryChoice] = PaymentsLogic.sortedCategories(page.categories).map { category in
            PaymentCategoryChoice(id: category.id, label: PaymentsLogic.categoryLabel(category, page.categories))
        }
        return AddPaymentFields(draft: $draft, currency: currency, categories: choices, errors: store.formErrors) {
            accountPicker
        }
    }

    private var accountPicker: some View {
        let selection = Binding<String>(
            get: { accountId },
            set: { picked = $0 }
        )
        return Picker("Account", selection: selection) {
            ForEach(offered) { item in
                Text(item.name).tag(item.id)
            }
        }
    }

    private func save() async -> Bool {
        guard let account else { return false }
        let form = draft.form
        let replaces = waits?.id
        let result = await store.submit(reload: false) {
            try await SDKClient.shared.addPayment(
                form,
                accountId: account.id,
                accountName: account.name,
                currency: account.currency,
                replaces: replaces
            )
        }
        guard let result else { return false }
        lastAccount = account.id
        onAdded(result.waiting)
        return true
    }
}

private struct RemoveWaitingPayment: View {
    let payment: WaitingPayment

    @Environment(\.dismiss) private var dismiss
    @State private var confirming = false

    var body: some View {
        Section {
            Button("Remove payment", role: .destructive) { confirming = true }
                .confirmationDialog("Remove this payment?", isPresented: $confirming, titleVisibility: .visible) {
                    Button("Remove", role: .destructive) {
                        Task {
                            await SDKClient.shared.removePayment(payment.id)
                            dismiss()
                        }
                    }
                } message: {
                    Text("It is not in Kept yet and is deleted from this iPhone.")
                }
        }
    }
}

/// The short form of a new payment, also used on an account's page, where the account is fixed. Fields
/// that are rarely needed wait under "More options".
struct AddPaymentFields<AccountField: View>: View {
    @Binding var draft: PaymentDraft
    let currency: String
    let categories: [PaymentCategoryChoice]
    let errors: [String: String]
    let accountField: () -> AccountField

    @State private var more = false

    init(
        draft: Binding<PaymentDraft>,
        currency: String,
        categories: [PaymentCategoryChoice],
        errors: [String: String],
        @ViewBuilder accountField: @escaping () -> AccountField
    ) {
        _draft = draft
        self.currency = currency
        self.categories = categories
        self.errors = errors
        self.accountField = accountField
    }

    var body: some View {
        Section {
            Picker("Direction", selection: $draft.outgoing) {
                Text("Money out").tag(true)
                Text("Money in").tag(false)
            }
            .pickerStyle(.segmented)
            AmountField("Amount", text: $draft.amount, currency: currency)
            FieldError(errors["amount"])
            TextField("Payee (optional)", text: $draft.counterpartyName)
            FieldError(errors["counterpartyName"])
            DateField("Date", value: $draft.bookingDate)
            FieldError(errors["bookingDate"])
            accountField()
            categoryPicker
        }
        Section {
            DisclosureGroup("More options", isExpanded: expanded) {
                moreFields
            }
        }
    }

    @ViewBuilder
    private var categoryPicker: some View {
        if !categories.isEmpty {
            Picker("Category", selection: $draft.categoryId) {
                Text("Automatic").tag("")
                ForEach(categories) { category in
                    Text(category.label).tag(category.id)
                }
            }
            FieldError(errors["categoryId"])
        }
    }

    /// Open as well while one of its fields was refused.
    private var expanded: Binding<Bool> {
        let keys = ["valueDate", "counterpartyIban", "description", "reference", "note"]
        let refused = keys.contains { errors[$0] != nil }
        return Binding<Bool>(
            get: { more || refused },
            set: { more = $0 }
        )
    }

    @ViewBuilder
    private var moreFields: some View {
        DateField("Value date", value: $draft.valueDate, optional: true)
        FieldError(errors["valueDate"])
        TextField("Counterparty IBAN (optional)", text: $draft.counterpartyIban)
            .textInputAutocapitalization(.characters)
            .autocorrectionDisabled()
        FieldError(errors["counterpartyIban"])
        TextField("Description (optional)", text: $draft.description)
        FieldError(errors["description"])
        TextField("Reference (optional)", text: $draft.reference)
            .autocorrectionDisabled()
        FieldError(errors["reference"])
        TextField("Note (optional)", text: $draft.note, axis: .vertical).lineLimit(1 ... 5)
        FieldError(errors["note"])
    }
}
