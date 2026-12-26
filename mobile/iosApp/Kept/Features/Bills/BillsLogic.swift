import Foundation

/// One payment and every bill it is suggested for.
struct BillSuggestionGroup: Sendable, Identifiable {
    let id: String
    var items: [BillSuggestion]
}

/// The decisions of the bill screens, following the web. Pure, so they are tested.
extension BillText {
    /// What is still to pay, most urgent first, as the web's "To pay" view.
    nonisolated static func toPay(_ page: BillsPage) -> [BillRecord] {
        var seen: Set<String> = []
        let all: [BillRecord] = page.groups.overdue + page.groups.dueSoon + (page.openLater ?? [])
        return all.filter { seen.insert($0.id).inserted }
    }

    nonisolated static func suggestionGroups(_ suggestions: [BillSuggestion]) -> [BillSuggestionGroup] {
        var groups: [BillSuggestionGroup] = []
        for suggestion in suggestions {
            if let index = groups.firstIndex(where: { $0.id == suggestion.transactionId }) {
                groups[index].items.append(suggestion)
            } else {
                groups.append(BillSuggestionGroup(id: suggestion.transactionId, items: [suggestion]))
            }
        }
        return groups
    }

    /// Two of the bills a payment fits look like one bill entered twice.
    nonisolated static func sameBillTwice(_ items: [BillSuggestion]) -> Bool {
        var seen: Set<String> = []
        for item in items {
            let amount = item.bill.amount.map { String($0) } ?? ""
            let key = [item.bill.creditorName ?? "", amount, item.bill.currency].joined(separator: "|")
            if !seen.insert(key).inserted { return true }
        }
        return false
    }

    nonisolated static func isToPay(_ bill: BillRecord) -> Bool {
        bill.status == "open" || bill.status == "partially_paid"
    }

    /// Money is still to be paid or to come back: linking a payment is then the next step.
    nonisolated static func isUnsettled(_ bill: BillRecord) -> Bool {
        bill.status != "paid" && bill.status != "cancelled"
    }

    nonisolated static func findLabel(_ bill: BillRecord) -> String {
        if refundExpected(status: bill.status) { return "Find the refund" }
        if bill.status == "partially_paid" { return "Find another payment" }
        if bill.status == "open" { return "Find the payment" }
        return bill.allocationCount > 0 ? "Link another payment" : "Link a payment"
    }

    /// Where a bill stands, as the sentence at the top of its page says it.
    nonisolated static func statusSentence(
        _ bill: BillRecord,
        money: (Int64) -> String,
        date: (String) -> String
    ) -> String {
        let hint = dueHint(dueInDays: bill.dueInDays, overdue: bill.overdue, status: bill.status)
        let due: String = hint.map { ", " + $0.lowercased() } ?? ""
        switch bill.status {
        case "paid":
            let word = bill.kind == "credit_note" ? "Money received" : "Paid"
            guard let paid = bill.lastPaymentDate else { return word }
            return word + " on " + date(paid)
        case "cancelled":
            return "Cancelled"
        case "credit_due":
            guard let remaining = bill.remaining, bill.settled != 0 else { return "Waiting for refund" }
            return money(remaining) + " still waiting for refund"
        case "overpaid":
            let extra = money(bill.settled - (bill.amount ?? 0))
            return bill.kind == "invoice" ? extra + " paid too much, waiting for refund" : extra + " more came back than expected"
        default:
            if bill.status == "partially_paid", let remaining = bill.remaining {
                return money(remaining) + " still to pay" + due
            }
            return (bill.overdue ? "Not paid" : "Not paid yet") + due
        }
    }

    /// Why a payment is suggested. `onBillPage` words it for the bill's own page, where
    /// `billRemaining` also tells a part payment apart. `money` formats amounts of the bill.
    nonisolated static func suggestionSentence(
        _ suggestion: BillSuggestion,
        onBillPage: Bool,
        billRemaining: Int64?,
        money: (Int64) -> String
    ) -> String {
        let what = suggestion.rule == "reference" ? "Same reference number as " : "Same IBAN and amount as "
        let other = onBillPage ? "this bill." : "the payment."
        var sentences: [String] = [what + other]
        if suggestion.amount != abs(suggestion.transaction.amount) || suggestion.amount < 0 {
            let of = onBillPage ? " of it would count for this bill." : " of the payment would count for this bill."
            sentences.append(money(suggestion.amount) + of)
        }
        if suggestion.amount < 0 { sentences.append("This is a refund for the bill.") }
        if let billRemaining, suggestion.amount > 0, suggestion.amount < billRemaining {
            sentences.append("It pays part of it: " + money(billRemaining - suggestion.amount) + " would stay open.")
        }
        return sentences.joined(separator: " ")
    }

    /// Why the server thinks a payment is the one.
    nonisolated static func candidateMatches(_ candidate: BillCandidate) -> [String] {
        var labels: [String] = []
        if candidate.sameAmount == true { labels.append("Same amount") }
        if candidate.sameCreditor == true { labels.append("Same payee") }
        return labels
    }

    /// The line above the payments that could be linked.
    nonisolated static func findHint(_ bill: BillRecord, money: (Int64) -> String) -> String {
        if isToPay(bill), let remaining = bill.remaining {
            let to: String = bill.creditorName.map { " to " + $0 } ?? ""
            return money(remaining) + " still to pay" + to + "."
        }
        switch bill.status {
        case "credit_due": return "Pick the refund."
        case "overpaid": return "Pick the refund. It counts with a minus sign."
        default: return "Pick a payment for this bill."
        }
    }
}
