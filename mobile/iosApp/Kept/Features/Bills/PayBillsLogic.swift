import Foundation

/// The rules of the web's "Pay bills" page (selection.ts). Pure, so they are tested.
enum PayBillsLogic {
    /// How far ahead a due date still counts as "pay it now".
    nonisolated static let dueSoonDays = 30

    /// The total of one currency.
    struct Sum: Equatable, Sendable {
        let currency: String
        var amount: Int64
    }

    private nonisolated static var utc: Calendar {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "UTC") ?? .gmt
        return calendar
    }

    nonisolated static func addDays(_ date: String, _ days: Int) -> String {
        guard let parsed = Formats.parseDate(date) else { return date }
        let moved = parsed.addingTimeInterval(Double(days) * 86_400)
        let parts = utc.dateComponents([.year, .month, .day], from: moved)
        return String(format: "%04d-%02d-%02d", parts.year ?? 0, parts.month ?? 0, parts.day ?? 0)
    }

    /// The Monday a weekend date moves to; nil for a working day or no date.
    nonisolated static func weekendMove(_ date: String) -> String? {
        guard date.count == 10, let parsed = Formats.parseDate(date) else { return nil }
        switch utc.component(.weekday, from: parsed) {
        case 7: return addDays(date, 2)
        case 1: return addDays(date, 1)
        default: return nil
        }
    }

    nonisolated static func nextWorkingDay(_ today: String) -> String {
        let next = addDays(today, 1)
        return weekendMove(next) ?? next
    }

    /// The bills that can go into a file.
    nonisolated static func payable(_ bills: [PayBillsPage.Bill]) -> [PayBillsPage.Bill] {
        bills.filter { $0.problems.isEmpty }
    }

    /// The bills that lack something first.
    nonisolated static func blocked(_ bills: [PayBillsPage.Bill]) -> [PayBillsPage.Bill] {
        bills.filter { !$0.problems.isEmpty }
    }

    /// The bills whose address can be read from their PDF.
    nonisolated static func readableAddresses(_ bills: [PayBillsPage.Bill]) -> [String] {
        bills
            .filter { bill in
                !bill.problems.isEmpty
                    && bill.problems.allSatisfy { $0.code == "no_address" }
                    && bill.documentId != nil
            }
            .map(\.id)
    }

    nonisolated static func tickedByDefault(_ bill: PayBillsPage.Bill, today: String) -> Bool {
        guard bill.problems.isEmpty, !bill.maybePaid, bill.lastFile == nil else { return false }
        if bill.overdue { return true }
        guard let due = bill.dueDate else { return false }
        return due <= addDays(today, dueSoonDays)
    }

    nonisolated static func initialSelection(
        _ bills: [PayBillsPage.Bill],
        preselected: [String],
        today: String
    ) -> Set<String> {
        if !preselected.isEmpty { return Set(preselected) }
        return Set(bills.filter { tickedByDefault($0, today: today) }.map(\.id))
    }

    /// One total per currency, in the order the currencies first appear.
    nonisolated static func totals(_ bills: [PayBillsPage.Bill]) -> [Sum] {
        var sums: [Sum] = []
        for bill in bills {
            let amount = bill.remaining ?? 0
            if let index = sums.firstIndex(where: { $0.currency == bill.currency }) {
                sums[index].amount += amount
            } else {
                sums.append(Sum(currency: bill.currency, amount: amount))
            }
        }
        return sums
    }

    /// The currencies the bank has to convert when paying from this account.
    nonisolated static func convertedCurrencies(_ bills: [PayBillsPage.Bill], accountCurrency: String) -> [String] {
        totals(bills).map(\.currency).filter { $0 != accountCurrency }
    }

    /// "2 bills, CHF 1.00, EUR 2.00" for the chosen bills.
    nonisolated static func summary(_ chosen: [PayBillsPage.Bill], money: (Int64, String) -> String) -> String {
        if chosen.isEmpty { return "No bill selected" }
        var parts: [String] = [chosen.count == 1 ? "1 bill" : "\(chosen.count) bills"]
        for sum in totals(chosen) { parts.append(money(sum.amount, sum.currency)) }
        return parts.joined(separator: ", ")
    }

    nonisolated static func payAgainText(_ filed: Int) -> String {
        filed == 1
            ? "1 of these bills is already in a payment file. If you uploaded it, it would be paid twice."
            : "\(filed) of these bills are already in a payment file. If you uploaded it, they would be paid twice."
    }

    /// What reading the addresses from the PDFs brought, in words.
    nonisolated static func filledText(_ answer: PayBillsFilled) -> String? {
        var lines: [String] = []
        if let filled = answer.filled, filled > 0 { lines.append(addresses(filled) + " added") }
        if let missing = answer.notFound, missing > 0 { lines.append(addresses(missing) + " could not be read") }
        return lines.isEmpty ? nil : lines.joined(separator: "\n")
    }

    private nonisolated static func addresses(_ count: Int) -> String {
        count == 1 ? "1 address" : "\(count) addresses"
    }

    /// The fields of the web's download: `date` only when all are paid on one date.
    nonisolated static func fileForm(
        accountId: String,
        chosen: [PayBillsPage.Bill],
        debtorName: String,
        when: String,
        date: String
    ) -> FormFields {
        var form = FormFields()
        form.set("accountId", accountId)
        for bill in chosen {
            form.add("billIds", bill.id)
            if bill.lastFile != nil { form.add("repeatBillIds", bill.id) }
        }
        form.set("debtorName", debtorName)
        form.set("when", when)
        form.set("date", when == "date" ? date : nil)
        return form
    }

    /// The server's file name, safe to use as one in the app's folder.
    nonisolated static func fileName(_ name: String?) -> String {
        let allowed = Set("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-")
        let base: String = (name ?? "").split(whereSeparator: { $0 == "/" || $0 == "\\" }).last.map(String.init) ?? ""
        let cleaned = String(base.map { allowed.contains($0) ? $0 : "-" })
        let trimmed = String(cleaned.drop(while: { $0 == "." }).suffix(100))
        return trimmed.isEmpty ? "kept-payments.xml" : trimmed
    }
}
