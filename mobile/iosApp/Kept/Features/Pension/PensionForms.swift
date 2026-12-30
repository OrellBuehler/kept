import SwiftUI

/// Adds a certificate or changes one: the numbers are copied from the paper, or read from a document of it.
struct PensionCertificateSheet: View {
    let store: PageStore<PensionPage>
    let certificate: PensionPage.Certificate?
    /// The server can read a document; one before 0.11.0 cannot.
    let readsDocuments: Bool
    private let choices: [PensionPage.AccountRef]

    @State private var draft: PensionCertificateDraft
    @State private var showMore: Bool
    @State private var showFiles = false
    @State private var showPhotos = false
    @State private var showScanner = false
    @State private var reading = false
    @State private var readError: String?
    @State private var found: PensionRead.Certificate?
    /// The earlier ages of the document read last.
    @State private var foundRows: [PensionEarlyRow] = []

    init(
        store: PageStore<PensionPage>,
        certificate: PensionPage.Certificate?,
        readsDocuments: Bool,
        accounts: [PensionPage.AccountRef],
        defaultAccountId: String?
    ) {
        self.store = store
        self.certificate = certificate
        self.readsDocuments = readsDocuments
        let choices = PensionLogic.accountChoices(accounts, certificate: certificate)
        self.choices = choices
        let start = PensionCertificateDraft(
            certificate: certificate,
            choices: choices,
            defaultAccountId: defaultAccountId
        )
        _draft = State(initialValue: start)
        _showMore = State(initialValue: PensionLogic.hasMore(certificate))
    }

    var body: some View {
        FormSheet(
            certificate == nil ? "Add certificate" : "Edit certificate",
            busy: store.busy,
            error: PensionLogic.formError(store.formErrors, shown: shownFields),
            onSubmit: { await save() },
            content: { fields }
        )
        .billDocumentSources(
            showFiles: $showFiles,
            showPhotos: $showPhotos,
            showScanner: $showScanner,
            onPicked: { document in Task { await read(document) } },
            onFailed: { message in readError = message }
        )
    }

    private var naming: Bool {
        PensionLogic.namesFund(draft, choices: choices)
    }

    private var shownFields: Set<String> {
        var names: Set<String> = [
            "accountId", "asOf", "savings", "projected", "interest", "yearlyPension", "maxBuyIn", "homeWithdrawal",
            "earlyAge", "earlyCapital", "earlyPension",
        ]
        if naming { names.insert("accountName") }
        return names
    }

    @ViewBuilder
    private var fields: some View {
        if readsDocuments { documentSection }
        accountSection
        savingsSection
        pensionSection
        moreSection
    }

    private var documentSection: some View {
        Section {
            BillDocumentButtons(showFiles: $showFiles, showPhotos: $showPhotos, showScanner: $showScanner, disabled: reading)
            if reading {
                HStack(spacing: 8) {
                    ProgressView()
                    Text("Reading the certificate\u{2026}").foregroundStyle(.secondary)
                }
            }
            if let readError {
                Text(readError).font(.footnote).foregroundStyle(KeptColor.negative)
            } else if let found {
                Text(PensionLogic.readSentence(found)).font(.footnote)
            }
        } header: {
            Text("Fill in from your certificate")
        } footer: {
            Text("Your server reads the document and does not keep it.")
        }
    }

    @ViewBuilder
    private var accountSection: some View {
        let errors = PensionLogic.fundErrors(store.formErrors, naming: naming)
        if !choices.isEmpty {
            Section {
                Picker("Pension fund", selection: $draft.accountId) {
                    ForEach(choices) { account in
                        Text(account.name).tag(account.id)
                    }
                    Text("Another pension fund").tag("")
                }
                FieldError(errors.choice)
            } footer: {
                Text("Each fund has its own account.")
            }
        }
        if naming {
            nameSection(error: errors.name)
        }
    }

    private func nameSection(error: String?) -> some View {
        let label: String = choices.isEmpty ? "Pension fund" : "Name of the fund"
        return Section {
            PensionField(label, error: error) {
                TextField(label, text: $draft.accountName)
            }
        }
    }

    private var savingsSection: some View {
        Section {
            PensionField(
                nil,
                hint: "German: Vorsorgeausweis per, gültig ab. French: valable dès le.",
                error: store.formErrors["asOf"]
            ) {
                DateField("As of", value: $draft.asOf, optional: true)
            }
            amountRow(
                "Savings today",
                text: $draft.savings,
                field: "savings",
                prompt: "Amount",
                hint: "German: Altersguthaben, Sparguthaben, Austrittsleistung. French: avoir de vieillesse."
            )
            amountRow(
                "Projected savings at 65",
                text: $draft.projected,
                field: "projected",
                prompt: "Amount",
                hint: "With interest. German: Projiziertes Altersguthaben mit Zins. French: avoir projeté avec intérêts."
            )
            PensionField(
                "Projection interest in %",
                hint: "German: Projektionszinssatz. French: taux de projection. Not on the certificate? Leave it.",
                error: store.formErrors["interest"]
            ) {
                AmountField(
                    "Projection interest in %",
                    text: $draft.interest,
                    currency: "%",
                    prompt: PensionLogic.defaultInterest
                )
            }
        } footer: {
            Text("The numbers are on your pension certificate (Vorsorgeausweis, certificat de prévoyance).")
        }
    }

    private var pensionSection: some View {
        Section {
            amountRow(
                "Yearly pension at 65 (optional)",
                text: $draft.yearlyPension,
                field: "yearlyPension",
                prompt: "Optional",
                hint: "German: Jährliche Altersrente. French: rente de vieillesse annuelle. Leave empty if the fund pays capital only."
            )
            amountRow(
                "Maximum buy-in (optional)",
                text: $draft.maxBuyIn,
                field: "maxBuyIn",
                prompt: "Optional",
                hint: "German: Maximale Einkaufssumme. French: somme de rachat maximale."
            )
        }
    }

    private var moreSection: some View {
        Section {
            DisclosureGroup("More", isExpanded: $showMore) {
                amountRow(
                    "Withdrawn for a home",
                    text: $draft.homeWithdrawal,
                    field: "homeWithdrawal",
                    prompt: "Optional",
                    hint: "Only what is not paid back. German: WEF-Vorbezug. French: versement anticipé EPL."
                )
                earlyIntro
                ForEach($draft.early) { $row in
                    PensionEarlyFields(row: $row, onRemove: { remove(row.id) })
                }
                ForEach(PensionLogic.earlyErrors(store.formErrors), id: \.self) { message in
                    FieldError(message)
                }
                if draft.early.count < PensionLogic.maxEarlyRows {
                    Button {
                        draft.early.append(PensionEarlyRow())
                    } label: {
                        Label("Add an age", systemImage: "plus")
                    }
                }
            }
        } footer: {
            Text("Home withdrawal, retiring earlier (optional)")
        }
    }

    private var earlyIntro: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text("Retiring earlier").font(.headline)
            Text("One line per age on the certificate. German: Vorzeitige Pensionierung. French: retraite anticipée.")
                .font(.caption)
                .foregroundStyle(.secondary)
        }
    }

    private func amountRow(
        _ label: String,
        text: Binding<String>,
        field: String,
        prompt: String,
        hint: String
    ) -> some View {
        PensionField(label, hint: hint, error: store.formErrors[field]) {
            AmountField(label, text: text, currency: PensionLogic.currency, prompt: prompt)
        }
    }

    private func remove(_ id: UUID) {
        draft.early.removeAll { $0.id == id }
    }

    /// Fills in the form with what the server finds in the document; nothing is saved.
    private func read(_ document: BillPickedDocument) async {
        if reading { return }
        reading = true
        readError = nil
        found = nil
        defer { reading = false }
        var form = FormFields()
        form.file("file", name: document.name, contentType: "application/pdf", data: document.data)
        do {
            let result = try await SDKClient.shared.action("pension", "readCertificate", form: form)
            guard result.ok else {
                readError = result.message ?? "The certificate could not be read."
                return
            }
            let answer = try result.decode(PensionRead.self).certificate
            draft.fill(answer, before: foundRows)
            foundRows = (answer.early ?? []).isEmpty ? [] : draft.early
            found = answer
            if PensionLogic.hasMore(answer) { showMore = true }
        } catch let error as KeptError {
            readError = error.message
        } catch {
            readError = "The certificate could not be read."
        }
    }

    private func save() async -> Bool {
        let form = PensionLogic.certificateForm(draft, choices: choices)
        guard let result = await store.submit("saveCertificate", form: form) else {
            if PensionLogic.moreHasError(store.formErrors) { showMore = true }
            return false
        }
        if let saved = try? result.decode(PensionSaved.self), saved.balanceKept == true {
            store.message = "Saved. The account already had another balance on that day, which stays."
        }
        return true
    }
}

/// Birth month, canton, AHV pension and monthly spending: one form, which replaces the whole profile.
struct PensionProfileSheet: View {
    let store: PageStore<PensionPage>
    let spending: PensionPage.Spending?
    /// Empty when the server does not ask for the canton.
    let cantons: [PensionPage.Canton]

    @State private var draft: PensionProfileDraft
    @Environment(\.formats) private var formats

    init(store: PageStore<PensionPage>, page: PensionPage) {
        self.store = store
        spending = page.spending
        cantons = page.cantons ?? []
        _draft = State(initialValue: PensionProfileDraft(page.profile))
    }

    var body: some View {
        FormSheet(
            "You",
            busy: store.busy,
            error: PensionLogic.formError(
                store.formErrors,
                shown: [
                    "birthMonth", "canton", "ahvSource", "ahvMonthly", "ahvIncome", "ahvMissingYears", "monthlySpending",
                ]
            ),
            onSubmit: { await save() },
            content: { fields }
        )
    }

    @ViewBuilder
    private var fields: some View {
        Section {
            Text("What the estimate needs besides your certificate.").foregroundStyle(.secondary)
        }
        birthSection
        if !cantons.isEmpty { cantonSection }
        ahvSection
        spendingSection
    }

    private var birthSection: some View {
        let names: [String] = PensionLogic.monthNames(formats.locale)
        return Section {
            Picker("Month", selection: $draft.month) {
                Text("Choose").tag("")
                ForEach(Array(names.enumerated()), id: \.offset) { index, name in
                    Text(name).tag(PensionLogic.monthValue(index + 1))
                }
            }
            LabeledContent("Year") {
                TextField("Year", text: $draft.year)
                    .keyboardType(.numberPad)
                    .multilineTextAlignment(.trailing)
            }
            FieldError(store.formErrors["birthMonth"])
        } header: {
            Text("Birth month")
        }
    }

    private var cantonSection: some View {
        let married = Binding<Bool>(get: { draft.married ?? false }, set: { draft.married = $0 })
        return Section {
            Picker("Canton", selection: $draft.canton) {
                Text("Not filled in").tag("")
                ForEach(cantons) { canton in
                    Text(canton.name).tag(canton.code)
                }
            }
            FieldError(store.formErrors["canton"])
            Toggle("Married or in a registered partnership", isOn: married)
        } footer: {
            Text("Optional. For the tax when a lump sum or pillar 3a is paid out.")
        }
    }

    private var ahvSection: some View {
        Section {
            Picker("AHV pension", selection: $draft.source) {
                if draft.source.isEmpty { Text("Choose").tag("") }
                Text("I have the official projection").tag("amount")
                Text("Estimate it").tag("estimate")
                Text("None").tag("none")
            }
            FieldError(store.formErrors["ahvSource"])
            if draft.source == "amount" {
                officialFields
            } else if draft.source == "estimate" {
                estimateFields
            }
        } footer: {
            Text("The compensation office makes an official projection, usually free of charge. The two AHV pensions of a married couple are capped together.")
        }
    }

    private var officialFields: some View {
        PensionField(
            "AHV pension a month at 65",
            hint: "Without the 13th pension.",
            error: store.formErrors["ahvMonthly"]
        ) {
            AmountField(
                "AHV pension a month at 65",
                text: $draft.ahvMonthly,
                currency: PensionLogic.currency,
                prompt: "Amount"
            )
        }
    }

    @ViewBuilder
    private var estimateFields: some View {
        PensionField(
            "Average yearly income",
            hint: "Over your working life. A rough estimate: income splitting, child-raising credits and revaluation are not included.",
            error: store.formErrors["ahvIncome"]
        ) {
            AmountField(
                "Average yearly income",
                text: $draft.ahvIncome,
                currency: PensionLogic.currency,
                prompt: "Amount"
            )
        }
        PensionField("Missing contribution years (optional)", error: store.formErrors["ahvMissingYears"]) {
            TextField("Missing contribution years (optional)", text: $draft.missingYears)
                .keyboardType(.numberPad)
        }
    }

    private var spendingSection: some View {
        Section {
            PensionField(
                "Monthly spending (optional)",
                hint: PensionLogic.spendingHint(spending),
                error: store.formErrors["monthlySpending"]
            ) {
                AmountField(
                    "Monthly spending (optional)",
                    text: $draft.spending,
                    currency: PensionLogic.currency,
                    prompt: PensionLogic.spendingPlaceholder(spending, formats: formats) ?? "Optional"
                )
            }
        }
    }

    private func save() async -> Bool {
        let result = await store.submit("saveProfile", form: PensionLogic.profileForm(draft, withTax: !cantons.isEmpty))
        return result != nil
    }
}

/// The age, savings and yearly pension of one earlier retirement age.
private struct PensionEarlyFields: View {
    @Binding var row: PensionEarlyRow
    let onRemove: () -> Void

    private var removeLabel: String {
        row.age.isEmpty ? "Remove this age" : "Remove age \(row.age)"
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .bottom) {
                PensionField("Age") {
                    TextField("Age", text: $row.age)
                        .keyboardType(.numberPad)
                }
                Button(role: .destructive) {
                    onRemove()
                } label: {
                    Image(systemName: "minus.circle")
                }
                .buttonStyle(.borderless)
                .accessibilityLabel(removeLabel)
            }
            PensionField("Savings") {
                AmountField("Savings", text: $row.capital, currency: PensionLogic.currency, prompt: "Amount")
            }
            PensionField("Yearly pension") {
                AmountField("Yearly pension", text: $row.pension, currency: PensionLogic.currency, prompt: "Amount")
            }
        }
        .padding(.vertical, 2)
    }
}

/// A field of the pension forms: its label, the input, what the paper calls it and the server's error. The input
/// carries the label for VoiceOver; nil where the input shows one itself.
private struct PensionField<Input: View>: View {
    let label: String?
    let hint: String?
    let error: String?
    let input: () -> Input

    init(_ label: String?, hint: String? = nil, error: String? = nil, @ViewBuilder input: @escaping () -> Input) {
        self.label = label
        self.hint = hint
        self.error = error
        self.input = input
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            if let label {
                Text(label).font(.subheadline).accessibilityHidden(true)
            }
            input()
            if let hint {
                Text(hint).font(.caption).foregroundStyle(.secondary)
            }
            FieldError(error)
        }
    }
}
