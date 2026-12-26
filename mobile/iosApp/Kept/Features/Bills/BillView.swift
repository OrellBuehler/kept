import QuickLook
import SwiftUI
import UIKit

/// One bill: where it stands and the next step, how to pay it, and the rest folded away.
/// Reminder notifications open this screen on its own, so it loads everything it needs itself.
struct BillView: View {
    let id: String
    @State private var store: PageStore<BillDetailPage>

    init(id: String) {
        self.id = id
        _store = State(initialValue: PageStore<BillDetailPage>(path: "bills/\(id)"))
    }

    var body: some View {
        PageView("Bill", store: store) { page in
            BillDetailContent(store: store, page: page)
        }
    }
}

private struct BillDetailContent: View {
    let store: PageStore<BillDetailPage>
    let page: BillDetailPage

    @Environment(Router.self) private var router
    @Environment(\.formats) private var formats
    @Environment(\.session) private var session

    @State private var editing = false
    @State private var editValues = BillFormValues()
    @State private var editNote: String?
    @State private var confirmDelete = false
    @State private var showIban = false
    @State private var copied: String?
    @State private var preview: URL?
    @State private var openingDocument = false
    @State private var showFiles = false
    @State private var showPhotos = false
    @State private var showScanner = false
    @State private var finding = false
    @State private var removing: BillDetailPage.Allocation?

    private var bill: BillRecord { page.bill }

    var body: some View {
        List {
            summarySection
            pdfSection
            if BillText.isToPay(bill) {
                BillReminderOffer()
                paySection
            }
            paymentsSection
            foldedSection
        }
        .toolbar {
            ToolbarItem(placement: .primaryAction) { actionsMenu }
        }
        .billDocumentSources(
            showFiles: $showFiles,
            showPhotos: $showPhotos,
            showScanner: $showScanner,
            onPicked: { document in Task { await attach(document) } },
            onFailed: { message in store.message = message }
        )
        .quickLookPreview($preview)
        .sheet(isPresented: $editing) { editSheet }
        .sheet(isPresented: $finding, onDismiss: { clearSearch() }) {
            BillFindSheet(store: store, onImport: { openImport() })
        }
        .confirmationDialog("Delete this bill?", isPresented: $confirmDelete, titleVisibility: .visible) {
            Button("Delete", role: .destructive) { Task { await deleteBill() } }
        } message: {
            Text("The bill and its links to payments are removed. The payments stay in your accounts. An uploaded PDF is deleted with it unless another bill uses it.")
        }
        .confirmationDialog("Unlink this payment?", isPresented: removeDialog, titleVisibility: .visible) {
            if let allocation = removing {
                Button("Unlink", role: .destructive) { Task { await remove(allocation) } }
            }
        } message: {
            Text("The payment is taken off this bill and stays in your account.")
        }
    }

    private var removeDialog: Binding<Bool> {
        Binding(
            get: { removing != nil },
            set: { shown in if !shown { removing = nil } }
        )
    }

    // MARK: Toolbar

    private var actionsMenu: some View {
        Menu {
            if !BillText.isUnsettled(bill) {
                Button {
                    finding = true
                } label: {
                    Label(BillText.findLabel(bill), systemImage: "link")
                }
            }
            Button {
                openEdit()
            } label: {
                Label("Edit", systemImage: "pencil")
            }
            if bill.documentId != nil {
                Button {
                    Task { await reextract() }
                } label: {
                    Label("Read the PDF again", systemImage: "arrow.clockwise")
                }
            }
            Button {
                router.openInBrowser("settings/changes?type=bill&entity=\(bill.id)")
            } label: {
                Label("History", systemImage: "clock.arrow.circlepath")
            }
            Divider()
            Button {
                Task { await toggleCancel() }
            } label: {
                if bill.cancelled {
                    Label("Restore bill", systemImage: "arrow.uturn.backward")
                } else {
                    Label("Cancel bill", systemImage: "xmark.circle")
                }
            }
            Button(role: .destructive) {
                confirmDelete = true
            } label: {
                Label("Delete", systemImage: "trash")
            }
        } label: {
            Image(systemName: "ellipsis.circle")
        }
        .disabled(store.busy)
        .accessibilityLabel("Actions")
    }

    // MARK: Summary

    private var summarySection: some View {
        Section {
            summaryHead
            if !page.suggestions.isEmpty {
                suggestionRows
            } else if BillText.isUnsettled(bill) {
                nextStep
            }
        }
    }

    private var summaryHead: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(bill.creditorName ?? "Unnamed creditor").font(.headline)
            if bill.kind == "credit_note" { Pill("Credit note") }
            if let amount = bill.amount {
                AmountText(amount, bill.currency).font(.largeTitle.weight(.semibold))
            } else {
                Text("Open amount").font(.title3).foregroundStyle(.secondary)
            }
            Text(statusSentence)
                .font(.body.weight(.medium))
                .foregroundStyle(statusColor)
            Text(dueLine).font(.subheadline).foregroundStyle(.secondary)
        }
        .padding(.vertical, 2)
    }

    private var statusSentence: String {
        let currency = bill.currency
        return BillText.statusSentence(
            bill,
            money: { formats.money($0, currency) },
            date: { formats.date($0) }
        )
    }

    private var statusColor: Color {
        if bill.status == "paid" { return KeptColor.positive }
        if bill.status == "cancelled" { return Color.secondary }
        return bill.overdue ? KeptColor.negative : Color.primary
    }

    private var dueLine: String {
        var parts: [String] = []
        if let due = bill.dueDate {
            parts.append("Due " + formats.date(due))
        } else {
            parts.append("No due date")
        }
        if let number = bill.invoiceNumber, !number.isEmpty { parts.append("No. " + number) }
        return parts.joined(separator: " \u{00B7} ")
    }

    @ViewBuilder
    private var suggestionRows: some View {
        Text(page.suggestions.count == 1 ? "Did this payment pay it?" : "Did one of these payments pay it?")
            .fontWeight(.medium)
        ForEach(page.suggestions) { suggestion in
            BillSuggestionPayment(payment: suggestion.transaction)
            BillSuggestionAnswer(
                suggestion: suggestion,
                onBillPage: true,
                billRemaining: bill.remaining,
                several: page.suggestions.count > 1,
                primary: suggestion.id == page.suggestions.first?.id,
                busy: store.busy,
                onConfirm: { Task { await confirm(suggestion) } },
                onDismiss: { Task { await dismiss(suggestion) } }
            )
        }
        Button("Pick a different payment") { finding = true }
    }

    @ViewBuilder
    private var nextStep: some View {
        Button {
            finding = true
        } label: {
            Text(BillText.findLabel(bill)).frame(maxWidth: .infinity)
        }
        .buttonStyle(.borderedProminent)
        if bill.status == "open" {
            Text("Already paid? Pick the payment from your account.")
                .font(.footnote)
                .foregroundStyle(.secondary)
        }
    }

    // MARK: Payment slip

    private var ibanMode: String {
        session?.preferences.ibanDisplay ?? "full"
    }

    private var showsAmountCopy: Bool {
        BillText.isToPay(bill) && BillText.payableAmount(bill) != nil
    }

    private var showsIban: Bool {
        !(bill.creditorIban ?? "").isEmpty && ibanMode != "hidden"
    }

    private var hasSlip: Bool {
        showsIban || !(bill.reference ?? "").isEmpty || !(bill.message ?? "").isEmpty || showsAmountCopy
    }

    private var sharesPDF: Bool {
        bill.documentId != nil && BillText.isToPay(bill)
    }

    @ViewBuilder
    private var paySection: some View {
        if hasSlip || sharesPDF {
            Section {
                if sharesPDF { BillSharePDFButton(billId: bill.id) { store.message = $0 } }
                slipRows
            } header: {
                Text("Payment slip")
            }
        }
    }

    @ViewBuilder
    private var slipRows: some View {
        if showsAmountCopy { amountRow() }
        if showsIban { ibanRow(bill.creditorIban ?? "") }
        if let reference = bill.reference, !reference.isEmpty { referenceRow(reference) }
        if let message = bill.message, !message.isEmpty { messageRow(message) }
    }

    private func ibanRow(_ iban: String) -> some View {
        let masked = ibanMode == "masked" && !showIban
        let display = masked ? BillText.maskIban(iban) : BillText.groupIban(iban)
        return HStack {
            VStack(alignment: .leading, spacing: 2) {
                Text("IBAN").font(.caption).foregroundStyle(.secondary)
                Text(display).font(.body.monospaced())
                if ibanMode == "masked" {
                    Button(showIban ? "Hide" : "Show") { showIban.toggle() }
                        .font(.caption)
                        .buttonStyle(.borderless)
                }
            }
            Spacer()
            copyButton(label: "IBAN", value: BillText.normalizeIban(iban), key: "iban")
        }
    }

    private func referenceRow(_ reference: String) -> some View {
        let type = bill.referenceType.map { " (" + $0 + ")" } ?? ""
        return HStack {
            VStack(alignment: .leading, spacing: 2) {
                Text("Reference" + type).font(.caption).foregroundStyle(.secondary)
                Text(BillText.groupReference(reference)).font(.body.monospaced())
            }
            Spacer()
            copyButton(label: "reference", value: BillText.normalizeIban(reference), key: "reference")
        }
    }

    private func messageRow(_ message: String) -> some View {
        HStack {
            VStack(alignment: .leading, spacing: 2) {
                Text("Message").font(.caption).foregroundStyle(.secondary)
                Text(message).textSelection(.enabled)
            }
            Spacer()
            copyButton(label: "message", value: message, key: "message")
        }
    }

    @ViewBuilder
    private func amountRow() -> some View {
        if let payable = BillText.payableAmount(bill) {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Amount to pay").font(.caption).foregroundStyle(.secondary)
                    AmountText(payable, bill.currency)
                }
                Spacer()
                copyButton(label: "amount", value: Formats.amountInput(payable, bill.currency), key: "amount")
            }
        }
    }

    private func copyButton(label: String, value: String, key: String) -> some View {
        Button {
            copy(value, key: key)
        } label: {
            Image(systemName: copied == key ? "checkmark" : "doc.on.doc")
        }
        .buttonStyle(.borderless)
        .accessibilityLabel("Copy " + label)
    }

    private func copy(_ text: String, key: String) {
        UIPasteboard.general.string = text
        copied = key
        Task {
            try? await Task.sleep(for: .seconds(1.5))
            if copied == key { copied = nil }
        }
    }

    // MARK: From the PDF

    @ViewBuilder
    private var pdfSection: some View {
        let warnings = BillText.pdfWarnings(status: bill.status, bill.extraction?.warnings)
        let moreSlips = (page.slipsWithoutBill ?? 0) > 0 && bill.status != "cancelled" ? bill.documentId : nil
        if !warnings.isEmpty || moreSlips != nil {
            Section("From the PDF") {
                ForEach(Array(warnings.enumerated()), id: \.offset) { _, warning in
                    Text(warning).font(.footnote).foregroundStyle(.secondary)
                }
                if let moreSlips {
                    Button("Add a bill for another slip") { router.push(.billFromDocument(moreSlips)) }
                }
            }
        }
    }

    // MARK: Payments

    @ViewBuilder
    private var paymentsSection: some View {
        if !page.allocations.isEmpty {
            Section("Payments") {
                ForEach(page.allocations) { allocation in
                    allocationRow(allocation)
                }
            }
        }
    }

    private func allocationRow(_ allocation: BillDetailPage.Allocation) -> some View {
        let tx = allocation.transaction
        var parts: [String] = [formats.date(tx.bookingDate), tx.accountName]
        if allocation.amount < 0 { parts.append("Refund") }
        if allocation.origin == "auto" { parts.append("linked automatically") }
        return ValueRow(tx.title, subtitle: parts.joined(separator: " \u{00B7} ")) {
            AmountText(allocation.amount, bill.currency).fontWeight(.semibold)
        }
        .swipeActions {
            Button(role: .destructive) {
                removing = allocation
            } label: {
                Label("Unlink", systemImage: "minus.circle")
            }
        }
    }

    // MARK: Folded away

    private var foldedSection: some View {
        Section {
            if hasDetails {
                DisclosureGroup("Details") { detailRows }
            }
            DisclosureGroup(page.document == nil ? "Attach a file" : "Document") { documentRows }
            if !page.dismissed.isEmpty {
                DisclosureGroup("Dismissed suggestions (\(page.dismissed.count))") {
                    ForEach(page.dismissed) { transaction in
                        dismissedRow(transaction)
                    }
                }
            }
        }
    }

    private var expectedAccount: String? {
        page.accounts.first { $0.id == bill.expectedAccountId }?.name
    }

    /// The payment details of a bill that is not to pay any more are part of its details.
    private var showsSlipInDetails: Bool {
        !BillText.isToPay(bill) && hasSlip
    }

    private var hasDetails: Bool {
        if showsSlipInDetails || bill.settled != 0 { return true }
        if bill.issueDate != nil || expectedAccount != nil || bill.taxYear != nil { return true }
        if !(bill.notes ?? "").isEmpty || !page.links.isEmpty { return true }
        return BillText.webURL(bill.externalUrl) != nil
    }

    @ViewBuilder
    private var detailRows: some View {
        if showsSlipInDetails { slipRows }
        if bill.settled != 0 {
            LabeledContent("Paid so far") { AmountText(bill.settled, bill.currency) }
        }
        if let issued = bill.issueDate {
            LabeledContent("Issued", value: formats.date(issued))
        }
        if let expectedAccount {
            LabeledContent("Pays from", value: expectedAccount)
        }
        if let year = bill.taxYear {
            LabeledContent("Tax year", value: String(year))
        }
        if let notes = bill.notes, !notes.isEmpty {
            VStack(alignment: .leading, spacing: 2) {
                Text("Notes").font(.caption).foregroundStyle(.secondary)
                Text(notes)
            }
        }
        if let sourceURL = BillText.webURL(bill.externalUrl) {
            Link(destination: sourceURL) {
                Label("Open source document", systemImage: "arrow.up.right.square")
            }
        }
        ForEach(page.links) { link in
            linkRow(link)
        }
    }

    @ViewBuilder
    private func linkRow(_ link: BillDetailPage.ExternalLink) -> some View {
        if let url = BillText.webURL(link.url) {
            Link(destination: url) {
                Label(link.label, systemImage: "link")
            }
        } else {
            Label(link.label, systemImage: "link").foregroundStyle(.secondary)
        }
    }

    @ViewBuilder
    private var documentRows: some View {
        if let document = page.document {
            HStack {
                Image(systemName: "doc.text").foregroundStyle(.secondary)
                VStack(alignment: .leading, spacing: 2) {
                    Text(document.fileName).lineLimit(1)
                    Text(BillText.fileSize(document.size)).font(.caption).foregroundStyle(.secondary)
                }
                Spacer()
                if openingDocument {
                    ProgressView()
                } else {
                    Button("Open") { Task { await openDocument() } }
                        .buttonStyle(.borderless)
                }
            }
        }
        BillDocumentButtons(
            showFiles: $showFiles,
            showPhotos: $showPhotos,
            showScanner: $showScanner,
            disabled: store.busy
        )
    }

    private func dismissedRow(_ transaction: BillTransaction) -> some View {
        let subtitle = formats.date(transaction.bookingDate) + " \u{00B7} " + transaction.accountName
        return ValueRow(transaction.title, subtitle: subtitle) {
            AmountText(transaction.amount, transaction.currency, tone: .signed)
            Button("Restore") { Task { await restore(transaction) } }
                .font(.caption)
                .buttonStyle(.borderless)
                .disabled(store.busy)
        }
    }

    // MARK: Edit sheet

    private var editSheet: some View {
        FormSheet("Edit bill", busy: store.busy, error: store.formErrors["form"]) {
            let result = await store.submit("update", form: editValues.formFields(documentId: nil))
            return result != nil
        } content: {
            if let editNote {
                Section { Text(editNote).font(.footnote) }
            }
            BillFormFields(
                values: $editValues,
                accounts: page.accounts,
                errors: store.formErrors,
                locked: bill.allocationCount > 0
            )
        }
    }

    private func openEdit() {
        editValues = BillFormValues.from(bill)
        editNote = nil
        store.formErrors = [:]
        editing = true
    }

    // MARK: Actions

    private func toggleCancel() async {
        await store.submit(bill.cancelled ? "uncancel" : "cancel", showRefusal: true)
    }

    private func deleteBill() async {
        let result = await store.submit("delete", showRefusal: true, reload: false)
        if result != nil {
            store.redirect = nil
            router.pop()
        }
    }

    private func reextract() async {
        guard let result = await store.submit("reextract", showRefusal: true, reload: false) else { return }
        do {
            let answer = try result.decode(BillReextractResult.self)
            guard let draft = answer.draft else {
                store.message = "The PDF could not be read again."
                return
            }
            editValues = BillFormValues.merged(
                BillFormValues.from(bill),
                with: draft,
                source: answer.extraction?.source,
                hasAllocations: bill.allocationCount > 0
            )
            editNote = "Values read from the PDF again. Nothing is saved until you press Save."
            store.formErrors = [:]
            editing = true
        } catch {
            store.message = "The PDF could not be read again."
        }
    }

    private func attach(_ document: BillPickedDocument) async {
        var form = FormFields()
        form.file("file", name: document.name, contentType: "application/pdf", data: document.data)
        await store.submit("attachDocument", form: form, showRefusal: true)
    }

    private func openDocument() async {
        openingDocument = true
        defer { openingDocument = false }
        do {
            let file = try await SDKClient.shared.download("bills/\(bill.id)/document")
            let name = BillText.safeFileName(file.fileName ?? page.document?.fileName ?? "bill.pdf")
            let url = FileManager.default.temporaryDirectory.appendingPathComponent(name)
            try file.data.write(to: url, options: .atomic)
            preview = url
        } catch let error as KeptError {
            store.message = error.message
        } catch {
            store.message = "The document could not be opened."
        }
    }

    private func confirm(_ suggestion: BillSuggestion) async {
        let form = BillForms.confirm(
            billId: nil,
            transactionId: suggestion.transaction.id,
            amount: suggestion.amount,
            currency: bill.currency
        )
        await store.submit("allocate", form: form, showRefusal: true)
    }

    private func dismiss(_ suggestion: BillSuggestion) async {
        let form = BillForms.dismiss(billId: nil, transactionId: suggestion.transaction.id)
        await store.submit("dismissSuggestion", form: form, showRefusal: true)
    }

    private func restore(_ transaction: BillTransaction) async {
        await store.submit("undismiss", form: BillForms.transaction(transaction.id), showRefusal: true)
    }

    private func remove(_ allocation: BillDetailPage.Allocation) async {
        await store.submit("removeAllocation", form: BillForms.allocation(allocation.id), showRefusal: true)
    }

    private func clearSearch() {
        store.formErrors = [:]
        guard store.query["q"] != nil else { return }
        store.query["q"] = nil
        Task { await store.load() }
    }

    private func openImport() {
        finding = false
        router.push(.importFiles)
    }
}
