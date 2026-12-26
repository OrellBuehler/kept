import SwiftUI

/// The preview of an uploaded statement: what would be imported, then confirm or cancel.
struct ImportPendingView: View {
    let pendingId: String

    @State private var store: PageStore<ImportPendingPage>
    @State private var confirmCancel = false
    @State private var showAll = false
    @State private var showDetails = false
    /// The hand-added payments the user says are not the same as the one in the file.
    @State private var separated: Set<String> = []

    @Environment(Router.self) private var router
    @Environment(\.formats) private var formats
    @Environment(\.session) private var session

    init(pendingId: String) {
        self.pendingId = pendingId
        _store = State(initialValue: PageStore<ImportPendingPage>(path: "import/\(pendingId)"))
    }

    var body: some View {
        PageView("Check import", store: store) { page in
            list(page)
        }
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                mappingMenu
            }
        }
        .confirmationDialog("Discard this import?", isPresented: $confirmCancel, titleVisibility: .visible) {
            Button("Discard the file", role: .destructive) {
                leave()
            }
            Button("Keep reviewing", role: .cancel) {}
        } message: {
            Text("The uploaded file is deleted. Nothing is imported.")
        }
    }

    private func list(_ page: ImportPendingPage) -> some View {
        List {
            headerSection(page)
            noticeSections(page)
            manualSection(page.manualMatches ?? [])
            paymentsSection(page)
            if !page.needsMapping {
                detailsSection(page)
            }
        }
        .safeAreaInset(edge: .bottom) {
            actionBar(page)
        }
    }

    @ViewBuilder
    private var mappingMenu: some View {
        if let page = store.state.value, page.isTabular, !page.needsMapping {
            Menu {
                Button("Change the column setup") { openMapping() }
            } label: {
                Label("More", systemImage: "ellipsis.circle")
            }
        }
    }

    private func openMapping() {
        router.push(.importMapping(pendingId))
    }

    private func leave() {
        Task { await store.submit("cancel", reload: false) }
    }

    // MARK: Header

    private func headerSection(_ page: ImportPendingPage) -> some View {
        Section {
            VStack(alignment: .leading, spacing: 6) {
                Text(heading(page)).font(.title2.weight(.semibold))
                Text(facts(page))
                Text(fileLine(page)).font(.caption).foregroundStyle(.secondary)
            }
        }
    }

    private func heading(_ page: ImportPendingPage) -> String {
        if page.needsMapping { return "Set up the columns first" }
        if !page.canConfirm { return "This file cannot be imported" }
        if page.counts.total == 0 { return "No payments found" }
        if page.counts.new == 0 { return "Nothing new to import" }
        return ImportText.plural(page.counts.new, "new payment")
    }

    private func facts(_ page: ImportPendingPage) -> String {
        var parts: [String] = []
        if page.counts.duplicate > 0 { parts.append("\(page.counts.duplicate) already there") }
        let mirrors: Int = page.counts.replacesMirror
        if mirrors > 0 {
            let noun: String = mirrors == 1 ? "a filled-in transfer" : "filled-in transfers"
            parts.append("\(mirrors) replacing \(noun)")
        }
        let manual: Int = page.counts.replacesManual ?? 0
        if manual > 0 { parts.append("\(manual) added by hand before") }
        parts.append("into \(page.account.name)")
        return parts.joined(separator: " · ")
    }

    private func fileLine(_ page: ImportPendingPage) -> String {
        guard let statement = page.statement, statement.fromDate != nil || statement.toDate != nil else {
            return page.fileName
        }
        let period: String = ImportText.period(statement.fromDate, statement.toDate, formats: formats)
        return "\(page.fileName) · \(period)"
    }

    // MARK: Notices

    @ViewBuilder
    private func noticeSections(_ page: ImportPendingPage) -> some View {
        if let at = page.alreadyImportedAt {
            Section {
                Text("This exact file was imported before, on \(ImportText.dateTime(at, locale: formats.locale)). Only payments that are not in the account yet are added.")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
        }
        if let match = page.matchingAccount {
            matchingSection(match)
        }
        if !page.warnings.isEmpty || !page.balanceWarnings.isEmpty {
            warningSection(page)
        }
        if page.step == .setUpColumns {
            Section {
                Text("Kept needs to know which columns hold the date and the amount. You only do this once for this account.")
            }
        }
        if page.step == .checkColumns {
            Section {
                Text("If your bank changed its export, check the column setup again.")
            }
        }
        errorSection(page.errors.filter { $0 != "mapping_required" })
    }

    private func matchingSection(_ match: ImportPendingPage.MatchingAccount) -> some View {
        Section {
            Text("This file looks like it belongs to \(match.name)")
            Button("Import into \(match.name)") {
                Task { await changeAccount(match.id) }
            }
            .disabled(store.busy)
        }
    }

    private func changeAccount(_ accountId: String) async {
        let result = await store.submit("changeAccount", form: FormFields(["accountId": accountId]), showRefusal: true)
        if result != nil { separated = [] }
    }

    private func warningSection(_ page: ImportPendingPage) -> some View {
        Section {
            ForEach(Array(page.warnings.enumerated()), id: \.offset) { _, warning in
                Text(formats.hideAmounts ? SDKClient.shared.maskAmounts(warning) : warning).font(.footnote)
            }
            ForEach(Array(page.balanceWarnings.enumerated()), id: \.offset) { _, warning in
                Text(balanceWarningText(warning)).font(.footnote)
            }
        } header: {
            Text("Check before you import").foregroundStyle(KeptColor.warning)
        }
    }

    private func balanceWarningText(_ warning: ImportPendingPage.BalanceWarning) -> String {
        let file: String = formats.money(warning.fileAmount, warning.currency)
        let ledger: String = formats.money(warning.ledgerAmount, warning.currency)
        let date: String = formats.date(warning.date)
        if warning.code == "opening_mismatch" {
            return "The file starts at \(file) on \(date), but Kept has \(ledger) at the end of the day before. Some payments may be missing."
        }
        return "After this import Kept would show \(ledger) on \(date), but the file says \(file). Some payments may be missing."
    }

    @ViewBuilder
    private func errorSection(_ errors: [String]) -> some View {
        if !errors.isEmpty {
            Section {
                ForEach(Array(errors.enumerated()), id: \.offset) { _, error in
                    Text(error).foregroundStyle(KeptColor.negative)
                }
            }
        }
    }

    // MARK: Added by hand

    @ViewBuilder
    private func manualSection(_ matches: [ImportPendingPage.ManualMatch]) -> some View {
        if !matches.isEmpty {
            Section("Added by hand before") {
                ForEach(matches) { match in
                    ImportManualPair(match: match, same: sameBinding(match.manual.id))
                }
            }
        }
    }

    private func sameBinding(_ id: String) -> Binding<Bool> {
        Binding(
            get: { !separated.contains(id) },
            set: { same in
                if same {
                    separated.remove(id)
                } else {
                    separated.insert(id)
                }
            }
        )
    }

    // MARK: Payments

    @ViewBuilder
    private func paymentsSection(_ page: ImportPendingPage) -> some View {
        if page.counts.total > 0 {
            if showAll || page.filter != "all" {
                allSection(page)
            } else {
                sampleSection(page)
            }
        }
    }

    private func sampleSection(_ page: ImportPendingPage) -> some View {
        let sample: [ImportPendingPage.Row] = page.sampleRows
        return Section {
            ForEach(sample) { row in
                ImportPendingRow(row: row, labelNew: false)
            }
            if sample.isEmpty, page.counts.new > 0 {
                Button("See the new payments") { select("new") }
            }
            if page.counts.total > sample.count {
                Button("Show all \(page.counts.total) payments in the file") { showAll = true }
            }
        }
    }

    private func allSection(_ page: ImportPendingPage) -> some View {
        Section {
            filterPicker(page)
            if page.rows.isEmpty {
                Text("No payments in this list.").foregroundStyle(.secondary)
            }
            ForEach(page.rows) { row in
                ImportPendingRow(row: row, labelNew: true)
            }
            LoadMoreRow(store: store)
        }
    }

    private func filterPicker(_ page: ImportPendingPage) -> some View {
        let brandNew: Int = page.counts.new - page.counts.replacesMirror
        return Picker("Show", selection: filterBinding(page.filter)) {
            Text("All (\(page.counts.total))").tag("all")
            Text("New (\(brandNew))").tag("new")
            if page.counts.replacesMirror > 0 {
                Text("Replacing (\(page.counts.replacesMirror))").tag("replaces_mirror")
            }
            Text("Already there (\(page.counts.duplicate))").tag("duplicate")
        }
        .pickerStyle(.menu)
    }

    private func filterBinding(_ current: String) -> Binding<String> {
        Binding(
            get: { current },
            set: { select($0) }
        )
    }

    private func select(_ filter: String) {
        showAll = true
        store.query["filter"] = filter == "all" ? nil : filter
        Task { await store.load() }
    }

    // MARK: File details

    private func detailsSection(_ page: ImportPendingPage) -> some View {
        Section {
            DisclosureGroup("File details", isExpanded: $showDetails) {
                LabeledContent("Format", value: ImportText.formatLabel(page.format))
                ibanRow(page.account.iban)
                balanceRow("Opening balance", page.statement?.openingBalance)
                balanceRow("Closing balance", page.statement?.closingBalance)
            }
        }
    }

    @ViewBuilder
    private func ibanRow(_ iban: String?) -> some View {
        if let iban, let shown = ImportText.iban(iban, display: session?.preferences.ibanDisplay ?? "full") {
            LabeledContent("Account IBAN", value: shown)
        }
    }

    private func balanceRow(_ title: String, _ balance: ImportPendingPage.Balance?) -> some View {
        LabeledContent(title) {
            if let balance {
                VStack(alignment: .trailing, spacing: 2) {
                    AmountText(balance.amount, balance.currency)
                    if let date = balance.date {
                        Text(formats.date(date)).font(.caption).foregroundStyle(.secondary)
                    }
                }
            } else {
                Text("Not in the file").foregroundStyle(.secondary)
            }
        }
    }

    // MARK: Actions

    private func actionBar(_ page: ImportPendingPage) -> some View {
        let step: ImportStep = page.step
        // Nothing to lose when there is nothing to import: the one button leaves without asking.
        let leaving: Bool = step == .done || step == .anotherFile
        return VStack(spacing: 8) {
            FieldError(store.formErrors["form"] ?? store.formErrors["separate"])
            HStack {
                if !leaving {
                    Button("Cancel") { confirmCancel = true }
                        .buttonStyle(.bordered)
                        .disabled(store.busy)
                }
                Spacer()
                if store.busy {
                    ProgressView()
                } else {
                    Button(stepLabel(step)) { perform(step, page) }
                        .buttonStyle(.borderedProminent)
                }
            }
        }
        .padding()
        .background(.bar)
    }

    private func stepLabel(_ step: ImportStep) -> String {
        switch step {
        case let .importPayments(count): return "Import \(ImportText.plural(count, "payment"))"
        case .done: return "Done"
        case .anotherFile: return "Choose another file"
        case .setUpColumns: return "Set up columns"
        case .checkColumns: return "Check column setup"
        }
    }

    private func perform(_ step: ImportStep, _ page: ImportPendingPage) {
        switch step {
        case .importPayments:
            var form = FormFields()
            for id in page.separateIds(separated) {
                form.add("separate", id)
            }
            let sent: FormFields = form
            Task { await store.submit("confirm", form: sent, reload: false) }
        case .done, .anotherFile:
            leave()
        case .setUpColumns, .checkColumns:
            openMapping()
        }
    }
}

/// A payment of the file next to the one added by hand, with the choice whether they are one.
private struct ImportManualPair: View {
    let match: ImportPendingPage.ManualMatch
    @Binding var same: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            ImportManualSide(
                label: "From the statement",
                title: title(match.tx.counterpartyName, match.tx.description),
                date: match.tx.bookingDate,
                amount: match.tx.amount,
                currency: match.tx.currency
            )
            ImportManualSide(
                label: "Added by hand",
                title: title(match.manual.counterpartyName, match.manual.description),
                date: match.manual.bookingDate,
                amount: match.manual.amount,
                currency: match.manual.currency
            )
            Toggle("Same payment", isOn: $same)
        }
    }

    private func title(_ name: String?, _ description: String?) -> String {
        if let name, !name.isEmpty { return name }
        if let description, !description.isEmpty { return description }
        return "—"
    }
}

private struct ImportManualSide: View {
    let label: String
    let title: String
    let date: String
    let amount: Int64
    let currency: String

    @Environment(\.formats) private var formats

    var body: some View {
        HStack(alignment: .top) {
            VStack(alignment: .leading, spacing: 2) {
                Text(label).font(.caption2).foregroundStyle(.secondary)
                Text(title).lineLimit(2)
                Text(formats.date(date)).font(.caption).foregroundStyle(.secondary)
            }
            Spacer(minLength: 8)
            AmountText(amount, currency, tone: .signed)
        }
    }
}

/// One row of the preview: who, how much, and what the import would do with it.
struct ImportPendingRow: View {
    let row: ImportPendingPage.Row
    let labelNew: Bool

    @Environment(\.formats) private var formats

    private var title: String {
        if let name = row.tx.counterpartyName, !name.isEmpty { return name }
        if let description = row.tx.description, !description.isEmpty { return description }
        return "—"
    }

    private var detail: String {
        var parts: [String] = []
        if row.tx.counterpartyName != nil, let description = row.tx.description, !description.isEmpty {
            parts.append(description)
        }
        if let reference = row.tx.reference, !reference.isEmpty { parts.append(reference) }
        return parts.joined(separator: " · ")
    }

    private var isDuplicate: Bool {
        return row.status == "duplicate" || row.status == "duplicate_in_file"
    }

    /// Nil for a status this version does not know: the row shows without a label.
    private var statusLabel: String? {
        switch row.status {
        case "new": return labelNew ? "New" : nil
        case "replaces_mirror": return "Replaces a transfer Kept filled in"
        case "replaces_manual": return "Replaces one you added by hand"
        case "duplicate": return "Already there"
        case "duplicate_in_file": return "Listed twice in the file"
        default: return nil
        }
    }

    private var dateLine: String {
        let date: String = formats.date(row.tx.bookingDate)
        if let statusLabel { return "\(date) · \(statusLabel)" }
        return date
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(alignment: .firstTextBaseline) {
                Text(title)
                    .lineLimit(2)
                    .foregroundStyle(isDuplicate ? Color.secondary : Color.primary)
                Spacer(minLength: 8)
                AmountText(row.tx.amount, row.tx.currency, tone: isDuplicate ? .plain : .signed)
            }
            if !detail.isEmpty {
                Text(detail).font(.caption).foregroundStyle(.secondary).lineLimit(3)
            }
            Text(dateLine).font(.caption).foregroundStyle(.secondary)
            if row.status == "duplicate", row.matchedBy == "legacy_id" {
                Text("Matched an earlier import by its old id.").font(.caption2).foregroundStyle(.secondary)
            }
        }
    }
}
