import SwiftUI

/// "Add payment" from anywhere in the app. The accounts and categories come from the page `payments`.
struct AddPaymentSheet: View {
    let onAdded: () -> Void

    @State private var store = PageStore<PaymentsPage>(path: "payments", query: ["pageSize": "1"])
    @State private var draft = PaymentDraft(bookingDate: Formats.isoDate(Date()))
    /// The account the user chose here; "" until then.
    @State private var picked = ""
    @AppStorage("payments.lastAccount") private var lastAccount = ""

    init(onAdded: @escaping () -> Void) {
        self.onAdded = onAdded
    }

    var body: some View {
        FormSheet(
            "Add payment",
            busy: store.busy,
            error: store.formErrors["form"],
            submitLabel: "Add",
            submitDisabled: account == nil
        ) {
            await save()
        } content: {
            content
        }
        .task { await store.loadIfNeeded() }
        .messageAlert($store.message)
    }

    private var accountId: String {
        if !picked.isEmpty { return picked }
        return PaymentsLogic.defaultAccountId(store.state.value?.accounts ?? [], last: lastAccount)
    }

    private var account: PaymentsPage.Account? {
        let id = accountId
        return store.state.value?.accounts.first { $0.id == id }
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
            if let account {
                fields(page, currency: account.currency)
            } else {
                Text("Add an account first.")
            }
        }
    }

    private func fields(_ page: PaymentsPage, currency: String) -> some View {
        let choices: [PaymentCategoryChoice] = PaymentsLogic.sortedCategories(page.categories).map { category in
            PaymentCategoryChoice(id: category.id, label: PaymentsLogic.categoryLabel(category, page.categories))
        }
        return AddPaymentFields(draft: $draft, currency: currency, categories: choices, errors: store.formErrors) {
            accountPicker(PaymentsLogic.paymentAccounts(page.accounts))
        }
    }

    private func accountPicker(_ accounts: [PaymentsPage.Account]) -> some View {
        let selection = Binding<String>(
            get: { accountId },
            set: { picked = $0 }
        )
        return Picker("Account", selection: selection) {
            ForEach(accounts) { item in
                Text(item.name).tag(item.id)
            }
        }
    }

    private func save() async -> Bool {
        guard let account else { return false }
        let id = account.id
        let result = await store.submit("addTransaction", form: draft.form, path: "accounts/" + id, reload: false)
        if result == nil { return false }
        lastAccount = id
        onAdded()
        return true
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
