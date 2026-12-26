import QuickLook
import SwiftUI

/// The files attached to a payment. Its pickers, preview and dialog are `TransactionReceiptPresentations`.
struct TransactionReceiptsSection: View {
    @Bindable var model: TransactionReceiptsModel
    let store: PageStore<AccountPage>
    let transactionId: String
    let receipts: [AccountPage.Receipt]

    var body: some View {
        Section("Receipts") {
            ForEach(receipts) { receipt in
                row(receipt)
            }
            ForEach(model.uploads) { upload in
                uploadRow(upload)
            }
            if receipts.count >= TransactionReceiptLogic.maxPerPayment {
                Text(TransactionReceiptLogic.full).font(.footnote).foregroundStyle(.secondary)
            } else {
                addMenu
            }
        }
    }

    private func row(_ receipt: AccountPage.Receipt) -> some View {
        HStack(spacing: 12) {
            Button {
                Task { await model.open(receipt, transactionId: transactionId, store: store) }
            } label: {
                fileLabel(receipt)
            }
            .buttonStyle(.borderless)
            Button {
                model.removing = receipt
            } label: {
                Image(systemName: "xmark").foregroundStyle(.secondary).frame(minWidth: 32, minHeight: 32)
            }
            .buttonStyle(.borderless)
            .disabled(store.busy)
            .accessibilityLabel("Remove \(receipt.fileName)")
        }
    }

    private func fileLabel(_ receipt: AccountPage.Receipt) -> some View {
        HStack(spacing: 12) {
            IconBadge(TransactionReceiptLogic.icon(receipt.mimeType), tint: .secondary)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2) {
                Text(receipt.fileName).foregroundStyle(Color.primary).lineLimit(1).truncationMode(.middle)
                Text(BillText.fileSize(receipt.size)).font(.caption).foregroundStyle(.secondary)
            }
            Spacer(minLength: 8)
            if model.opening == receipt.id { ProgressView() }
        }
        .contentShape(Rectangle())
    }

    private func uploadRow(_ upload: TransactionReceiptsModel.Upload) -> some View {
        HStack(spacing: 12) {
            if upload.error == nil {
                ProgressView().frame(width: 36, height: 36)
            } else {
                IconBadge("exclamationmark.triangle", tint: KeptColor.negative)
                    .accessibilityHidden(true)
            }
            VStack(alignment: .leading, spacing: 2) {
                Text(upload.name).lineLimit(1).truncationMode(.middle)
                if let error = upload.error {
                    Text(error).font(.caption).foregroundStyle(KeptColor.negative)
                } else {
                    Text("Adding…").font(.caption).foregroundStyle(.secondary)
                }
            }
            Spacer(minLength: 8)
            if upload.error != nil {
                Button {
                    model.dismiss(upload.id)
                } label: {
                    Image(systemName: "xmark").foregroundStyle(.secondary).frame(minWidth: 32, minHeight: 32)
                }
                .buttonStyle(.borderless)
                .accessibilityLabel("Dismiss the error for \(upload.name)")
            }
        }
    }

    private var addMenu: some View {
        Menu {
            BillDocumentButtons(
                showFiles: $model.showFiles,
                showPhotos: $model.showPhotos,
                showScanner: $model.showScanner
            )
        } label: {
            Label("Add receipt", systemImage: "paperclip")
        }
    }
}

/// What the receipts section opens. It sits on the whole list, so that each is there only once.
struct TransactionReceiptPresentations: ViewModifier {
    @Bindable var model: TransactionReceiptsModel
    let store: PageStore<AccountPage>
    let transactionId: String

    private var removeShown: Binding<Bool> {
        Binding(
            get: { model.removing != nil },
            set: { if !$0 { model.removing = nil } }
        )
    }

    func body(content: Content) -> some View {
        content
            .billDocumentSources(
                showFiles: $model.showFiles,
                showPhotos: $model.showPhotos,
                showScanner: $model.showScanner,
                onPicked: { document in model.add(document, store: store, transactionId: transactionId) },
                onFailed: { reason in model.refuse(reason) }
            )
            .quickLookPreview($model.preview)
            .confirmationDialog(
                "Remove this receipt?",
                isPresented: removeShown,
                titleVisibility: .visible,
                presenting: model.removing
            ) { receipt in
                Button("Remove", role: .destructive) {
                    Task { await remove(receipt) }
                }
                Button("Cancel", role: .cancel) {}
            } message: { receipt in
                Text("\(receipt.fileName) is deleted from this payment.")
            }
    }

    private func remove(_ receipt: AccountPage.Receipt) async {
        var form = FormFields()
        form.set("transactionId", transactionId)
        form.set("receiptId", receipt.id)
        await store.submit("removeReceipt", form: form, showRefusal: true)
    }
}
