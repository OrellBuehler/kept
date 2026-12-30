import AppIntents
import Foundation

/// What Siri or Shortcuts says when an intent cannot do what was asked.
enum KeptIntentError: Error, CustomLocalizedStringResourceConvertible {
    case signedOut
    case unreachable
    /// A payment was sent, but whether the server saved it is unknown.
    case uncertain
    case noAccount
    case accountUnavailable
    case amount(currency: String)
    case currency(account: String, currency: String)
    case message(String)
    /// A payment by card that waits for the user.
    case notLogged(String)

    var localizedStringResource: LocalizedStringResource {
        switch self {
        case .signedOut:
            return "Sign in to Kept first. Open the app and sign in."
        case .unreachable:
            return "Kept could not reach the server."
        case .uncertain:
            return "Kept could not reach the server. Check the account before you add the payment again."
        case .noAccount:
            return "There is no account that takes payments. Add one in Kept first."
        case .accountUnavailable:
            return "That account no longer takes payments. Choose another one."
        case let .amount(currency):
            let decimals = Formats.exponent(currency)
            return "Give an amount above zero, with at most \(decimals) decimals for \(currency)."
        case let .currency(account, currency):
            return "\(account) is in \(currency). Give the amount in \(currency)."
        case let .message(text):
            return "\(text)"
        case let .notLogged(problem):
            return "This payment is not in Kept yet. \(problem) See Payments in Kept."
        }
    }

    /// For a call that only reads.
    static func reading(_ error: KeptError) -> KeptIntentError {
        switch error.kind {
        case .unauthorized: return .signedOut
        case .network: return .unreachable
        default: return .message(error.message)
        }
    }

    /// For a payment by card: out of reach is no error there, so a message says what else went wrong.
    static func logging(_ error: KeptError) -> KeptIntentError {
        error.kind == .unauthorized ? .signedOut : .message(error.message)
    }

    /// For a call that writes: without a clear answer the server may have saved it.
    static func writing(_ error: KeptError) -> KeptIntentError {
        switch error.kind {
        case .unauthorized: return .signedOut
        case .network, .server: return .uncertain
        default: return .message(error.message)
        }
    }
}

/// A bill as "What is due?" shows and says it. `amount` is nil when amounts are hidden or unknown.
struct IntentDueBill: Sendable, Identifiable, Equatable {
    let id: String
    let creditor: String
    let amount: String?
    let due: String?
    let overdue: Bool

    nonisolated static func from(_ bill: BillRecord, formats: Formats) -> IntentDueBill {
        var amount: String?
        if !formats.hideAmounts, let minor = bill.remaining ?? bill.amount {
            amount = formats.money(minor, bill.currency)
        }
        return IntentDueBill(
            id: bill.id,
            creditor: bill.creditorName ?? bill.invoiceNumber ?? "Unnamed creditor",
            amount: amount,
            due: bill.dueDate.map { formats.date($0) },
            overdue: bill.overdue
        )
    }
}

/// What the intents work out without a server. Pure, so it is tested.
enum IntentText {
    nonisolated static func takesPayments(type: String, archived: Bool) -> Bool {
        // The web's `isSpendingAccount`.
        !archived && !["property", "mortgage", "loan"].contains(type)
    }

    /// The minor units of a spoken or typed amount; nil when it is not above zero or has more
    /// decimals than the currency. The tolerance takes out floating point noise.
    nonisolated static func minorUnits(_ amount: Decimal, currency: String) -> Int64? {
        var scaled = amount
        for _ in 0 ..< Formats.exponent(currency) {
            scaled *= 10
        }
        var rounded = Decimal()
        NSDecimalRound(&rounded, &scaled, 0, .plain)
        let tolerance = Decimal(1) / Decimal(1000)
        let limit = Decimal(1_000_000_000_000_000)
        guard abs(scaled - rounded) < tolerance, rounded > 0, rounded < limit else { return nil }
        return Int64(NSDecimalNumber(decimal: rounded).stringValue)
    }

    nonisolated static func added(
        amount: String,
        payee: String,
        account: String,
        received: Bool,
        waits: Bool = false
    ) -> String {
        let way = received ? "from" : "at"
        if waits {
            return "Saved \(amount) \(way) \(payee) on this iPhone. It is sent to \(account) when your server can be reached."
        }
        return "Added \(amount) \(way) \(payee) to \(account)."
    }

    nonisolated static func dueSummary(overdue: [IntentDueBill], dueSoon: [IntentDueBill]) -> String {
        var sentences: [String] = []
        if overdue.count == 1, let bill = overdue.first {
            sentences.append("1 bill is overdue: \(phrase(bill)).")
        } else if overdue.count > 1 {
            var named = overdue.prefix(2).map { phrase($0) }.joined(separator: " and ")
            if overdue.count > 2 { named += ", and \(overdue.count - 2) more" }
            sentences.append("\(overdue.count) bills are overdue: \(named).")
        }
        if let next = dueSoon.first {
            var text = phrase(next)
            if let due = next.due { text += " on \(due)" }
            if dueSoon.count == 1 {
                sentences.append("1 bill is due soon: \(text).")
            } else {
                sentences.append("\(dueSoon.count) bills are due soon, the next one is \(text).")
            }
        }
        if sentences.isEmpty { return "Nothing is overdue or due soon." }
        return sentences.joined(separator: " ")
    }

    private nonisolated static func phrase(_ bill: IntentDueBill) -> String {
        guard let amount = bill.amount else { return bill.creditor }
        return "\(bill.creditor) for \(amount)"
    }
}
