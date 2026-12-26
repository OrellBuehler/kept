import SwiftUI

/// The payment a suggestion is about.
struct BillSuggestionPayment: View {
    let payment: BillTransaction

    @Environment(\.formats) private var formats

    var body: some View {
        ValueRow(payment.title, subtitle: formats.date(payment.bookingDate) + " \u{00B7} " + payment.accountName) {
            AmountText(payment.amount, payment.currency, tone: .signed)
        }
    }
}

/// Why a payment is suggested, and yes or no to it. The rows of one list cell.
struct BillSuggestionAnswer: View {
    let suggestion: BillSuggestion
    let onBillPage: Bool
    var billRemaining: Int64?
    /// Several bills (or payments) to choose from: the buttons say "this one".
    let several: Bool
    var primary = false
    let busy: Bool
    let onConfirm: () -> Void
    let onDismiss: () -> Void

    @Environment(\.formats) private var formats

    private var sentence: String {
        let currency = suggestion.bill.currency
        return BillText.suggestionSentence(
            suggestion,
            onBillPage: onBillPage,
            billRemaining: billRemaining,
            money: { formats.money($0, currency) }
        )
    }

    /// The web names other bills on the bill's page; the list shows them already when there are several.
    private var warnings: [String] {
        var notes = BillText.suggestionNotes(suggestion)
        if !onBillPage, several { notes.removeAll { $0 == "This payment also fits another of your bills." } }
        if BillText.unexplainedAmbiguity(suggestion) { notes.append("Several matches") }
        return notes
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(sentence).font(.caption).foregroundStyle(.secondary)
            ForEach(warnings, id: \.self) { note in
                Text(note).font(.caption).foregroundStyle(KeptColor.warning)
            }
            HStack(spacing: 12) {
                confirmButton
                Button(several ? "Not this one" : "No", action: onDismiss)
                    .buttonStyle(.borderless)
                    .disabled(busy)
            }
            .controlSize(.small)
        }
        .padding(.vertical, 4)
    }

    @ViewBuilder
    private var confirmButton: some View {
        let title = several ? "It paid this one" : "Yes, link it"
        if primary {
            Button(title, action: onConfirm)
                .buttonStyle(.borderedProminent)
                .disabled(busy)
        } else {
            Button(title, action: onConfirm)
                .buttonStyle(.bordered)
                .disabled(busy)
        }
    }
}

/// One payment on the bills tab and every bill it could have paid.
struct BillSuggestionCard: View {
    let store: PageStore<BillsPage>
    let group: BillSuggestionGroup

    @Environment(\.formats) private var formats

    private var several: Bool { group.items.count > 1 }

    var body: some View {
        if let first = group.items.first {
            BillSuggestionPayment(payment: first.transaction)
        }
        if several {
            Text("Fits \(group.items.count) of your bills. Which one did it pay?")
                .font(.caption)
                .foregroundStyle(.secondary)
        }
        if BillText.sameBillTwice(group.items) {
            Text("These look like the same bill entered twice. Link the payment to one of them, then open the other and delete it.")
                .font(.caption)
                .foregroundStyle(KeptColor.warning)
        }
        ForEach(group.items) { suggestion in
            billLink(suggestion.bill)
            BillSuggestionAnswer(
                suggestion: suggestion,
                onBillPage: false,
                several: several,
                busy: store.busy,
                onConfirm: { Task { await confirm(suggestion) } },
                onDismiss: { Task { await dismiss(suggestion) } }
            )
        }
    }

    private func billLink(_ bill: BillSuggestion.BillRef) -> some View {
        NavigationLink(value: Route.bill(bill.id)) {
            VStack(alignment: .leading, spacing: 2) {
                Text(bill.creditorName ?? "Unnamed creditor").fontWeight(.medium)
                Text(details(bill)).font(.caption).foregroundStyle(.secondary)
            }
        }
    }

    private func details(_ bill: BillSuggestion.BillRef) -> String {
        var parts: [String] = []
        if let amount = bill.amount {
            parts.append(formats.money(amount, bill.currency))
        } else {
            parts.append("Open amount")
        }
        if let due = bill.dueDate {
            parts.append("Due " + formats.date(due))
        } else {
            parts.append("No due date")
        }
        if let number = bill.invoiceNumber, !number.isEmpty { parts.append("No. " + number) }
        return parts.joined(separator: " \u{00B7} ")
    }

    private func confirm(_ suggestion: BillSuggestion) async {
        let form = BillForms.confirm(
            billId: suggestion.bill.id,
            transactionId: suggestion.transaction.id,
            amount: suggestion.amount,
            currency: suggestion.bill.currency
        )
        await store.submit("confirmSuggestion", form: form, showRefusal: true)
    }

    private func dismiss(_ suggestion: BillSuggestion) async {
        let form = BillForms.dismiss(billId: suggestion.bill.id, transactionId: suggestion.transaction.id)
        await store.submit("dismissSuggestion", form: form, showRefusal: true)
    }
}
