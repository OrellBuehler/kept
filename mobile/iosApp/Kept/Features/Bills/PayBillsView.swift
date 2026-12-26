import SwiftUI

/// Pays several bills at once with one file for the e-banking.
struct PayBillsView: View {
    @State private var store = PageStore<PayBillsPage>(path: "bills/pay")
    @State private var appeared = false

    var body: some View {
        PageView("Pay bills", store: store) { page in
            PayBillsContent(store: store, page: page)
        }
        .onAppear {
            // Coming back from a bill that was checked or edited.
            if appeared {
                Task { await store.load() }
            } else {
                appeared = true
            }
        }
    }
}

private struct PayBillsContent: View {
    let store: PageStore<PayBillsPage>
    let page: PayBillsPage

    @Environment(Router.self) private var router
    @Environment(\.formats) private var formats

    /// nil until the user changes what is ticked at the start.
    @State private var selected: Set<String>?
    @State private var accountChoice: String?
    @State private var when = "due"
    @State private var chosenDate: String?
    @State private var chosenName: String?
    @State private var optionsOpen = false
    @State private var filesOpen = false
    @State private var confirmAgain = false
    @State private var creating = false
    /// Why the last file was not created or could not be saved.
    @State private var failure: String?
    @State private var created: DownloadedFile?
    @State private var shared: ExportedFile?
    @State private var addressing: PayBillsPage.Bill?
    @State private var discarding: PayBillsPage.RecentFile?

    private static let downloadFailed =
        "Creating the file failed. Look under Recent files before you try again: the file may have been created."

    private var payable: [PayBillsPage.Bill] { PayBillsLogic.payable(page.bills) }
    private var blocked: [PayBillsPage.Bill] { PayBillsLogic.blocked(page.bills) }
    private var ticked: Set<String> { selection(of: page) }
    private var chosen: [PayBillsPage.Bill] {
        let ids = ticked
        return payable.filter { ids.contains($0.id) }
    }

    private var account: PayBillsPage.Account? {
        let wanted = accountChoice ?? page.defaultAccountId
        return page.accounts.first { $0.id == wanted } ?? page.accounts.first
    }

    private var date: String { chosenDate ?? PayBillsLogic.nextWorkingDay(page.today) }
    private var debtorName: String { chosenName ?? page.debtorName ?? "" }
    private var showsBar: Bool { created != nil || (!page.bills.isEmpty && !page.accounts.isEmpty) }

    var body: some View {
        List {
            if page.bills.isEmpty {
                nothingToPay
            } else {
                billsSection
                if !blocked.isEmpty { blockedSection }
                if page.accounts.isEmpty {
                    noAccount
                } else {
                    optionsSection
                }
            }
            recentSection
        }
        .safeAreaInset(edge: .bottom) {
            if showsBar { bottomBar }
        }
        .sheet(item: $shared) { file in
            ShareSheet(url: file.url)
        }
        .sheet(item: $addressing) { bill in
            PayBillsAddressSheet(store: store, bill: bill, onSaved: { addressSaved(bill.id) })
        }
        .confirmationDialog(
            "You did not upload this file?",
            isPresented: Binding(get: { discarding != nil }, set: { if !$0 { discarding = nil } }),
            titleVisibility: .visible,
            presenting: discarding
        ) { file in
            Button("Forget file", role: .destructive) { Task { await discard(file) } }
        } message: { _ in
            Text("Kept forgets that these bills were in a file. Delete the file so that nobody uploads it later.")
        }
    }

    // MARK: Empty states

    private var nothingToPay: some View {
        Section {
            ContentUnavailableView {
                Label("Nothing to pay", systemImage: "doc.text")
            } description: {
                Text("No bill is waiting for money.")
            } actions: {
                Button("Go to bills") { router.follow(webPath: "/bills", replacing: true) }
                    .buttonStyle(.borderedProminent)
            }
            .listRowBackground(Color.clear)
        }
    }

    private var noAccount: some View {
        Section {
            ContentUnavailableView {
                Label("No account to pay from", systemImage: "building.columns")
            } description: {
                Text("Add the IBAN to the account you pay from. It has to be a Swiss or Liechtenstein IBAN.")
            } actions: {
                Button("Go to accounts") { router.follow(webPath: "/accounts") }
                    .buttonStyle(.borderedProminent)
            }
            .listRowBackground(Color.clear)
        }
    }

    // MARK: Bills

    private var billsSection: some View {
        Section("Bills") {
            if page.paidCheckFailed == true {
                Text("Could not check which bills are paid already.")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
            if payable.isEmpty {
                Text("No bill is ready for a payment file yet.").foregroundStyle(.secondary)
            } else {
                selectAllRow
                ForEach(payable) { bill in
                    payableRow(bill)
                }
            }
        }
    }

    private var selectAllRow: some View {
        let count = chosen.count
        let total = payable.count
        let all = count == total
        let symbol: String = all ? "checkmark.square.fill" : (count == 0 ? "square" : "minus.square.fill")
        let counted = "\(count) of \(total) selected"
        let binding = Binding<Bool>(
            get: { all },
            set: { selectAll($0) }
        )
        return Button {
            selectAll(!all)
        } label: {
            HStack(spacing: 12) {
                checkmark(symbol, on: count > 0)
                Text("Select all")
                Spacer(minLength: 8)
                Text(counted).font(.subheadline).monospacedDigit().foregroundStyle(.secondary)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityRepresentation {
            Toggle(isOn: binding) {
                Text("Select all")
                Text(counted)
            }
        }
    }

    private func payableRow(_ bill: PayBillsPage.Bill) -> some View {
        let on = ticked.contains(bill.id)
        let binding = Binding<Bool>(
            get: { on },
            set: { setTicked(bill.id, $0) }
        )
        return VStack(alignment: .leading, spacing: 6) {
            Button {
                setTicked(bill.id, !on)
            } label: {
                HStack(alignment: .top, spacing: 12) {
                    checkmark(on ? "checkmark.square.fill" : "square", on: on)
                    PayBillsBillText(bill: bill)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityRepresentation {
                Toggle(isOn: binding) {
                    PayBillsBillText(bill: bill)
                }
            }
            if bill.maybePaid {
                maybePaidNote(bill)
            }
        }
    }

    private func checkmark(_ symbol: String, on: Bool) -> some View {
        Image(systemName: symbol)
            .font(.title3)
            .foregroundStyle(on ? Color.accentColor : Color.secondary)
    }

    private func maybePaidNote(_ bill: PayBillsPage.Bill) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Label("May be paid already.", systemImage: "exclamationmark.circle")
                .foregroundStyle(KeptColor.warning)
            Button("Check the bill") { router.push(.bill(bill.id)) }
                .buttonStyle(.borderless)
                .accessibilityLabel("Check the bill of " + PayBillsBillText.name(bill))
        }
        .font(.subheadline)
        .padding(.leading, 36)
    }

    // MARK: Needs something first

    private var blockedSection: some View {
        let readable = PayBillsLogic.readableAddresses(page.bills)
        let lacksAddress = blocked.contains { bill in
            bill.problems.contains { $0.code == "no_address" }
        }
        return Section {
            if lacksAddress {
                Text("Banks need the address of who you pay.")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
            }
            if !readable.isEmpty {
                Button {
                    Task { await fillAddresses(readable) }
                } label: {
                    Label("Read addresses from the PDFs", systemImage: "doc.text.magnifyingglass")
                }
                .disabled(store.busy)
            }
            ForEach(blocked) { bill in
                blockedRow(bill)
            }
        } header: {
            Text("Needs something first")
        }
    }

    private func blockedRow(_ bill: PayBillsPage.Bill) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            PayBillsBillText(bill: bill)
            ForEach(Array(bill.problems.enumerated()), id: \.offset) { _, problem in
                Label(masked(problem.message), systemImage: "exclamationmark.circle")
                    .font(.subheadline)
                    .foregroundStyle(KeptColor.warning)
            }
            blockedActions(bill)
        }
    }

    private func blockedActions(_ bill: PayBillsPage.Bill) -> some View {
        HStack {
            if bill.problems.contains(where: { $0.code == "no_address" }) {
                Button("Add address") {
                    store.formErrors = [:]
                    addressing = bill
                }
                .accessibilityLabel("Add address of " + PayBillsBillText.name(bill))
            }
            if bill.problems.contains(where: { $0.code != "no_address" }) {
                Button("Edit bill") { router.push(.bill(bill.id)) }
                    .accessibilityLabel("Edit bill of " + PayBillsBillText.name(bill))
            }
        }
        .buttonStyle(.bordered)
    }

    // MARK: Pay from, when, name

    private var whenText: String {
        when == "date" ? "All on " + formats.date(date) : "Each on its due date"
    }

    private var optionsSummary: String {
        var parts: [String] = []
        if let account { parts.append(account.name + " (" + account.currency + ")") }
        parts.append(whenText)
        if !debtorName.isEmpty { parts.append(debtorName) }
        return parts.joined(separator: " \u{00B7} ")
    }

    private var optionsSection: some View {
        let converted: [String] = account.map {
            PayBillsLogic.convertedCurrencies(chosen, accountCurrency: $0.currency)
        } ?? []
        let monday: String? = when == "date" ? PayBillsLogic.weekendMove(date) : nil
        return Section {
            DisclosureGroup(isExpanded: $optionsOpen) {
                accountField
                whenFields
                nameField
            } label: {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Pay from, when and name")
                    Text(optionsSummary).font(.caption).foregroundStyle(.secondary)
                }
            }
            if !converted.isEmpty {
                Text("Your bank converts " + converted.joined(separator: " and ") + " payments.")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
            if let monday {
                Text("That is a weekend. Paid on Monday, " + formats.date(monday) + ".")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
        }
    }

    @ViewBuilder
    private var accountField: some View {
        if page.accounts.count == 1 {
            LabeledContent("Pay from", value: account.map { $0.name + " (" + $0.currency + ")" } ?? "")
        } else {
            Picker("Pay from", selection: accountBinding) {
                ForEach(page.accounts) { option in
                    Text(option.name + " (" + option.currency + ")").tag(option.id)
                }
            }
        }
    }

    @ViewBuilder
    private var whenFields: some View {
        Picker("When", selection: whenBinding) {
            Text("Each on its due date").tag("due")
            Text("All on one date").tag("date")
        }
        if when == "date" {
            DatePicker("Payment date", selection: dateBinding, in: dateRange, displayedComponents: .date)
        } else {
            Text("Overdue bills are paid today.").font(.caption).foregroundStyle(.secondary)
        }
    }

    private var nameField: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text("Name of the account holder").font(.caption).foregroundStyle(.secondary)
            TextField("Name of the account holder", text: nameBinding)
                .autocorrectionDisabled()
        }
    }

    private var accountBinding: Binding<String> {
        Binding(
            get: { account?.id ?? "" },
            set: { value in
                accountChoice = value
                failure = nil
            }
        )
    }

    private var whenBinding: Binding<String> {
        Binding(
            get: { when },
            set: { value in
                when = value
                failure = nil
            }
        )
    }

    private var dateBinding: Binding<Date> {
        Binding(
            get: { Formats.pickerDate(date) ?? Date() },
            set: { value in
                chosenDate = Formats.isoDate(value)
                failure = nil
            }
        )
    }

    private var dateRange: ClosedRange<Date> {
        let first = Formats.pickerDate(page.today) ?? Date()
        let last = Formats.pickerDate(PayBillsLogic.addDays(page.today, 365)) ?? first
        return first ... max(first, last)
    }

    private var nameBinding: Binding<String> {
        Binding(
            get: { debtorName },
            set: { value in
                chosenName = String(value.prefix(70))
                failure = nil
            }
        )
    }

    // MARK: Bottom bar

    private var bottomBar: some View {
        VStack(alignment: .leading, spacing: 8) {
            if created != nil, chosen.isEmpty {
                createdNotice
            } else {
                payNotice
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal)
        .padding(.vertical, 12)
        .background(.bar)
    }

    @ViewBuilder
    private var createdNotice: some View {
        Label("Payment file created.", systemImage: "checkmark.circle")
            .font(.headline)
            .foregroundStyle(KeptColor.positive)
        Text("Open your e-banking, upload the file and approve the payments there. The bills are marked as paid once you import the payments.")
            .font(.subheadline)
        failureText
        HStack {
            Button("Share again") { share() }
                .buttonStyle(.borderedProminent)
            Spacer()
            Button("Go to bills") { router.follow(webPath: "/bills", replacing: true) }
                .buttonStyle(.borderless)
        }
    }

    @ViewBuilder
    private var payNotice: some View {
        let bills = chosen
        let filed = bills.filter { $0.lastFile != nil }.count
        let seemPaid = bills.filter { $0.maybePaid }.count
        Text(PayBillsLogic.summary(bills, money: { formats.money($0, $1) }))
            .font(.headline)
            .monospacedDigit()
        if filed > 0 {
            Text("\(filed) already in a payment file.")
                .font(.subheadline)
                .foregroundStyle(KeptColor.warning)
        }
        if seemPaid > 0 {
            Text("\(seemPaid) may be paid already.")
                .font(.subheadline)
                .foregroundStyle(KeptColor.warning)
        }
        failureText
        createButton(filed: filed)
    }

    @ViewBuilder
    private var failureText: some View {
        if let failure {
            Text(masked(failure))
                .font(.subheadline)
                .foregroundStyle(KeptColor.negative)
        }
    }

    private func createButton(filed: Int) -> some View {
        Button {
            if filed > 0 {
                confirmAgain = true
            } else {
                Task { await create() }
            }
        } label: {
            Group {
                if creating {
                    ProgressView().accessibilityLabel("Creating")
                } else {
                    Text("Create payment file")
                }
            }
            .frame(maxWidth: .infinity)
        }
        .buttonStyle(.borderedProminent)
        .controlSize(.large)
        .disabled(creating || chosen.isEmpty || store.busy)
        .confirmationDialog("Pay again?", isPresented: $confirmAgain, titleVisibility: .visible) {
            Button("Create anyway", role: .destructive) { Task { await create() } }
        } message: {
            Text(PayBillsLogic.payAgainText(filed))
        }
    }

    // MARK: Recent files

    @ViewBuilder
    private var recentSection: some View {
        let files = page.recentFiles ?? []
        if !files.isEmpty {
            Section {
                DisclosureGroup("Recent files", isExpanded: $filesOpen) {
                    ForEach(files) { file in
                        recentRow(file)
                    }
                }
            }
        }
    }

    private func recentRow(_ file: PayBillsPage.RecentFile) -> some View {
        let bills: String = file.count == 1 ? "1 bill" : "\(file.count) bills"
        return VStack(alignment: .leading, spacing: 4) {
            Text(ImportText.dateTime(file.createdAt, locale: formats.locale))
            Text(file.accountName + ", " + bills)
                .font(.caption)
                .foregroundStyle(.secondary)
            Button("I did not upload it") { discarding = file }
                .buttonStyle(.borderless)
                .font(.subheadline)
                .disabled(store.busy)
        }
    }

    // MARK: Actions

    private func selection(of page: PayBillsPage) -> Set<String> {
        selected ?? PayBillsLogic.initialSelection(page.bills, preselected: page.preselected ?? [], today: page.today)
    }

    private func setTicked(_ id: String, _ on: Bool) {
        var ids = ticked
        if on { ids.insert(id) } else { ids.remove(id) }
        selected = ids
        failure = nil
    }

    private func selectAll(_ on: Bool) {
        selected = on ? Set(payable.map(\.id)) : []
        failure = nil
    }

    private func masked(_ text: String) -> String {
        formats.hideAmounts ? SDKClient.shared.maskAmounts(text) : text
    }

    /// Never repeated on its own: the server records that the bills are in a file.
    private func create() async {
        let bills = chosen
        guard !creating, !bills.isEmpty, let account else { return }
        creating = true
        failure = nil
        defer { creating = false }
        let form = PayBillsLogic.fileForm(
            accountId: account.id,
            chosen: bills,
            debtorName: debtorName,
            when: when,
            date: date
        )
        do {
            created = try await SDKClient.shared.createFile("bills/pay/file", form: form)
            selected = []
            DataChanges.shared.record(by: store)
            share()
        } catch let error as KeptError {
            switch error.kind {
            case .network, .notKept, .server, .redirect:
                failure = Self.downloadFailed
            case .unauthorized, .forbidden, .notFound, .rateLimited, .rejected:
                failure = error.message
            }
        } catch {
            failure = Self.downloadFailed
        }
        // The bills may have changed since the page was loaded.
        await store.load()
    }

    /// Writes the file again each time: another export may have cleared the folder.
    private func share() {
        guard let created else { return }
        do {
            shared = try Exports.write(created.data, named: PayBillsLogic.fileName(created.fileName))
            failure = nil
        } catch {
            failure = "The file could not be saved. Check the free space on this device."
        }
    }

    private func fillAddresses(_ asked: [String]) async {
        var form = FormFields()
        for id in asked { form.add("billIds", id) }
        guard let result = await store.submit("fillAddresses", form: form, showRefusal: true) else { return }
        if let answer = try? result.decode(PayBillsFilled.self), let text = PayBillsLogic.filledText(answer) {
            store.message = text
        }
        // With nothing changed by hand, the new ones are ticked by the rules anyway.
        guard var ids = selected, let fresh = store.state.value else { return }
        for bill in fresh.bills where asked.contains(bill.id) {
            if PayBillsLogic.tickedByDefault(bill, today: fresh.today) { ids.insert(bill.id) }
        }
        selected = ids
    }

    private func addressSaved(_ id: String) {
        let fresh = store.state.value ?? page
        // A bill that may be paid already is never ticked for the user.
        guard let bill = fresh.bills.first(where: { $0.id == id }), !bill.maybePaid, bill.lastFile == nil else { return }
        var ids = selection(of: fresh)
        ids.insert(id)
        selected = ids
    }

    private func discard(_ file: PayBillsPage.RecentFile) async {
        var form = FormFields()
        form.set("id", file.id)
        if await store.submit("discardFile", form: form, showRefusal: true) != nil {
            created = nil
        }
    }
}

/// Who a bill is from, what is open and when it is due.
private struct PayBillsBillText: View {
    let bill: PayBillsPage.Bill

    @Environment(\.formats) private var formats

    nonisolated static func name(_ bill: PayBillsPage.Bill) -> String {
        bill.creditorName ?? "Unnamed bill"
    }

    private var due: String {
        guard let date = bill.dueDate else { return "No due date" }
        return (bill.overdue ? "Overdue since " : "Due ") + formats.date(date)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(alignment: .firstTextBaseline) {
                Text(Self.name(bill)).fontWeight(.medium)
                Spacer(minLength: 8)
                if let remaining = bill.remaining {
                    AmountText(remaining, bill.currency).fontWeight(.medium)
                }
            }
            Text(due)
                .font(.subheadline)
                .foregroundStyle(bill.overdue ? KeptColor.negative : Color.secondary)
            if let lastFile = bill.lastFile {
                Label("Already in a payment file of " + day(lastFile.createdAt), systemImage: "clock.badge.exclamationmark")
                    .font(.subheadline)
                    .foregroundStyle(KeptColor.warning)
            }
        }
    }

    private func day(_ ms: Int64) -> String {
        let instant = Date(timeIntervalSince1970: Double(ms) / 1000)
        return formats.date(Formats.isoDate(instant))
    }
}
