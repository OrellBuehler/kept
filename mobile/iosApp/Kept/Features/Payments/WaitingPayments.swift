import Observation
import SwiftUI

/// The new payments this device keeps until the server has them.
@MainActor
@Observable
final class WaitingPayments {
    static let shared = WaitingPayments()

    nonisolated static let keptMessage = "Saved on this iPhone. It is sent when your server can be reached."

    private(set) var payments: [WaitingPayment] = []
    /// Counts those that got through later: a list of payments on screen is then out of date.
    private(set) var sent = 0

    /// How many wait for the user, and not only for the server.
    var problems: Int { payments.filter { $0.problem != nil }.count }

    func update(_ payments: [WaitingPayment], sent: Int) {
        self.payments = payments
        self.sent = sent
    }

    /// For a list that just came from the server: what waits for it can be sent as well.
    func serverAnswered() {
        guard payments.contains(where: { $0.problem == nil }) else { return }
        Task { await SDKClient.shared.sendPayments() }
    }
}

extension View {
    /// For a list of payments: sends what waits once the server answers, and loads again when some of it got through.
    func followsWaitingPayments<T: Decodable & Sendable>(_ store: PageStore<T>) -> some View {
        modifier(FollowWaitingPayments(store: store))
    }
}

private struct FollowWaitingPayments<T: Decodable & Sendable>: ViewModifier {
    let store: PageStore<T>

    func body(content: Content) -> some View {
        content
            .onChange(of: store.revision) {
                if store.asOf == nil { WaitingPayments.shared.serverAnswered() }
            }
            .onChange(of: WaitingPayments.shared.sent) {
                Task { await store.load() }
            }
    }
}

/// The payments the server does not have yet, of one account or of all; nothing without any. A tap opens the form.
struct WaitingPaymentsSection: View {
    var accountId: String?
    var cardsOnly = false

    @Environment(Router.self) private var router

    private var shown: [WaitingPayment] {
        WaitingPayments.shared.payments.filter { payment in
            (accountId == nil || payment.accountId == accountId) && (!cardsOnly || payment.paid != nil)
        }
    }

    var body: some View {
        let payments = shown
        if !payments.isEmpty {
            Section {
                ForEach(payments) { payment in
                    Button {
                        router.editingPayment = payment
                    } label: {
                        WaitingPaymentRow(payment: payment, showsAccount: accountId == nil)
                    }
                    .tint(.primary)
                }
            } header: {
                Text("Not in Kept yet")
            } footer: {
                Text("These payments are sent when your server can be reached. Totals and balances do not include them yet.")
            }
        }
    }
}

private struct WaitingPaymentRow: View {
    let payment: WaitingPayment
    let showsAccount: Bool

    @Environment(\.formats) private var formats

    private var subtitle: String {
        let date = formats.date(payment.date)
        return showsAccount ? date + " · " + payment.accountName : date
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            ValueRow(payment.title.isEmpty ? "No description" : payment.title, subtitle: subtitle) {
                if let minor = payment.minor {
                    AmountText(minor, payment.currency, tone: .signed, showPlus: minor > 0)
                } else if let paid = payment.paid {
                    Text(formats.hideAmounts ? "•••" : paid).monospacedDigit()
                }
                if payment.problem == nil {
                    Pill("Waiting")
                } else {
                    Pill("Not sent", color: KeptColor.warning)
                }
            }
            if let problem = payment.problem { WaitingPaymentProblem(problem) }
        }
    }
}

/// Why a payment was not taken. The server writes some messages with amounts in them.
struct WaitingPaymentProblem: View {
    let text: String

    @Environment(\.formats) private var formats

    init(_ text: String) {
        self.text = text
    }

    var body: some View {
        Text(formats.hideAmounts ? SDKClient.shared.maskAmounts(text) : text)
            .font(.footnote)
            .foregroundStyle(KeptColor.warning)
    }
}
