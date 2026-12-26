import Foundation
import Observation

/// The receipts of the payment details: the files being added, one after the other, and the one opened.
@MainActor
@Observable
final class TransactionReceiptsModel {
    struct Upload: Identifiable {
        let id = UUID()
        let name: String
        /// Nil when there was nothing to send.
        let document: BillPickedDocument?
        /// Nil while it waits or is being sent.
        var error: String?
    }

    private(set) var uploads: [Upload] = []
    /// The id of the receipt being downloaded.
    private(set) var opening: String?
    var preview: URL?
    var removing: AccountPage.Receipt?
    var showFiles = false
    var showPhotos = false
    var showScanner = false

    /// False once the details are closed: a failure is then reported through the page.
    @ObservationIgnored var visible = true
    @ObservationIgnored private var running = false

    func dismiss(_ id: UUID) {
        uploads.removeAll { $0.id == id }
    }

    /// A file that could not be picked.
    func refuse(_ reason: String) {
        uploads.removeAll { $0.error != nil }
        uploads.append(Upload(name: "Receipt", document: nil, error: reason))
    }

    func add(_ document: BillPickedDocument, store: PageStore<AccountPage>, transactionId: String) {
        uploads.removeAll { $0.error != nil }
        let attached = store.state.value?.receipts?[transactionId]?.count ?? 0
        var upload = Upload(name: document.name, document: document)
        if attached + uploads.count >= TransactionReceiptLogic.maxPerPayment {
            upload.error = TransactionReceiptLogic.tooMany
        }
        uploads.append(upload)
        if running { return }
        running = true
        Task { await run(store: store, transactionId: transactionId) }
    }

    private func run(store: PageStore<AccountPage>, transactionId: String) async {
        defer { running = false }
        while let next = uploads.first(where: { $0.error == nil }), let document = next.document {
            if let reason = await send(document, store: store, transactionId: transactionId) {
                if let index = uploads.firstIndex(where: { $0.id == next.id }) { uploads[index].error = reason }
                if !visible { store.message = "\(next.name): \(reason)" }
            } else {
                uploads.removeAll { $0.id == next.id }
            }
        }
    }

    /// Nil when the file was added, otherwise why not.
    private func send(_ document: BillPickedDocument, store: PageStore<AccountPage>, transactionId: String) async -> String? {
        let failed = "Could not add the file. Please try again."
        var form = FormFields()
        form.set("transactionId", transactionId)
        form.file("file", name: document.name, contentType: "application/pdf", data: document.data)
        // The store runs one action at a time and drops another one.
        while store.busy {
            do {
                try await Task.sleep(for: .milliseconds(200))
            } catch {
                return failed
            }
        }
        let known = Set((store.state.value?.receipts?[transactionId] ?? []).map { $0.id })
        guard let result = await store.submit("addReceipt", form: form) else {
            let reason = store.formErrors["file"] ?? store.formErrors.values.first ?? store.message ?? failed
            // Shown at the section instead of in an alert.
            store.message = nil
            return reason
        }
        // The server keeps one receipt per content and payment.
        let answer = try? result.decode(TransactionReceiptAnswer.self)
        if let ids = answer?.receiptIds, !ids.isEmpty, ids.allSatisfy({ known.contains($0) }) {
            store.message = "\(document.name) is already attached"
        }
        return nil
    }

    func open(_ receipt: AccountPage.Receipt, transactionId: String, store: PageStore<AccountPage>) async {
        if opening != nil { return }
        opening = receipt.id
        defer { opening = nil }
        do {
            let file = try await SDKClient.shared.download("payments/\(transactionId)/receipts/\(receipt.id)")
            let name = TransactionReceiptLogic.previewName(receipt.fileName, mimeType: receipt.mimeType)
            let url = FileManager.default.temporaryDirectory.appendingPathComponent(name)
            try file.data.write(to: url, options: .atomic)
            preview = url
        } catch let error as KeptError {
            store.message = error.message
        } catch is CancellationError {
            // The details went away; nothing to show.
        } catch {
            store.message = "The receipt could not be opened."
        }
    }
}
