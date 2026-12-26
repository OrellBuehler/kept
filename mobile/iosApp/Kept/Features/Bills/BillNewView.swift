import SwiftUI

/// Add a bill: optionally upload a document first (the server reads the QR-bill from it), then check the form and save.
/// With `documentId` it starts from a document the server already has, with `shared` it uploads a file shared into
/// the app first. `startScanning` opens the QR code scanner at once.
struct BillNewView: View {
    @State private var store: PageStore<BillNewPage>
    @State private var scan = BillCodeScan()
    private let shared: UUID?
    private let startScanning: Bool
    @State private var reader = BillReader()

    init(documentId: String? = nil, shared: UUID? = nil, startScanning: Bool = false) {
        let query = documentId.map { ["document": $0] } ?? [:]
        _store = State(initialValue: PageStore<BillNewPage>(path: "bills/new", query: query))
        self.shared = shared
        self.startScanning = startScanning
    }

    var body: some View {
        PageView("Add bill", store: store) { page in
            BillNewContent(store: store, page: page, shared: shared, scan: $scan)
                .id("\(page.documentId ?? "none"):\(page.slips?.first { $0.selected }?.number ?? 0)")
        }
        .modifier(BillCodeScanning(scan: $scan, startAtOnce: startScanning))
        .environment(reader)
    }
}

private struct BillNewContent: View {
    let store: PageStore<BillNewPage>
    let page: BillNewPage
    let shared: UUID?
    @Binding var scan: BillCodeScan

    @State private var values: BillFormValues
    @State private var manual = false
    @State private var showFiles = false
    @State private var showPhotos = false
    @State private var showScanner = false
    @State private var uploading = false
    @State private var uploadError: String?
    @State private var currencyApplied = false
    @Environment(\.session) private var session
    @Environment(AppModel.self) private var model
    @Environment(BillReader.self) private var reader

    init(store: PageStore<BillNewPage>, page: BillNewPage, shared: UUID?, scan: Binding<BillCodeScan>) {
        self.store = store
        self.page = page
        self.shared = shared
        _scan = scan
        let draft = scan.wrappedValue.result?.draft ?? page.draft
        _values = State(initialValue: BillFormValues.from(draft: draft, currency: "CHF"))
    }

    private var showForm: Bool {
        manual || page.documentId != nil || scan.result != nil
    }

    var body: some View {
        List {
            if showForm {
                formSections
            } else {
                uploadSections
            }
        }
        .billDocumentSources(
            showFiles: $showFiles,
            showPhotos: $showPhotos,
            showScanner: $showScanner,
            onPicked: { document in Task { await upload(document) } },
            onFailed: { message in uploadError = message }
        )
        .onAppear {
            applyDefaultCurrency()
            sendShared()
        }
        .onChange(of: scan.readings) {
            values = BillFormValues.from(draft: scan.result?.draft, currency: values.currency)
        }
        .task { await reader.fill($values, page: page) }
    }

    /// A file shared into the app goes the same way as one picked here.
    private func sendShared() {
        guard let shared, let bill = model.takeSharedBill(shared) else { return }
        Task {
            let done = await upload(bill.document)
            if !done { model.keepSharedBill(bill) }
        }
    }

    private func applyDefaultCurrency() {
        guard !currencyApplied else { return }
        currencyApplied = true
        guard page.draft == nil, scan.result == nil, let currency = session?.preferences.defaultCurrency, !currency.isEmpty else { return }
        values.currency = currency
    }

    @ViewBuilder
    private var uploadSections: some View {
        BillCodeScanSection(scan: $scan, disabled: uploading)
        Section {
            BillDocumentButtons(showFiles: $showFiles, showPhotos: $showPhotos, showScanner: $showScanner, disabled: uploading)
            if uploading {
                HStack(spacing: 8) {
                    ProgressView()
                    Text("Reading the bill\u{2026}").foregroundStyle(.secondary)
                }
            }
            if let uploadError {
                Text(uploadError).font(.footnote).foregroundStyle(KeptColor.negative)
            }
        } header: {
            Text("Upload the bill")
        } footer: {
            Text("Kept reads the QR code of a Swiss QR-bill and fills the form for you. Without one, it reads the text. Nothing is saved until you check the values and save. Photos and scans are turned into a PDF (up to 20 MB). eBill: download the invoice PDF in your e-banking and upload it here.")
        }
        Section {
            Button {
                manual = true
            } label: {
                Label("Enter manually", systemImage: "pencil")
            }
        }
    }

    @ViewBuilder
    private var formSections: some View {
        sourceNotice
        BillReaderNotice(reader: reader)
        slipSection
        BillFormFields(values: $values, accounts: page.accounts, errors: store.formErrors)
        Section {
            Button {
                Task { await save() }
            } label: {
                HStack {
                    Spacer()
                    if store.busy {
                        ProgressView()
                    } else {
                        Text("Save bill").fontWeight(.semibold)
                    }
                    Spacer()
                }
            }
            .disabled(store.busy)
            if let message = store.formErrors["form"] {
                Text(message).font(.footnote).foregroundStyle(KeptColor.negative)
            }
            if let documentId = page.documentId, !documentId.isEmpty {
                Text("The uploaded PDF is attached when you save.")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
        }
    }

    @ViewBuilder
    private var sourceNotice: some View {
        let extraction = scan.result?.extraction ?? page.extraction
        let source = extraction?.source
        let warnings = BillText.warningsBesidesSlips(extraction?.warnings ?? [], slips: page.slips?.count ?? 0)
        if source != nil || !warnings.isEmpty {
            Section {
                if source == "qr" {
                    Label("Read from the QR code. Check the values, then save.", systemImage: "checkmark.circle")
                        .foregroundStyle(KeptColor.positive)
                } else if source == "text" {
                    Label("Guessed from the text. Please check every field.", systemImage: "exclamationmark.triangle")
                        .foregroundStyle(KeptColor.warning)
                } else if source == "none", !reader.filled {
                    Label(
                        "Nothing could be read from the PDF. Enter the details yourself; the PDF is kept with the bill.",
                        systemImage: "doc.text"
                    )
                }
                ForEach(Array(warnings.enumerated()), id: \.offset) { _, warning in
                    Label(warning, systemImage: "exclamationmark.triangle")
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                }
            }
        }
    }

    @ViewBuilder
    private var slipSection: some View {
        let slips = page.slips ?? []
        if slips.count > 1 {
            Section {
                ForEach(slips) { slip in
                    Button {
                        Task { await select(slip) }
                    } label: {
                        BillSlipRow(slip: slip)
                    }
                    .tint(.primary)
                    .accessibilityAddTraits(slip.selected ? .isSelected : [])
                }
            } header: {
                Text("This PDF has \(slips.count) payment slips")
            } footer: {
                Text("They can be alternatives, such as one full payment or instalments. Pick the one this bill is for.")
            }
        }
    }

    private func select(_ slip: BillSlipOption) async {
        store.query["slip"] = String(slip.number)
        await store.load()
    }

    private func save() async {
        let form = values.formFields(documentId: page.documentId)
        await store.submit("create", form: form, reload: false)
    }

    /// Sends the document to the `upload` action and reloads the page with the document the server stored.
    /// The action answers with a redirect to `/bills/new?document=<id>`; it is read here instead of followed,
    /// because following it would open a new page without the query.
    /// False when nothing was sent because the session is gone.
    @discardableResult
    private func upload(_ document: BillPickedDocument) async -> Bool {
        if uploading { return false }
        uploading = true
        uploadError = nil
        defer { uploading = false }
        var form = FormFields()
        form.file("file", name: document.name, contentType: "application/pdf", data: document.data)
        do {
            let result = try await SDKClient.shared.action("bills/new", "upload", form: form)
            guard result.ok else {
                uploadError = result.fieldErrors["file"] ?? result.message ?? "The file could not be uploaded."
                return true
            }
            guard let documentId = BillText.documentId(inRedirect: result.redirect) else {
                uploadError = "The server did not say where the document went. Try again."
                return true
            }
            reader.hold(document.text, documentId: documentId)
            store.query["document"] = documentId
            await store.load()
        } catch let error as KeptError {
            uploadError = error.message
            return error.kind != .unauthorized
        } catch {
            uploadError = "The file could not be uploaded."
        }
        return true
    }
}

private struct BillSlipRow: View {
    let slip: BillSlipOption

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            Image(systemName: slip.selected ? "largecircle.fill.circle" : "circle")
                .foregroundStyle(slip.selected ? Color.accentColor : Color.secondary)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2) {
                if let amount = slip.amount {
                    AmountText(amount, slip.currency).fontWeight(.semibold)
                } else {
                    Text("No fixed amount").fontWeight(.semibold)
                }
                Text(BillText.slipSubtitle(slip)).font(.caption).foregroundStyle(.secondary)
                if let reference = slip.reference {
                    Text(BillText.groupReference(reference)).font(.caption.monospaced()).foregroundStyle(.secondary)
                }
            }
            Spacer(minLength: 8)
            if slip.billId != nil {
                Text("Bill added").font(.caption).foregroundStyle(.secondary)
            }
        }
    }
}
