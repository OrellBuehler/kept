import SwiftUI

/// The payments that could be linked to a bill, likely ones first, with search.
struct BillFindSheet: View {
    let store: PageStore<BillDetailPage>
    let onImport: () -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var search: String
    @State private var picked: BillCandidate?

    init(store: PageStore<BillDetailPage>, onImport: @escaping () -> Void) {
        self.store = store
        self.onImport = onImport
        _search = State(initialValue: store.query["q"] ?? "")
    }

    var body: some View {
        NavigationStack {
            content
                .navigationTitle(title)
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button("Close") { dismiss() }
                    }
                }
                .searchable(
                    text: $search,
                    placement: .navigationBarDrawer(displayMode: .always),
                    prompt: "Name, reference or amount"
                )
                .task(id: search) { await applySearch() }
                .navigationDestination(item: $picked) { candidate in
                    BillLinkForm(
                        store: store,
                        candidate: candidate,
                        currency: store.state.value?.bill.currency ?? candidate.currency,
                        onLinked: { dismiss() }
                    )
                }
        }
    }

    private var title: String {
        guard let bill = store.state.value?.bill else { return "Find payment" }
        return BillText.findLabel(bill)
    }

    @ViewBuilder
    private var content: some View {
        if let page = store.state.value {
            BillCandidateList(store: store, page: page, onPick: { picked = $0 }, onImport: onImport)
        } else {
            ProgressView()
        }
    }

    private func applySearch() async {
        let text = search.trimmingCharacters(in: .whitespacesAndNewlines)
        if text == (store.query["q"] ?? "") { return }
        do {
            try await Task.sleep(for: .milliseconds(300))
        } catch {
            return
        }
        store.query["q"] = text.isEmpty ? nil : text
        await store.load()
    }
}

private struct BillCandidateList: View {
    let store: PageStore<BillDetailPage>
    let page: BillDetailPage
    let onPick: (BillCandidate) -> Void
    let onImport: () -> Void

    @Environment(\.formats) private var formats

    private var hint: String {
        let currency = page.bill.currency
        return BillText.findHint(page.bill, money: { formats.money($0, currency) })
    }

    var body: some View {
        List {
            Section {
                if page.candidates.items.isEmpty { emptyRows }
                ForEach(page.candidates.items) { candidate in
                    Button {
                        onPick(candidate)
                    } label: {
                        BillCandidateRow(candidate: candidate)
                    }
                    .tint(.primary)
                }
            } header: {
                Text(hint).textCase(nil)
            }
            LoadMoreRow(store: store)
        }
    }

    @ViewBuilder
    private var emptyRows: some View {
        if page.candidateQuery.isEmpty {
            Text("No \(page.bill.currency) payment left to link.").foregroundStyle(.secondary)
            Button("Import statement", action: onImport)
        } else {
            Text("No payment matches \"\(page.candidateQuery)\".").foregroundStyle(.secondary)
        }
    }
}

private struct BillCandidateRow: View {
    let candidate: BillCandidate

    @Environment(\.formats) private var formats

    private var subtitle: String {
        let line = formats.date(candidate.bookingDate) + " \u{00B7} " + candidate.accountName
        if candidate.counterpartyName != nil, let description = candidate.description, !description.isEmpty {
            return description + "\n" + line
        }
        return line
    }

    var body: some View {
        ValueRow(candidate.title, subtitle: subtitle) {
            AmountText(candidate.amount, candidate.currency, tone: .signed)
            if abs(candidate.unallocated) != abs(candidate.amount) {
                HStack(spacing: 4) {
                    AmountText(abs(candidate.unallocated), candidate.currency)
                    Text("not linked yet")
                }
                .font(.caption)
                .foregroundStyle(.secondary)
            }
            ForEach(BillText.candidateMatches(candidate), id: \.self) { label in
                Pill(label, color: KeptColor.positive)
            }
        }
    }
}

/// Choose how much of a payment pays the bill. Going back picks another payment.
private struct BillLinkForm: View {
    let store: PageStore<BillDetailPage>
    let candidate: BillCandidate
    let currency: String
    let onLinked: () -> Void

    @State private var amount: String

    init(store: PageStore<BillDetailPage>, candidate: BillCandidate, currency: String, onLinked: @escaping () -> Void) {
        self.store = store
        self.candidate = candidate
        self.currency = currency
        self.onLinked = onLinked
        _amount = State(initialValue: Formats.amountInput(candidate.suggestedAmount, currency))
    }

    private var refund: Bool { candidate.suggestedAmount < 0 }

    var body: some View {
        Form {
            Section {
                BillCandidateRow(candidate: candidate)
            }
            Section {
                AmountField(refund ? "Refund amount" : "Amount for this bill", text: $amount, currency: currency)
                FieldError(store.formErrors["amount"])
                FieldError(store.formErrors["transactionId"])
                FieldError(store.formErrors["form"])
            } header: {
                Text(refund ? "Refund amount" : "Amount for this bill")
            } footer: {
                Text(refund
                    ? "Keep the minus sign: it records money coming back."
                    : "Change it if only part of the payment was for this bill.")
            }
        }
        .navigationTitle("Link payment")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                if store.busy {
                    ProgressView()
                } else {
                    Button("Link payment") { Task { await submit() } }
                }
            }
        }
        .onAppear { store.formErrors = [:] }
    }

    private func submit() async {
        var form = FormFields()
        form.set("transactionId", candidate.id)
        form.set("amount", amount.trimmingCharacters(in: .whitespacesAndNewlines))
        if await store.submit("allocate", form: form) != nil { onLinked() }
    }
}
