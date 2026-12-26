import Foundation

/// One part in the split editor, as typed.
struct TransactionSplitRow: Identifiable, Equatable {
    var id = UUID()
    var categoryId = ""
    var amount = ""
    var note = ""
    var noteOpen = false
}

struct TransactionSplitRowErrors: Equatable {
    var category: String?
    var amount: String?

    var isEmpty: Bool { category == nil && amount == nil }
}

struct TransactionSplitCheck: Equatable {
    /// What stays under the payment's own category, without sign; 0 or less when the parts use it up.
    let rest: Int64
    /// Same order as the rows; a blank row has none.
    let rows: [TransactionSplitRowErrors]
    /// Rows the server would keep.
    let filled: Int
}

/// The rules of splitting a payment between categories, like the web's `split-editor.ts`.
enum TransactionSplitLogic {
    static let maxParts = 20
    static let maxNote = 100

    static func isBlankRow(_ row: TransactionSplitRow) -> Bool {
        return row.categoryId.isEmpty && trimmed(row.amount).isEmpty && trimmed(row.note).isEmpty
    }

    private static func trimmed(_ text: String) -> String {
        return text.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    /// The server checks the same again; this is only so that a message sits at its row.
    static func checkSplit(
        amount: Int64,
        categoryId: String?,
        rows: [TransactionSplitRow],
        currency: String
    ) -> TransactionSplitCheck {
        var rest = Int64(amount.magnitude)
        var filled = 0
        var used: Set<String> = [categoryId ?? ""]
        var errors: [TransactionSplitRowErrors] = []
        for row in rows {
            var out = TransactionSplitRowErrors()
            if !isBlankRow(row) {
                filled += 1
                if row.categoryId.isEmpty {
                    out.category = "Choose a category."
                } else if used.contains(row.categoryId) {
                    out.category = "Choose another category."
                }
                used.insert(row.categoryId)
                if let value = AccountsDecimal.parse(row.amount, decimals: Formats.exponent(currency)) {
                    if value > 0 {
                        rest -= value
                    } else {
                        out.amount = "Enter an amount above zero."
                    }
                } else if isNumber(row.amount) {
                    out.amount = "Amount has too many decimal places or is too large."
                } else {
                    out.amount = "Enter a valid amount, e.g. 12.50."
                }
            }
            errors.append(out)
        }
        return TransactionSplitCheck(rest: rest, rows: errors, filled: filled)
    }

    /// Whether the text reads as a number at all, however many digits it has.
    private static func isNumber(_ input: String) -> Bool {
        var text = input.filter { !$0.isWhitespace && $0 != "'" && $0 != "\u{2019}" }
        if text.hasPrefix("-") || text.hasPrefix("+") { text.removeFirst() }
        let parts = text.split(omittingEmptySubsequences: false, whereSeparator: { $0 == "." || $0 == "," })
        return parts.count <= 2 && parts.allSatisfy { part in
            !part.isEmpty && part.allSatisfy { $0.isASCII && $0.isNumber }
        }
    }

    /// What a row shows; before the first try to save nothing. A blank row only has errors when there is
    /// nothing else to save.
    static func shownErrors(
        _ check: TransactionSplitCheck,
        rows: [TransactionSplitRow],
        index: Int,
        tried: Bool
    ) -> TransactionSplitRowErrors {
        guard tried, rows.indices.contains(index), check.rows.indices.contains(index) else {
            return TransactionSplitRowErrors()
        }
        if check.filled == 0 && isBlankRow(rows[index]) {
            return TransactionSplitRowErrors(category: "Choose a category.", amount: "Enter an amount above zero.")
        }
        return check.rows[index]
    }

    /// No rows at all is fine: it removes the split.
    static func canSave(_ check: TransactionSplitCheck, rowCount: Int) -> Bool {
        if rowCount > 0 && check.filled == 0 { return false }
        return check.rows.allSatisfy { $0.isEmpty } && check.rest > 0
    }

    /// Categories a row can still take; its own choice stays listed.
    static func categoriesForRow(
        _ categories: [AccountPage.Category],
        mainCategoryId: String?,
        rows: [TransactionSplitRow],
        index: Int
    ) -> [AccountPage.Category] {
        var taken = Set(rows.map { $0.categoryId })
        if let mainCategoryId { taken.insert(mainCategoryId) }
        let own: String? = rows.indices.contains(index) ? rows[index].categoryId : nil
        return categories.filter { $0.id == own || !taken.contains($0.id) }
    }

    static func canAdd(
        _ categories: [AccountPage.Category],
        mainCategoryId: String?,
        rows: [TransactionSplitRow]
    ) -> Bool {
        if rows.count >= maxParts { return false }
        let taken = Set(rows.map { $0.categoryId })
        return categories.contains { $0.id != mainCategoryId && !taken.contains($0.id) }
    }

    /// Whether a split is offered. Never for a transfer between own accounts, and not by a server that
    /// does not know splits.
    static func offered(_ transaction: AccountPage.Tx, page: AccountPage) -> Bool {
        guard transaction.splits != nil, transaction.transfer == nil, transaction.source != "mirror" else { return false }
        if page.ownTransferIds?.contains(transaction.id) == true { return false }
        return page.categories.contains { $0.id != transaction.categoryId }
    }

    /// What stays in the payment's own category, signed like the payment.
    static func savedRest(_ amount: Int64, parts: [AccountPage.Split]) -> Int64 {
        return parts.reduce(amount) { $0 - $1.amount }
    }

    /// The rows the editor opens with: the saved parts, or one empty row.
    static func rows(of parts: [AccountPage.Split], currency: String) -> [TransactionSplitRow] {
        if parts.isEmpty { return [TransactionSplitRow()] }
        return parts.map { part in
            let note = part.note ?? ""
            return TransactionSplitRow(
                categoryId: part.categoryId ?? "",
                amount: Formats.amountInput(Int64(part.amount.magnitude), currency),
                note: note,
                noteOpen: !note.isEmpty
            )
        }
    }

    /// `money` is the formatted rest.
    static func restText(_ rest: Int64, money: String, mainName: String?) -> String {
        if rest < 0 { return "The parts add up to more than the payment." }
        if rest == 0 { return "The parts use up the whole payment." }
        if let mainName { return "\(money) stays in \(mainName)" }
        return "\(money) stays without a category"
    }

    /// The form of "setSplits": one value of each field per row, in row order.
    static func form(transactionId: String, rows: [TransactionSplitRow]) -> FormFields {
        var form = FormFields()
        form.set("transactionId", transactionId)
        for row in rows {
            form.add("partCategoryId", row.categoryId)
            form.add("partAmount", row.amount)
            form.add("partNote", row.note)
        }
        return form
    }

    /// The note cut to what the server takes.
    static func limitNote(_ note: String) -> String {
        var result = note
        while result.utf16.count > maxNote { result.removeLast() }
        return result
    }

    /// The category a list row names; a split payment without one still needs a name before its "+2".
    static func listCategory(_ name: String?, parts: Int) -> String? {
        if let name, !name.isEmpty { return name }
        return parts > 0 ? "Uncategorized" : nil
    }
}
