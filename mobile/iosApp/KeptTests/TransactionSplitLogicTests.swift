import Foundation
@testable import Kept
import XCTest

final class TransactionSplitLogicTests: XCTestCase {
    private func row(_ categoryId: String = "", _ amount: String = "", note: String = "") -> TransactionSplitRow {
        TransactionSplitRow(categoryId: categoryId, amount: amount, note: note)
    }

    private func check(_ rows: [TransactionSplitRow], amount: Int64 = -10_000) -> TransactionSplitCheck {
        TransactionSplitLogic.checkSplit(amount: amount, categoryId: "main", rows: rows, currency: "CHF")
    }

    private func category(_ id: String) -> AccountPage.Category {
        AccountPage.Category(id: id, name: id, parentId: nil, kind: "expense", color: nil, icon: nil)
    }

    func testBlankRows() {
        XCTAssertTrue(TransactionSplitLogic.isBlankRow(row("", "  ", note: " ")))
        XCTAssertFalse(TransactionSplitLogic.isBlankRow(row("", "", note: "x")))
        XCTAssertFalse(TransactionSplitLogic.isBlankRow(row("a")))
    }

    func testRestAndFilled() {
        let result = check([row("a", "12.50"), row(), row("b", "7,5")])
        XCTAssertEqual(result.rest, 8000)
        XCTAssertEqual(result.filled, 2)
        XCTAssertEqual(result.rows.count, 3)
        XCTAssertTrue(result.rows.allSatisfy { $0.isEmpty })
        XCTAssertTrue(TransactionSplitLogic.canSave(result, rowCount: 3))
    }

    func testRowErrors() {
        let result = check([row("", "1"), row("main", "1"), row("a", "0"), row("a", "x"), row("b", "1.005"), row("c", "-1")])
        XCTAssertEqual(result.rows[0].category, "Choose a category.")
        XCTAssertEqual(result.rows[1].category, "Choose another category.")
        XCTAssertEqual(result.rows[2].amount, "Enter an amount above zero.")
        XCTAssertEqual(result.rows[3].category, "Choose another category.")
        XCTAssertEqual(result.rows[3].amount, "Enter a valid amount, e.g. 12.50.")
        XCTAssertEqual(result.rows[4].amount, "Amount has too many decimal places or is too large.")
        XCTAssertEqual(result.rows[5].amount, "Enter an amount above zero.")
        XCTAssertFalse(TransactionSplitLogic.canSave(result, rowCount: 6))
    }

    func testPartsMustLeaveSomething() {
        XCTAssertEqual(check([row("a", "100")]).rest, 0)
        XCTAssertFalse(TransactionSplitLogic.canSave(check([row("a", "100")]), rowCount: 1))
        XCTAssertEqual(check([row("a", "101")], amount: 10_000).rest, -100)
    }

    func testNothingToSave() {
        let rows = [row()]
        let result = check(rows)
        XCTAssertFalse(TransactionSplitLogic.canSave(result, rowCount: 1))
        XCTAssertTrue(TransactionSplitLogic.shownErrors(result, rows: rows, index: 0, tried: false).isEmpty)
        let shown = TransactionSplitLogic.shownErrors(result, rows: rows, index: 0, tried: true)
        XCTAssertNotNil(shown.category)
        XCTAssertNotNil(shown.amount)
        // Without any row the split is removed.
        XCTAssertTrue(TransactionSplitLogic.canSave(check([]), rowCount: 0))
    }

    func testCategoriesForRow() {
        let all = [category("main"), category("a"), category("b")]
        let rows = [row("a"), row()]
        let first = TransactionSplitLogic.categoriesForRow(all, mainCategoryId: "main", rows: rows, index: 0)
        XCTAssertEqual(first.map(\.id), ["a", "b"])
        let second = TransactionSplitLogic.categoriesForRow(all, mainCategoryId: "main", rows: rows, index: 1)
        XCTAssertEqual(second.map(\.id), ["b"])
        XCTAssertTrue(TransactionSplitLogic.canAdd(all, mainCategoryId: "main", rows: rows))
        XCTAssertFalse(TransactionSplitLogic.canAdd(all, mainCategoryId: "main", rows: [row("a"), row("b")]))
        let many = Array(repeating: row(), count: TransactionSplitLogic.maxParts)
        XCTAssertFalse(TransactionSplitLogic.canAdd(all, mainCategoryId: "main", rows: many))
    }

    func testRestText() {
        XCTAssertEqual(TransactionSplitLogic.restText(1, money: "M", mainName: "Food"), "M stays in Food")
        XCTAssertEqual(TransactionSplitLogic.restText(1, money: "M", mainName: nil), "M stays without a category")
        XCTAssertEqual(TransactionSplitLogic.restText(0, money: "M", mainName: nil), "The parts use up the whole payment.")
        XCTAssertEqual(
            TransactionSplitLogic.restText(-1, money: "M", mainName: nil),
            "The parts add up to more than the payment."
        )
    }

    func testFormKeepsOneValuePerRow() {
        let form = TransactionSplitLogic.form(transactionId: "t", rows: [row("a", "1"), row("b", "2", note: "n")])
        XCTAssertEqual(
            form.fields.map { $0.name },
            ["transactionId", "partCategoryId", "partAmount", "partNote", "partCategoryId", "partAmount", "partNote"]
        )
        XCTAssertEqual(form.fields.map { $0.value }, ["t", "a", "1", "", "b", "2", "n"])
        XCTAssertEqual(TransactionSplitLogic.form(transactionId: "t", rows: []).fields.count, 1)
    }

    func testTexts() {
        XCTAssertEqual(TransactionSplitLogic.limitNote(String(repeating: "a", count: 101)).count, 100)
        XCTAssertNil(TransactionSplitLogic.listCategory(nil, parts: 0))
        XCTAssertEqual(TransactionSplitLogic.listCategory(nil, parts: 2), "Uncategorized")
        XCTAssertEqual(TransactionSplitLogic.listCategory("Food", parts: 2), "Food")
        XCTAssertEqual(TransactionReceiptLogic.countLabel(1), "1 receipt")
        XCTAssertEqual(TransactionReceiptLogic.countLabel(2), "2 receipts")
        XCTAssertEqual(TransactionReceiptLogic.previewName("a b/c.PDF", mimeType: "application/pdf"), "a_b_c.pdf")
        XCTAssertEqual(TransactionReceiptLogic.previewName("", mimeType: "image/jpeg"), "receipt.jpg")
    }
}
