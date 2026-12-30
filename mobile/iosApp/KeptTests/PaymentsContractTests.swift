import Foundation
@testable import Kept
import XCTest

final class PaymentsContractTests: XCTestCase {
    func testPayments() throws {
        let page = try ContractTests.decode(PaymentsPage.self, "payments")
        XCTAssertFalse(page.transactions.items.isEmpty)
        XCTAssertGreaterThan(page.transactions.total, page.transactions.items.count)
        XCTAssertGreaterThan(page.transactions.pageCount, 1)
        XCTAssertEqual(page.transactions.page, 1)
        XCTAssertTrue(page.transactions.items.contains { $0.counterpartyName == nil })
        XCTAssertTrue(page.transactions.items.contains { $0.categoryName == nil })
        XCTAssertTrue(page.transactions.items.contains { $0.categoryName != nil })
        XCTAssertTrue(page.transactions.items.contains { $0.transfer != nil })
        XCTAssertGreaterThan(page.totals.count, 1)
        XCTAssertTrue(page.totals.allSatisfy { $0.inflow >= 0 && $0.outflow <= 0 })
        XCTAssertTrue(page.upcoming.contains { $0.source == "bill" && $0.ref != nil })
        XCTAssertTrue(page.upcoming.contains { $0.source == "planned" })
        XCTAssertTrue(page.upcoming.contains { $0.accountName == nil })
        XCTAssertEqual(page.upcomingDays, 90)
        XCTAssertFalse(page.accounts.isEmpty)
        XCTAssertFalse(page.categories.isEmpty)
        XCTAssertFalse(page.filters.isActive)
        XCTAssertEqual(page.filters.direction, "all")
        XCTAssertEqual(page.filters.currency, "")
        XCTAssertEqual(page.filters.direct, false)
        XCTAssertEqual(page.filters.atLeast, "")
        XCTAssertEqual(page.filters.atMost, "")
        XCTAssertTrue(page.totals.contains { ($0.transfers?.count ?? 0) > 0 })
        XCTAssertEqual(page.filters.transfers, true)
        XCTAssertTrue(PaymentsLogic.chips(page, formats: Formats()).isEmpty)
        XCTAssertTrue(page.filterErrors.isEmpty)
        XCTAssertEqual(page.sort.key, "date")
        XCTAssertEqual(page.sort.order, "desc")
    }

    func testSplitsAndReceipts() throws {
        let items = try ContractTests.decode(PaymentsPage.self, "payments").transactions.items
        XCTAssertTrue(items.allSatisfy { $0.splits != nil && $0.receipts != nil })
        let split = try XCTUnwrap(items.first { !($0.splits ?? []).isEmpty })
        XCTAssertEqual(split.receipts, 1)
        XCTAssertNotNil(split.splits?.first?.categoryName)
    }

    func testLogic() throws {
        let page = try ContractTests.decode(PaymentsPage.self, "payments")
        let named = try XCTUnwrap(page.transactions.items.first { $0.counterpartyName != nil })
        XCTAssertEqual(PaymentsLogic.title(named), named.counterpartyName)
        let unnamed = try XCTUnwrap(page.transactions.items.first { $0.counterpartyName == nil })
        XCTAssertEqual(PaymentsLogic.title(unnamed), unnamed.description ?? "No description")
        XCTAssertNil(PaymentsLogic.subtitle(unnamed))
        XCTAssertEqual(PaymentsLogic.countText(1), "1 payment")
        XCTAssertEqual(PaymentsLogic.countText(71), "71 payments")
        XCTAssertEqual(PaymentsLogic.sourceLabel("bill"), "Bill")
        XCTAssertEqual(PaymentsLogic.categoryQuery("uncategorized"), ["category": "", "uncategorized": "true"])
        XCTAssertEqual(PaymentsLogic.categoryQuery("abc"), ["category": "abc", "uncategorized": ""])
        XCTAssertEqual(PaymentsLogic.categorySelection(page.filters), "")
        XCTAssertEqual(PaymentsLogic.accountQuery(selected: ["b", "a"], order: ["a", "b", "c"]), "a,b")
        XCTAssertEqual(PaymentsLogic.accountQuery(selected: [], order: ["a", "b"]), "")
        XCTAssertEqual(PaymentsLogic.accountQuery(selected: ["x"], order: ["a"]), "")
        XCTAssertEqual(PaymentsLogic.clearChanges["q"], "")
        XCTAssertEqual(PaymentsLogic.clearChanges["account"], "")
        XCTAssertNil(PaymentsLogic.clearChanges["sort"])
    }

    func testRowsAreGroupedByDayOnlyWhenSortedByDate() throws {
        let items = try ContractTests.decode(PaymentsPage.self, "payments").transactions.items
        let days = PaymentsLogic.groups(items, byDay: true)
        XCTAssertEqual(Set(days.map(\.id)).count, days.count)
        XCTAssertEqual(days.flatMap(\.items).map(\.id), items.map(\.id))
        XCTAssertEqual(PaymentsLogic.groups(items, byDay: false).count, 1)
        XCTAssertTrue(PaymentsLogic.groups([], byDay: false).isEmpty)
    }

    func testNextPartGoesBelow() throws {
        let page = try ContractTests.decode(PaymentsPage.self, "payments")
        XCTAssertEqual(page.part, 1)
        XCTAssertGreaterThan(page.partCount, 1)
        // A payment that moved to the next part meanwhile is not shown twice.
        XCTAssertEqual(page.appending(page).transactions.items.count, page.transactions.items.count)
    }

    func testLinkQuery() throws {
        let category: [String: String] = [
            "category": "c1", "currency": "CHF", "direct": "true", "transfers": "false",
            "from": "2026-01-01", "to": "2026-01-31",
        ]
        XCTAssertEqual(
            PaymentsLogic.linkQuery(categoryId: "c1", currency: "CHF", from: "2026-01-01", to: "2026-01-31", direct: true),
            category
        )
        let uncategorized: [String: String] = [
            "uncategorized": "true", "direction": "out", "from": "2026-01-01", "to": "2026-12-31",
        ]
        XCTAssertEqual(
            PaymentsLogic.linkQuery(categoryId: nil, currency: nil, from: "2026-01-01", to: "2026-12-31", direction: "out"),
            uncategorized
        )
        let february = try XCTUnwrap(PaymentsLogic.monthRange("2028-02"))
        XCTAssertEqual(february.from, "2028-02-01")
        XCTAssertEqual(february.to, "2028-02-29")
        XCTAssertEqual(PaymentsLogic.monthRange("2026-04")?.to, "2026-04-30")
        XCTAssertNil(PaymentsLogic.monthRange("2026-13"))
        XCTAssertNil(PaymentsLogic.monthRange(""))
    }

    func testLinkFilters() throws {
        let linked = try filters(#","currency":"CHF","direct":true,"transfers":false"#)
        XCTAssertTrue(linked.isActive)
        var page = try ContractTests.decode(PaymentsPage.self, "payments")
        page.filters = linked
        let chips = PaymentsLogic.chips(page, formats: Formats())
        XCTAssertEqual(chips.map(\.label), ["Without subcategories", "CHF", "Without own transfers"])
        let changes: [[String: String]] = [["direct": ""], ["currency": ""], ["transfers": ""]]
        XCTAssertEqual(chips.map(\.changes), changes)
        XCTAssertEqual(PaymentsLogic.transfersNote(linked), "Transfers between your own accounts are left out.")
        for key in ["currency", "direct", "transfers"] {
            XCTAssertEqual(PaymentsLogic.clearChanges[key], "")
        }

        let older = try filters("")
        XCTAssertFalse(older.isActive)
        page.filters = older
        XCTAssertTrue(PaymentsLogic.chips(page, formats: Formats()).isEmpty)
        XCTAssertEqual(PaymentsLogic.transfersNote(older), "Transfers between your accounts count on both sides.")

        XCTAssertNil(PaymentsLogic.categoryQuery("abc", previous: "abc")["direct"])
        XCTAssertEqual(PaymentsLogic.categoryQuery("def", previous: "abc")["direct"], "")
    }

    private func filters(_ extra: String) throws -> PaymentsPage.Filters {
        let json = #"{"account":[],"category":"","uncategorized":false,"from":"","to":"","q":"","min":"","max":"","#
            + #""direction":"all""# + extra + "}"
        return try JSONDecoder().decode(PaymentsPage.Filters.self, from: Data(json.utf8))
    }

    func testCategorize() throws {
        let form = PaymentsLogic.categorizeForm(ids: ["t1", "t2"], categoryId: "c1")
        XCTAssertEqual(form.fields.filter { $0.name == "transactionId" }.map(\.value), ["t1", "t2"])
        XCTAssertEqual(form.fields.first { $0.name == "categoryId" }?.value, "c1")
        let cleared = PaymentsLogic.categorizeForm(ids: ["t1"], categoryId: nil)
        XCTAssertEqual(cleared.fields.first { $0.name == "categoryId" }?.value, "")
        let answer = try JSONDecoder().decode(
            PaymentsCategorized.self,
            from: Data(#"{"success":true,"action":"categorize","categorized":2}"#.utf8)
        )
        XCTAssertEqual(PaymentsLogic.categorizedText(answer.categorized, cleared: false), "2 payments categorized")
        XCTAssertEqual(PaymentsLogic.categorizedText(1, cleared: true), "1 payment left without a category")
    }

    func testDatePresets() throws {
        let february = try XCTUnwrap(PaymentsDatePreset.thisMonth.range(today: "2028-02-10"))
        XCTAssertEqual([february.from, february.to], ["2028-02-01", "2028-02-29"])
        let december = try XCTUnwrap(PaymentsDatePreset.lastMonth.range(today: "2026-01-31"))
        XCTAssertEqual([december.from, december.to], ["2025-12-01", "2025-12-31"])
        let year = try XCTUnwrap(PaymentsDatePreset.thisYear.range(today: "2026-06-15"))
        XCTAssertEqual([year.from, year.to], ["2026-01-01", "2026-12-31"])
        XCTAssertNil(PaymentsDatePreset.thisMonth.range(today: ""))
    }

    func testTotalsLeaveOwnTransfersOut() throws {
        let json = #"{"currency":"CHF","count":5,"inflow":1000,"outflow":-900,"#
            + #""transfers":{"count":2,"inflow":300,"outflow":-300}}"#
        let total = try JSONDecoder().decode(PaymentsPage.Total.self, from: Data(json.utf8))
        let figures = PaymentsLogic.shownFigures(total)
        XCTAssertEqual(figures.inflow, 700)
        XCTAssertEqual(figures.outflow, -600)
        XCTAssertEqual(
            PaymentsLogic.totalsNote([total], filters: try filters("")),
            "Transfers between your own accounts are left out (2)."
        )
        let olderJson = #"{"currency":"CHF","count":1,"inflow":5,"outflow":0}"#
        let older = try JSONDecoder().decode(PaymentsPage.Total.self, from: Data(olderJson.utf8))
        XCTAssertEqual(PaymentsLogic.shownFigures(older).inflow, 5)
        XCTAssertNotNil(PaymentsLogic.totalsNote([older], filters: try filters("")))
    }

    func testPlainAmounts() throws {
        let plain = try filters(#","atLeast":"50","atMost":"9""#)
        XCTAssertTrue(plain.isActive)
        XCTAssertNil(try filters("").atLeast)
        XCTAssertEqual(PaymentsLogic.clearChanges["atLeast"], "")
        XCTAssertEqual(PaymentsLogic.orderChanges("date:desc"), ["sort": "", "order": ""])
        XCTAssertEqual(PaymentsLogic.orderChanges("amount:asc"), ["sort": "amount", "order": "asc"])
    }

    func testNewPayment() throws {
        var draft = PaymentDraft(amount: "12.50", bookingDate: "2026-03-01")
        XCTAssertEqual(draft.signedAmount, "-12.50")
        XCTAssertEqual(draft.form.fields.first { $0.name == "bookingDate" }?.value, "2026-03-01")
        XCTAssertNil(draft.form.fields.first { $0.name == "categoryId" })
        draft.outgoing = false
        draft.categoryId = "c1"
        XCTAssertEqual(draft.signedAmount, "12.50")
        XCTAssertEqual(draft.form.fields.first { $0.name == "categoryId" }?.value, "c1")

        let accounts = try ContractTests.decode(PaymentsPage.self, "payments").accounts
        let offered = PaymentsLogic.paymentAccounts(accounts)
        let last = try XCTUnwrap(offered.last).id
        XCTAssertEqual(PaymentsLogic.defaultAccountId(accounts, last: last), last)
        XCTAssertEqual(PaymentsLogic.defaultAccountId(accounts, last: "gone"), offered.first?.id)
        XCTAssertEqual(PaymentsLogic.defaultAccountId([], last: last), "")
        for account in accounts {
            XCTAssertTrue(PaymentsLogic.paymentAccounts(accounts, keep: account.id).contains { $0.id == account.id })
        }
    }

    func testAWaitingPaymentFillsTheFormItCameFrom() {
        var draft = PaymentDraft(amount: "12.50", bookingDate: "2026-03-01", valueDate: "2026-03-02")
        draft.counterpartyName = "Example Shop"
        draft.counterpartyIban = "an IBAN"
        draft.description = "Lunch"
        draft.reference = "R1"
        draft.note = "n"
        draft.categoryId = "c1"
        var income = draft
        income.outgoing = false
        income.categoryId = ""

        for entered in [draft, income, PaymentDraft()] {
            let kept = Dictionary(uniqueKeysWithValues: entered.form.fields.map { ($0.name, $0.value) })
            let again = PaymentDraft(fields: kept)
            XCTAssertEqual(again.outgoing, entered.outgoing)
            XCTAssertEqual(again.amount, entered.amount)
            XCTAssertEqual(again.form.fields.map(\.name), entered.form.fields.map(\.name))
            XCTAssertEqual(again.form.fields.map(\.value), entered.form.fields.map(\.value))
        }
    }

    @MainActor
    func testCountsTheWaitingPaymentsThatNeedTheUser() {
        func payment(_ id: String, problem: String?) -> WaitingPayment {
            WaitingPayment(
                id: id,
                accountId: "a1",
                accountName: "Checking",
                currency: "CHF",
                fields: [:],
                title: "Example Shop",
                date: "2026-03-01",
                minor: -1250,
                paid: nil,
                problem: problem
            )
        }
        let waiting = WaitingPayments()
        waiting.update([payment("1", problem: nil), payment("2", problem: "The account is archived.")], sent: 3)
        XCTAssertEqual(waiting.problems, 1)
        XCTAssertEqual(waiting.sent, 3)
    }
}
