import SwiftUI

/// One transaction: what the bank says about it, its category, tax tags, transfer link, and edit and delete.
struct AccountTransactionSheet: View {
    let store: PageStore<AccountPage>
    let transactionId: String
    /// Closes the details where they are not a sheet.
    var onClose: (() -> Void)?

    @Environment(\.dismiss) private var dismiss
    @Environment(\.formats) private var formats
    @Environment(\.session) private var session
    @Environment(Router.self) private var router
    @State private var editing = false
    @State private var confirmDelete = false
    @State private var showIban = false
    /// Nil until tapped: open when a year is set.
    @State private var taxOpen: Bool?
    /// Offered once, right after a category was chosen.
    @State private var offer: AccountCategoryAnswer.Offer?
    @State private var ruleNote: String?
    @State private var receipts = TransactionReceiptsModel()

    static func deleteMessage(mirror: Bool) -> String {
        if mirror {
            return "Kept stops mirroring this transfer and removes the payment, so the balance is recalculated. It is not created again."
        }
        return "This manual payment will be removed and the balance recalculated."
    }

    private func close() {
        if let onClose { onClose() } else { dismiss() }
    }

    private var messageBinding: Binding<String?> {
        Binding(
            get: { store.message },
            set: { store.message = $0 }
        )
    }

    var body: some View {
        NavigationStack {
            content
                .readableWidth()
                .navigationTitle("Payment")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .confirmationAction) {
                        Button("Done") { close() }
                    }
                }
        }
        .messageAlert(messageBinding)
        .onAppear { receipts.visible = true }
        .onDisappear { receipts.visible = false }
    }

    @ViewBuilder
    private var content: some View {
        if let page = store.state.value, let transaction = page.transaction(withId: transactionId) {
            detail(page, transaction)
        } else {
            ContentUnavailableView("Payment not found", systemImage: "questionmark.circle")
        }
    }

    private func detail(_ page: AccountPage, _ transaction: AccountPage.Tx) -> some View {
        List {
            summary(page, transaction)
            categorySection(page, transaction)
            if let files = page.receipts {
                TransactionReceiptsSection(
                    model: receipts,
                    store: store,
                    transactionId: transaction.id,
                    receipts: files[transaction.id] ?? []
                )
            }
            details(page, transaction)
            AccountTransferSection(store: store, transaction: transaction, onOpenAccount: { accountId in
                close()
                router.push(.account(accountId))
            })
            taxSection(transaction)
            if transaction.source != "import" {
                deleteSection(transaction)
            }
        }
        .modifier(TransactionReceiptPresentations(model: receipts, store: store, transactionId: transaction.id))
        .sheet(isPresented: $editing) {
            AccountTransactionFormSheet(store: store, account: page.account, transaction: transaction)
        }
        .confirmationDialog(
            transaction.source == "mirror" ? "Remove this payment?" : "Delete this payment?",
            isPresented: $confirmDelete,
            titleVisibility: .visible
        ) {
            Button(transaction.source == "mirror" ? "Remove" : "Delete", role: .destructive) {
                Task { await delete(transaction) }
            }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text(Self.deleteMessage(mirror: transaction.source == "mirror"))
        }
    }

    // MARK: Sections

    private func summary(_ page: AccountPage, _ transaction: AccountPage.Tx) -> some View {
        Section {
            VStack(alignment: .leading, spacing: 6) {
                Text(AccountsLogic.title(transaction)).font(.title3.weight(.semibold))
                HStack(spacing: 4) {
                    Text(formats.date(transaction.bookingDate)).font(.subheadline).foregroundStyle(.secondary)
                    if transaction.source == "manual" { Pill("Added by hand") }
                    if transaction.reversal { Pill("Reversal") }
                }
                AmountText(transaction.amount, transaction.currency, tone: .signed, showPlus: true)
                    .font(.largeTitle.weight(.semibold))
                if page.account.shareBps < AccountsLogic.fullShareBps {
                    shareLine(transaction, shareBps: page.account.shareBps)
                }
            }
            .padding(.vertical, 2)
            links(page.transactionLinks[transaction.id] ?? [])
        }
    }

    private func shareLine(_ transaction: AccountPage.Tx, shareBps: Int) -> some View {
        HStack(spacing: 4) {
            Text("My share")
            AmountText(AccountsLogic.shareOf(transaction.amount, shareBps), transaction.currency, tone: .signed, showPlus: true)
        }
        .font(.caption)
        .foregroundStyle(.secondary)
    }

    @ViewBuilder
    private func links(_ links: [AccountPage.ExternalLink]) -> some View {
        ForEach(links) { link in
            if let url = URL(string: link.url), url.scheme == "https" || url.scheme == "http" {
                Link(destination: url) {
                    Label(link.label, systemImage: "arrow.up.right.square")
                }
            }
        }
    }

    private func details(_ page: AccountPage, _ transaction: AccountPage.Tx) -> some View {
        Section {
            if let name = transaction.counterpartyName, !name.isEmpty {
                LabeledContent(transaction.amount < 0 ? "Paid to" : "From") { Text(name).multilineTextAlignment(.trailing) }
            }
            if let description = transaction.description, !description.isEmpty {
                LabeledContent("Description") { Text(description).multilineTextAlignment(.trailing) }
            }
            if let valueDate = transaction.valueDate, valueDate != transaction.bookingDate {
                LabeledContent("Value date", value: formats.date(valueDate))
            }
            ibanRow(transaction)
            referenceRow(transaction)
            if let original = transaction.originalAmount, let currency = transaction.originalCurrency {
                LabeledContent("Original") { AmountText(original, currency) }
            }
            if let note = transaction.note, !note.isEmpty {
                LabeledContent("Note") { Text(note).multilineTextAlignment(.trailing) }
            }
            Button(AccountsLogic.isLocked(transaction) ? "Edit note" : "Edit payment") { editing = true }
            if transaction.source == "import" {
                Button("Import history") {
                    close()
                    router.push(.accountImports(page.account.id))
                }
            }
        } footer: {
            sourceNote(transaction)
        }
    }

    @ViewBuilder
    private func sourceNote(_ transaction: AccountPage.Tx) -> some View {
        if transaction.source == "import" {
            Text("From a bank statement. To remove it, undo the import in the import history.")
        } else if transaction.source == "mirror" {
            let origin: String = transaction.mirrorOf.map { " in " + $0.accountName } ?? ""
            let missing = transaction.mirrorOf?.noBankCounterpart == true
            VStack(alignment: .leading, spacing: 4) {
                Text("Kept added this from a transfer\(origin). A bank statement that contains it will replace it.")
                if missing {
                    Text("Your bank statement covers this date but does not contain this payment. Check it with your bank.")
                        .foregroundStyle(KeptColor.warning)
                }
            }
        }
    }

    private func taxSection(_ transaction: AccountPage.Tx) -> some View {
        let hasTax = transaction.taxYear != nil || transaction.deductionYear != nil
        let expanded = Binding<Bool>(
            get: { taxOpen ?? hasTax },
            set: { taxOpen = $0 }
        )
        return Section {
            DisclosureGroup("Tax options", isExpanded: expanded) {
                AccountYearField(
                    store: store,
                    transactionId: transaction.id,
                    title: "Tax payment for year",
                    hint: "For a payment to the tax office. Leave empty for anything else.",
                    action: "setTaxYear",
                    field: "taxYear",
                    initial: transaction.taxYear
                )
                AccountYearField(
                    store: store,
                    transactionId: transaction.id,
                    title: "Deduct in year",
                    hint: "Counts this payment in the tax deductions of that year instead of its booking year. Leave empty to use the booking year. This is not a tax payment.",
                    action: "setDeductionYear",
                    field: "deductionYear",
                    initial: transaction.deductionYear
                )
            }
        }
    }

    @ViewBuilder
    private func ibanRow(_ transaction: AccountPage.Tx) -> some View {
        let mode = session?.preferences.ibanDisplay ?? "full"
        if let iban = transaction.counterpartyIban, mode != "hidden" {
            let text = showIban ? AccountsLogic.formatIban(iban) : (AccountsLogic.displayIban(iban, mode: mode) ?? "")
            LabeledContent("IBAN") {
                VStack(alignment: .trailing, spacing: 2) {
                    Text(text).font(.system(.footnote, design: .monospaced)).multilineTextAlignment(.trailing)
                    if mode == "masked" {
                        Button(showIban ? "Hide" : "Show") { showIban.toggle() }
                            .font(.caption)
                            .buttonStyle(.borderless)
                    }
                }
            }
        }
    }

    @ViewBuilder
    private func referenceRow(_ transaction: AccountPage.Tx) -> some View {
        if let reference = transaction.reference, !reference.isEmpty {
            let kind = transaction.referenceType.map { " (\($0))" } ?? ""
            LabeledContent("Reference") {
                Text("\(reference)\(kind)").font(.system(.footnote, design: .monospaced)).multilineTextAlignment(.trailing)
            }
        }
    }

    private func categorySection(_ page: AccountPage, _ transaction: AccountPage.Tx) -> some View {
        Section {
            AccountCategoryPicker(categories: page.categories, selection: transaction.categoryId) { category in
                Task { await setCategory(transaction, category) }
            }
            offerRow(page, transaction)
            if !(transaction.splits ?? []).isEmpty || TransactionSplitLogic.offered(transaction, page: page) {
                TransactionSplitSection(store: store, page: page, transaction: transaction)
            }
        }
    }

    @ViewBuilder
    private func offerRow(_ page: AccountPage, _ transaction: AccountPage.Tx) -> some View {
        if let offer, let category = page.category(withId: offer.categoryId) {
            let name = AccountsLogic.categoryLabel(category, page.categories)
            let title: String = "Always use \(name) for \(offer.payee)"
            Button {
                Task { await alwaysCategorize(transaction, offer) }
            } label: {
                Label(title, systemImage: "wand.and.stars")
            }
            .disabled(store.busy)
        } else if let ruleNote {
            Text(ruleNote).font(.footnote).foregroundStyle(.secondary)
        }
    }

    private func deleteSection(_ transaction: AccountPage.Tx) -> some View {
        Section {
            Button(role: .destructive) {
                confirmDelete = true
            } label: {
                Label(transaction.source == "mirror" ? "Remove" : "Delete payment", systemImage: "trash")
            }
        }
    }

    // MARK: Actions

    private func setCategory(_ transaction: AccountPage.Tx, _ category: String?) async {
        offer = nil
        ruleNote = nil
        var form = FormFields()
        form.set("transactionId", transaction.id)
        form.set("categoryId", category ?? "")
        guard let result = await store.submit("setCategory", form: form, showRefusal: true) else { return }
        // An older server answers without an offer.
        offer = (try? result.decode(AccountCategoryAnswer.self))?.offer
    }

    private func alwaysCategorize(_ transaction: AccountPage.Tx, _ accepted: AccountCategoryAnswer.Offer) async {
        var form = FormFields()
        form.set("transactionId", transaction.id)
        form.set("categoryId", accepted.categoryId)
        guard let result = await store.submit("alwaysCategorize", form: form, showRefusal: true) else { return }
        offer = nil
        let answer = try? result.decode(AccountRuleAnswer.self)
        ruleNote = AccountsLogic.ruleAddedText(answer?.categorized ?? 0)
    }

    private func delete(_ transaction: AccountPage.Tx) async {
        var form = FormFields()
        form.set("transactionId", transaction.id)
        let result = await store.submit("deleteTransaction", form: form, showRefusal: true)
        if result != nil { close() }
    }
}

/// The year a transaction counts for: a tax payment ("taxYear") or a deduction ("deductionYear"). Empty clears it.
struct AccountYearField: View {
    let store: PageStore<AccountPage>
    let transactionId: String
    let title: String
    let hint: String
    let action: String
    let field: String

    @State private var text: String

    init(
        store: PageStore<AccountPage>,
        transactionId: String,
        title: String,
        hint: String,
        action: String,
        field: String,
        initial: Int?
    ) {
        self.store = store
        self.transactionId = transactionId
        self.title = title
        self.hint = hint
        self.action = action
        self.field = field
        var start = ""
        if let initial { start = String(initial) }
        _text = State(initialValue: start)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(title).font(.subheadline)
            HStack {
                TextField("Year", text: $text)
                    .keyboardType(.numberPad)
                Button("Save") {
                    Task { await save() }
                }
                .buttonStyle(.borderless)
                .disabled(store.busy)
            }
            FieldError(store.formErrors[field])
            Text(hint).font(.caption).foregroundStyle(.secondary)
        }
    }

    private func save() async {
        var form = FormFields()
        form.set("transactionId", transactionId)
        form.set(field, text.trimmingCharacters(in: .whitespaces))
        await store.submit(action, form: form)
    }
}

/// Add a manual transaction with the short form, or edit one (a full edit for manual rows, the note only for imported
/// and mirrored rows).
struct AccountTransactionFormSheet: View {
    let store: PageStore<AccountPage>
    let account: AccountPage.Account
    let transaction: AccountPage.Tx?
    /// A new payment waits on this device, because the server could not be reached.
    let onKept: () -> Void

    @State private var outgoing: Bool
    @State private var amount: String
    @State private var bookingDate: String
    @State private var valueDate: String
    @State private var counterpartyName: String
    @State private var counterpartyIban: String
    @State private var description: String
    @State private var reference: String
    @State private var note: String
    /// What the short form holds while adding.
    @State private var draft = PaymentDraft(bookingDate: Formats.isoDate(Date()))

    init(
        store: PageStore<AccountPage>,
        account: AccountPage.Account,
        transaction: AccountPage.Tx?,
        onKept: @escaping () -> Void = {}
    ) {
        self.store = store
        self.account = account
        self.transaction = transaction
        self.onKept = onKept
        _outgoing = State(initialValue: (transaction?.amount ?? -1) < 0)
        var amountText = ""
        if let transaction { amountText = Formats.amountInput(Int64(transaction.amount.magnitude), account.currency) }
        _amount = State(initialValue: amountText)
        _bookingDate = State(initialValue: transaction?.bookingDate ?? Formats.isoDate(Date()))
        _valueDate = State(initialValue: transaction?.valueDate ?? "")
        _counterpartyName = State(initialValue: transaction?.counterpartyName ?? "")
        _counterpartyIban = State(initialValue: transaction?.counterpartyIban ?? "")
        _description = State(initialValue: transaction?.description ?? "")
        _reference = State(initialValue: transaction?.reference ?? "")
        _note = State(initialValue: transaction?.note ?? "")
    }

    private var noteOnly: Bool {
        guard let transaction else { return false }
        return AccountsLogic.isLocked(transaction)
    }

    var body: some View {
        FormSheet(
            transaction == nil ? "Add payment" : (noteOnly ? "Edit note" : "Edit payment"),
            busy: store.busy,
            error: store.formErrors["form"],
            submitLabel: transaction == nil ? "Add" : "Save"
        ) {
            await save()
        } content: {
            if transaction == nil {
                addFields
            } else {
                if !noteOnly { fields }
                Section("Note") {
                    TextField("Note (optional)", text: $note, axis: .vertical).lineLimit(1 ... 5)
                    FieldError(store.formErrors["note"])
                }
            }
        }
    }

    @ViewBuilder
    private var fields: some View {
        Section {
            DateField("Booking date", value: $bookingDate)
            FieldError(store.formErrors["bookingDate"])
            DateField("Value date", value: $valueDate, optional: true)
            FieldError(store.formErrors["valueDate"])
            Picker("Direction", selection: $outgoing) {
                Text("Out").tag(true)
                Text("In").tag(false)
            }
            .pickerStyle(.segmented)
            AmountField("Amount", text: $amount, currency: account.currency)
            FieldError(store.formErrors["amount"])
        } footer: {
            Text("Recorded by hand, in \(account.currency).")
        }
        Section {
            TextField("Counterparty (optional)", text: $counterpartyName)
            FieldError(store.formErrors["counterpartyName"])
            TextField("Counterparty IBAN (optional)", text: $counterpartyIban)
                .textInputAutocapitalization(.characters)
                .autocorrectionDisabled()
            FieldError(store.formErrors["counterpartyIban"])
            TextField("Description (optional)", text: $description)
            FieldError(store.formErrors["description"])
            TextField("Reference (optional)", text: $reference)
                .autocorrectionDisabled()
            FieldError(store.formErrors["reference"])
        }
    }

    private var addFields: some View {
        let categories = store.state.value?.categories ?? []
        let choices: [PaymentCategoryChoice] = AccountsLogic.sortedCategories(categories).map { category in
            PaymentCategoryChoice(id: category.id, label: AccountsLogic.categoryLabel(category, categories))
        }
        return AddPaymentFields(draft: $draft, currency: account.currency, categories: choices, errors: store.formErrors) {
            EmptyView()
        }
    }

    /// The amount as the server parses it: the sign of the direction in front of what was typed.
    private func signedAmount() -> String {
        var text = amount.trimmingCharacters(in: .whitespaces)
        if text.isEmpty { return "" }
        if text.hasPrefix("-") {
            return text
        }
        if text.hasPrefix("+") {
            text.removeFirst()
            return text
        }
        return outgoing ? "-" + text : text
    }

    private func add() async -> Bool {
        let form = draft.form
        let target = account
        let result = await store.submit {
            try await SDKClient.shared.addPayment(
                form,
                accountId: target.id,
                accountName: target.name,
                currency: target.currency
            )
        }
        guard let result else { return false }
        if result.waiting { onKept() }
        return true
    }

    private func save() async -> Bool {
        guard let transaction else { return await add() }
        var form = FormFields()
        form.set("transactionId", transaction.id)
        if !noteOnly {
            form.set("bookingDate", bookingDate)
            form.set("valueDate", valueDate)
            form.set("amount", signedAmount())
            form.set("counterpartyName", counterpartyName)
            form.set("counterpartyIban", counterpartyIban)
            form.set("description", description)
            form.set("reference", reference)
        }
        form.set("note", note)
        let result = await store.submit("updateTransaction", form: form)
        return result != nil
    }
}
