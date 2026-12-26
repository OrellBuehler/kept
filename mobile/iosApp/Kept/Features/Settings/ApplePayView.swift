import SwiftUI

/// How to set up the automation that logs Apple Pay payments, and the payments that are not on the server yet.
struct ApplePayView: View {
    @Environment(\.openURL) private var openURL
    @State private var waiting: [WaitingCardPayment] = []
    @State private var completing: WaitingCardPayment?
    @State private var removing: WaitingCardPayment?

    var body: some View {
        List {
            if !waiting.isEmpty { waitingSection }
            Section {
                ForEach(Array(Self.steps.enumerated()), id: \.offset) { index, step in
                    Label {
                        Text(step)
                    } icon: {
                        Text("\(index + 1)").monospacedDigit().foregroundStyle(.secondary)
                    }
                }
                Button("Open Shortcuts") {
                    if let url = URL(string: "shortcuts://") { openURL(url) }
                }
            } header: {
                Text("Log payments by themselves")
            } footer: {
                Text(Self.footer)
            }
        }
        .navigationTitle("Apple Pay")
        .navigationBarTitleDisplayMode(.inline)
        .task { await reload() }
        .refreshable { await sendAgain() }
        .sheet(item: $completing) { payment in
            CompleteCardPaymentSheet(payment: payment) { await reload() }
        }
        .confirmationDialog(
            "Remove payment",
            isPresented: removeDialog,
            titleVisibility: .visible,
            presenting: removing
        ) { payment in
            Button("Remove", role: .destructive) {
                Task { await remove(payment) }
            }
        } message: { _ in
            Text("It is not saved in Kept. You can still add it by hand, or import it with the statement.")
        }
    }

    private static let steps = [
        "In the Shortcuts app open Automation, tap + and choose Wallet. On iOS 18 it is called Transaction.",
        "Choose the cards that belong to one account and Run Immediately. Add another automation for another account.",
        "Create a new shortcut for it and add the Kept action \u{201C}Log an Apple Pay payment\u{201D}.",
        "Tap Amount, choose Shortcut Input, tap it again and choose Amount. Do the same with Merchant, then choose the account.",
    ]

    private static let footer = "For payments you make with the iPhone in a shop. If your server is out of reach, the payment waits "
        + "on this iPhone, encrypted, and is sent later. A declined payment can be logged too: delete it in Kept. "
        + "The import of your statement recognises logged payments."

    private var waitingSection: some View {
        Section {
            ForEach(waiting) { payment in
                WaitingCardPaymentRow(payment: payment) { completing = payment }
                    .swipeActions {
                        Button(role: .destructive) {
                            removing = payment
                        } label: {
                            Label("Remove", systemImage: "trash")
                        }
                    }
            }
            Button("Send now") {
                Task { await sendAgain() }
            }
        } header: {
            Text("Not in Kept yet")
        }
    }

    private var removeDialog: Binding<Bool> {
        Binding(get: { removing != nil }, set: { if !$0 { removing = nil } })
    }

    private func reload() async {
        waiting = await SDKClient.shared.waitingCardPayments()
    }

    private func sendAgain() async {
        await SDKClient.shared.sendCardPayments()
        await reload()
    }

    private func remove(_ payment: WaitingCardPayment) async {
        await SDKClient.shared.removeCardPayment(payment.id)
        await reload()
    }
}

private struct WaitingCardPaymentRow: View {
    let payment: WaitingCardPayment
    let onComplete: () -> Void

    @Environment(\.formats) private var formats

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            ValueRow(payment.title, subtitle: "\(formats.date(payment.date)) · \(payment.accountName)") {
                if let minor = payment.minor {
                    AmountText(minor, payment.currency)
                } else {
                    Text(formats.hideAmounts ? "•••" : payment.paid).monospacedDigit()
                }
            }
            if let problem = payment.problem {
                Text(problem)
                    .font(.footnote)
                    .foregroundStyle(KeptColor.warning)
                Button("Enter the amount", action: onComplete)
                    .font(.footnote)
            }
        }
    }
}

private struct CompleteCardPaymentSheet: View {
    let payment: WaitingCardPayment
    let onDone: () async -> Void

    @Environment(\.formats) private var formats
    @State private var amount: String
    @State private var busy = false
    @State private var error: String?

    init(payment: WaitingCardPayment, onDone: @escaping () async -> Void) {
        self.payment = payment
        self.onDone = onDone
        _amount = State(initialValue: payment.minor.map { Formats.amountInput($0, payment.currency) } ?? "")
    }

    var body: some View {
        FormSheet("Payment", busy: busy, error: error, onSubmit: save) {
            Section {
                LabeledContent("Merchant", value: payment.title)
                LabeledContent("Paid", value: formats.hideAmounts ? "•••" : payment.paid)
                LabeledContent("Account", value: payment.accountName)
            }
            Section {
                AmountField("Amount", text: $amount, currency: payment.currency)
            } footer: {
                if let problem = payment.problem { Text(problem) }
            }
        }
    }

    private func save() async -> Bool {
        busy = true
        defer { busy = false }
        do {
            try await SDKClient.shared.completeCardPayment(payment, amount: amount)
        } catch {
            self.error = (error as? KeptError)?.message ?? "The payment was not saved."
            return false
        }
        await onDone()
        return true
    }
}

extension WaitingCardPayment {
    var title: String { merchant.isEmpty ? "Card payment" : merchant }
}
