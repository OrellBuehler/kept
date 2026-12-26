import SwiftUI

// MARK: - Year form

struct Pillar3aYearSheet: View {
    let store: PageStore<Pillar3aPage>
    let year: Pillar3aPage.Year

    @State private var deduction: String
    @State private var income: String

    init(store: PageStore<Pillar3aPage>, year: Pillar3aPage.Year) {
        self.store = store
        self.year = year
        _deduction = State(initialValue: year.deduction)
        var text = ""
        if let value = year.earnedIncome { text = Formats.amountInput(value, "CHF") }
        _income = State(initialValue: text)
    }

    var body: some View {
        FormSheet(
            "Deduction for \(year.year)",
            busy: store.busy,
            error: store.formErrors["form"]
        ) {
            return await save()
        } content: {
            Section {
                Picker("Deduction", selection: $deduction) {
                    ForEach(Pillar3aText.deductions, id: \.self) { value in
                        Text(Pillar3aText.deductionLabel(value)).tag(value)
                    }
                }
                FieldError(store.formErrors["deduction"])
                if deduction == "large" {
                    AmountField("Net earned income", text: $income, currency: "CHF")
                    FieldError(store.formErrors["earnedIncome"])
                }
            } footer: {
                if year.settingInherited {
                    Text("Carried over from the previous year until you save.")
                }
            }
        }
    }

    private func save() async -> Bool {
        let form = Pillar3aText.yearForm(year: year.year, deduction: deduction, earnedIncome: income)
        let result = await store.submit("setYear", form: form)
        return result != nil
    }
}

// MARK: - Contribution form

struct Pillar3aContributionSheet: View {
    let store: PageStore<Pillar3aPage>
    let contribution: Pillar3aPage.Contribution?
    let portfolios: [Pillar3aPage.Portfolio]
    let gaps: [Pillar3aPage.Gap]

    @State private var kind: String
    @State private var date: String
    @State private var amount: String
    @State private var portfolioId: String
    @State private var selectedYears: [Int]
    @State private var note: String
    @State private var check: Pillar3aBuyInCheck?
    @State private var checking = false
    @State private var checkFailed = false
    @Environment(\.formats) private var formats

    init(
        store: PageStore<Pillar3aPage>,
        contribution: Pillar3aPage.Contribution?,
        presetKind: String?,
        portfolios: [Pillar3aPage.Portfolio],
        gaps: [Pillar3aPage.Gap]
    ) {
        self.store = store
        self.contribution = contribution
        self.portfolios = portfolios
        self.gaps = gaps
        _kind = State(initialValue: presetKind ?? contribution?.kind ?? "ordinary")
        _date = State(initialValue: contribution?.date ?? Formats.isoDate(Date()))
        var amountText = ""
        if let contribution { amountText = Formats.amountInput(contribution.amount, "CHF") }
        _amount = State(initialValue: amountText)
        _portfolioId = State(initialValue: contribution?.portfolioId ?? portfolios.first?.portfolioId ?? "")
        _selectedYears = State(initialValue: contribution?.gapYears ?? [])
        _note = State(initialValue: contribution?.note ?? "")
    }

    private var detected: Bool { contribution?.source == "detected" }

    /// Gap years this buy-in may still close: open ones, plus those it holds.
    private var candidates: [Pillar3aPage.Gap] {
        gaps.filter { gap in
            guard let closer = gap.closedBy else { return true }
            if let own = contribution?.id, own == closer { return true }
            return false
        }
    }

    private var checkKey: String {
        let years = Pillar3aText.yearsText(selectedYears, separator: ",")
        return "\(kind)|\(date)|\(amount)|\(years)"
    }

    var body: some View {
        FormSheet(
            contribution == nil ? "Add contribution" : "Edit contribution",
            busy: store.busy,
            error: store.formErrors["form"],
            submitLabel: contribution == nil ? "Add" : "Save",
            submitDisabled: portfolios.isEmpty
        ) {
            return await save()
        } content: {
            mainSection
            if kind == "buy_in" {
                buyInSection
            }
            noteSection
        }
        .task(id: checkKey) {
            await runCheck()
        }
    }

    // MARK: Sections

    @ViewBuilder
    private var mainSection: some View {
        Section {
            if detected, let contribution {
                LabeledContent(contribution.portfolioName) {
                    AmountText(contribution.amount, "CHF").fontWeight(.semibold)
                }
            } else {
                Picker("Portfolio", selection: $portfolioId) {
                    ForEach(portfolios) { portfolio in
                        Text(portfolio.name + " · " + portfolio.accountName).tag(portfolio.portfolioId)
                    }
                }
                FieldError(store.formErrors["portfolioId"])
                AmountField("Amount", text: $amount, currency: "CHF")
                FieldError(store.formErrors["amount"])
            }
            DateField("Credit date", value: $date)
            FieldError(store.formErrors["date"])
            Picker("Type", selection: $kind) {
                Text("Ordinary").tag("ordinary")
                Text("Buy-in").tag("buy_in")
            }
            FieldError(store.formErrors["kind"])
        } footer: {
            Text(detected
                ? "Detected from a payment. The amount comes from the payment; set the date it was credited if it differs. The year it was credited sets the tax year."
                : "Record a payment the app cannot see, e.g. one from an account you do not track. The year it was credited sets the tax year.")
        }
    }

    @ViewBuilder
    private var buyInSection: some View {
        Section {
            if candidates.isEmpty {
                Text("No open gap years. Buy-ins can close gaps from 2025 on, for years before the current one.")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
            ForEach(candidates) { gap in
                Toggle(isOn: yearBinding(gap.year)) {
                    gapLabel(gap)
                }
            }
            FieldError(store.formErrors["gapYears"])
            checkRows
        } header: {
            Text("Gap years to close")
        }
    }

    private func gapLabel(_ gap: Pillar3aPage.Gap) -> some View {
        HStack(spacing: 6) {
            Text(String(gap.year)).monospacedDigit()
            Text("gap").font(.caption).foregroundStyle(.secondary)
            AmountText(gap.gap, "CHF").font(.caption)
        }
    }

    @ViewBuilder
    private var checkRows: some View {
        if checking {
            Text("Checking the buy-in rules").font(.caption).foregroundStyle(.secondary)
        }
        if checkFailed {
            Text("Could not check the buy-in rules. Saving still validates them.")
                .font(.footnote)
                .foregroundStyle(KeptColor.negative)
        }
        if let check {
            ForEach(Array(check.errors.enumerated()), id: \.offset) { _, message in
                Label(message, systemImage: "xmark.circle")
                    .font(.footnote)
                    .foregroundStyle(KeptColor.negative)
            }
            ForEach(Array(check.warnings.enumerated()), id: \.offset) { _, message in
                Label(message, systemImage: "exclamationmark.triangle")
                    .font(.footnote)
                    .foregroundStyle(KeptColor.warning)
            }
        }
    }

    @ViewBuilder
    private var noteSection: some View {
        Section {
            TextField("Note (optional)", text: $note)
            FieldError(store.formErrors["note"])
        }
    }

    // MARK: Logic

    private func yearBinding(_ year: Int) -> Binding<Bool> {
        Binding(
            get: { selectedYears.contains(year) },
            set: { on in
                var years = selectedYears.filter { $0 != year }
                if on { years.append(year) }
                selectedYears = years
            }
        )
    }

    private func runCheck() async {
        if kind != "buy_in" {
            check = nil
            checkFailed = false
            checking = false
            return
        }
        do {
            try await Task.sleep(for: .milliseconds(300))
        } catch {
            return
        }
        checking = true
        let query = Pillar3aText.checkQuery(
            date: date,
            amount: amount.trimmingCharacters(in: .whitespaces),
            gapYears: selectedYears,
            key: contribution?.key
        )
        do {
            let result = try await SDKClient.shared.endpoint(
                "pillar-3a/buy-in-check",
                query: query,
                as: Pillar3aBuyInCheck.self
            )
            check = result
            checkFailed = false
        } catch let error as KeptError {
            // A refused request means incomplete input (a half-typed date): nothing to check yet.
            check = nil
            checkFailed = error.kind != .rejected
        } catch {
            // Cancelled by a newer input: leave the state to the newer check.
            return
        }
        checking = false
    }

    private func save() async -> Bool {
        let form = Pillar3aText.contributionForm(
            contribution: contribution,
            portfolioId: portfolioId,
            amount: amount,
            date: date,
            kind: kind,
            gapYears: selectedYears,
            note: note
        )
        let action = contribution == nil ? "addContribution" : "updateContribution"
        guard let result = await store.submit(action, form: form) else { return false }
        if let saved = try? result.decode(Pillar3aSaved.self), let warnings = saved.warnings, !warnings.isEmpty {
            store.message = warnings.joined(separator: "\n")
        }
        return true
    }
}
