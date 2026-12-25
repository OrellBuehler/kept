import SwiftUI

/// The details of one payment over the list. They come from its account's page with `?tx=`, which
/// carries the payment wherever it sits in that account.
struct PaymentSheet: View {
    let accountId: String
    let transactionId: String

    @Environment(\.dismiss) private var dismiss
    @Environment(Router.self) private var router
    @State private var store: PageStore<AccountPage>
    /// Once shown, a payment that is gone was deleted: the details handle that themselves.
    @State private var shown = false

    init(accountId: String, transactionId: String) {
        self.accountId = accountId
        self.transactionId = transactionId
        _store = State(initialValue: PageStore<AccountPage>(path: "accounts/\(accountId)", query: ["tx": transactionId]))
    }

    var body: some View {
        Group {
            if shown || store.state.value?.transaction(withId: transactionId) != nil {
                AccountTransactionSheet(store: store, transactionId: transactionId)
                    .onAppear { shown = true }
            } else {
                placeholder
            }
        }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            if let asOf = store.asOf { AsOfBanner(date: asOf, refreshing: store.loading) }
        }
        .task { await store.loadIfNeeded() }
    }

    private var placeholder: some View {
        NavigationStack {
            status
                .navigationTitle("Transaction")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .confirmationAction) {
                        Button("Done") { dismiss() }
                    }
                }
        }
    }

    @ViewBuilder
    private var status: some View {
        switch store.state {
        case .loading:
            ProgressView()
        case let .failed(message, _):
            ContentUnavailableView {
                Label("Something went wrong", systemImage: "exclamationmark.triangle")
            } description: {
                Text(message)
            } actions: {
                Button("Try again") { Task { await store.load() } }
            }
        case .ready:
            ContentUnavailableView {
                Label("Payment not found", systemImage: "questionmark.circle")
            } description: {
                Text("This payment is not in the account's list.")
            } actions: {
                Button("Open account") {
                    dismiss()
                    router.push(.account(accountId))
                }
            }
        }
    }
}
