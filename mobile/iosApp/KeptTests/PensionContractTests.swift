import Foundation
@testable import Kept
import XCTest

final class PensionContractTests: XCTestCase {
    private let hidden = Formats(localeTag: "en-GB", hideAmounts: true)

    private let early = PensionPage.Phase(
        fromAge: 63, from: "2044-06", ahv: 0, pensionFund: 59_331, lumpSum: 15_525, pillar3a: 33_563,
        total: 108_419, low: 100_630, high: 117_321
    )

    private let late = PensionPage.Phase(
        fromAge: 65, from: "2046-06", ahv: 270_833, pensionFund: 59_331, lumpSum: 15_525, pillar3a: 33_563,
        total: 379_252, low: 371_463, high: 388_154
    )

    private let funds = [
        PensionPage.AccountRef(id: "a", name: "Example Pension Fund", archived: false),
        PensionPage.AccountRef(id: "b", name: "Example Vested Benefits", archived: false),
    ]

    private func sampleCertificate() -> PensionPage.Certificate {
        PensionPage.Certificate(
            id: "c", accountId: "a", accountName: "Example Pension Fund", asOf: "2026-01-01", savings: 4_000_000,
            projected: 20_000_000, interestBps: 125, yearlyPension: nil, maxBuyIn: nil, homeWithdrawal: nil, early: [],
            problem: nil
        )
    }

    private func changedPage(_ change: (inout [String: Any]) throws -> Void) throws -> PensionPage {
        let fixture = try ContractTests.fixture("pension")
        var object = try XCTUnwrap(JSONSerialization.jsonObject(with: fixture) as? [String: Any])
        try change(&object)
        let data = try JSONSerialization.data(withJSONObject: object)
        return try JSONDecoder().decode(PensionPage.self, from: data)
    }

    private func value(_ form: FormFields, _ name: String) -> String? {
        form.fields.first { $0.name == name }?.value
    }

    private func values(_ form: FormFields, _ name: String) -> [String] {
        form.fields.filter { $0.name == name }.map { $0.value }
    }

    func testPension() throws {
        let page = try ContractTests.decode(PensionPage.self, "pension")
        XCTAssertTrue(page.missing.isEmpty)
        XCTAssertEqual(page.profile.ahvSource, "estimate")
        XCTAssertNotNil(page.profile.ahvIncome)
        XCTAssertNil(page.profile.ahvMonthly)
        XCTAssertNil(page.profile.monthlySpending)
        XCTAssertEqual(page.spending?.own, false)
        XCTAssertNotNil(page.ahv)
        XCTAssertGreaterThan(page.ages.count, 1)
        XCTAssertNotNil(page.scenario.maxBuyIn)
        XCTAssertEqual(PensionLogic.currentCertificates(page).count, 1)
        XCTAssertTrue(PensionLogic.earlierCertificates(page).isEmpty)
        XCTAssertEqual(page.uncounted?.map { $0.reason }, ["no_certificate"])
        XCTAssertGreaterThan(page.pillar3a.yearly, 0)
        XCTAssertFalse(PensionLogic.hasProblem(page))
        let certificate = try XCTUnwrap(page.certificates.first)
        XCTAssertFalse(certificate.early.isEmpty)
        XCTAssertNotNil(certificate.yearlyPension)
        XCTAssertNil(certificate.problem)
        let projection = try XCTUnwrap(page.projection)
        XCTAssertNotNil(projection.conversionBps)
        XCTAssertFalse(projection.warnings.isEmpty)
        XCTAssertEqual(PensionLogic.warningTexts(projection.warnings).count, projection.warnings.count)
        XCTAssertNotNil(PensionLogic.result(page))
        XCTAssertTrue(PensionLogic.showsWhatIf(page))
        XCTAssertFalse(PensionLogic.isEmpty(page))
        XCTAssertFalse(PensionLogic.reached(page))
        XCTAssertFalse(projection.phases.isEmpty)
        for phase in projection.phases {
            let sum = PensionLogic.parts(phase).reduce(Int64(0)) { $0 + $1.amount }
            XCTAssertEqual(sum, PensionLogic.roundToTen(phase.total))
        }
    }

    func testEmptyPension() throws {
        let page = try ContractTests.decode(PensionPage.self, "pension.empty")
        XCTAssertTrue(PensionLogic.isEmpty(page))
        XCTAssertNil(page.spending)
        XCTAssertNil(page.ahv)
        XCTAssertNil(page.projection)
        XCTAssertNil(page.scenario.maxBuyIn)
        XCTAssertEqual(PensionLogic.todos(page.missing), [.certificate, .birthMonth, .ahv])
        XCTAssertFalse(PensionLogic.reached(page))
        XCTAssertNil(PensionLogic.result(page))
        XCTAssertFalse(PensionLogic.showsWhatIf(page))
        XCTAssertEqual(page.uncounted?.isEmpty, true)
        let values = PensionLogic.profileValues(page, formats: hidden)
        XCTAssertEqual(values.map { $0.label }, ["Birth month", "Canton", "AHV pension at 65", "Monthly spending"])
        XCTAssertTrue(values.allSatisfy { $0.value == "Not filled in" })
        XCTAssertFalse(PensionLogic.showsTax(page))
    }

    func testUnknownCodes() throws {
        var object = try XCTUnwrap(JSONSerialization.jsonObject(with: ContractTests.fixture("pension")) as? [String: Any])
        object["missing"] = ["certificate", "something_new"]
        var projection = try XCTUnwrap(object["projection"] as? [String: Any])
        projection["warnings"] = ["something_new", "ahv_until_65"]
        object["projection"] = projection
        var certificates = try XCTUnwrap(object["certificates"] as? [[String: Any]])
        certificates[0]["problem"] = "something_new"
        object["certificates"] = certificates
        let data = try JSONSerialization.data(withJSONObject: object)
        let page = try JSONDecoder().decode(PensionPage.self, from: data)
        XCTAssertEqual(PensionLogic.todos(page.missing), [.certificate])
        XCTAssertEqual(PensionLogic.warningTexts(page.projection?.warnings ?? []).count, 1)
        XCTAssertNil(PensionLogic.problemText(page.certificates.first?.problem))
        XCTAssertNotNil(PensionLogic.problemText("early_too_high"))
    }

    func testPageWithoutUncounted() throws {
        let page = try changedPage { object in object["uncounted"] = nil }
        XCTAssertNil(page.uncounted)
        XCTAssertFalse(page.certificates.isEmpty)
    }

    func testCertificateWithProblem() throws {
        let page = try changedPage { object in
            var certificates = try XCTUnwrap(object["certificates"] as? [[String: Any]])
            certificates[0]["problem"] = "early_too_high"
            object["certificates"] = certificates
        }
        XCTAssertTrue(PensionLogic.hasProblem(page))
        XCTAssertEqual(
            PensionLogic.problemText(page.certificates.first?.problem),
            "The savings and the pension cannot be higher at an earlier age than at a later one."
        )
    }

    func testRoundingAndParts() {
        XCTAssertEqual(PensionLogic.roundToTen(499), 0)
        XCTAssertEqual(PensionLogic.roundToTen(500), 1_000)
        XCTAssertEqual(PensionLogic.roundToTen(379_252), 379_000)
        XCTAssertEqual(PensionLogic.rounded(5_030_196, to: 10_000), 5_030_000)

        let all = PensionLogic.parts(late)
        XCTAssertEqual(all.map { $0.source }, [.ahv, .pensionFund, .lumpSum, .pillar3a])
        XCTAssertEqual(all.map { $0.amount }, [271_000, 59_000, 15_000, 34_000])
        let withoutAhv = PensionLogic.parts(early)
        XCTAssertEqual(withoutAhv.map { $0.source }, [.pensionFund, .lumpSum, .pillar3a])
        XCTAssertEqual(withoutAhv.map { $0.amount }, [59_000, 15_000, 34_000])
    }

    func testRangeBarAndGap() throws {
        let spread = try XCTUnwrap(PensionLogic.range(late))
        XCTAssertEqual(spread.low, 371_000)
        XCTAssertEqual(spread.high, 388_000)

        let parts = PensionLogic.parts(late)
        let short = PensionLogic.bar(parts, spending: 480_000)
        XCTAssertEqual(short.marker ?? 0, 1, accuracy: 0.0001)
        XCTAssertEqual(short.segments.first?.fraction ?? 0, 271.0 / 480.0, accuracy: 0.0001)
        let covered = PensionLogic.bar(parts, spending: 189_500)
        XCTAssertEqual(covered.marker ?? 0, 0.5, accuracy: 0.0001)
        let filled = covered.segments.reduce(0.0) { $0 + $1.fraction }
        XCTAssertEqual(filled, 1, accuracy: 0.0001)
        XCTAssertNil(PensionLogic.bar(parts, spending: nil).marker)
        XCTAssertTrue(PensionLogic.bar([], spending: nil).segments.isEmpty)

        XCTAssertEqual(PensionLogic.gap(income: 379_252, spending: 133_274), PensionGap(kind: .less, amount: 246_000))
        XCTAssertEqual(PensionLogic.gap(income: 100_000, spending: 100_400), PensionGap(kind: .same, amount: 0))
        XCTAssertEqual(PensionLogic.gap(income: 100_000, spending: 200_000), PensionGap(kind: .more, amount: 100_000))
    }

    func testSentences() {
        XCTAssertEqual(PensionLogic.headline(late, formats: hidden), "From 65: about CHF ••• a month")
        XCTAssertEqual(
            PensionLogic.beforeTax([early, late], formats: hidden),
            "Before tax. From 65: CHF ••• to CHF •••, depending on the interest your fund pays."
        )
        XCTAssertNil(PensionLogic.lumpSumSentence(0, formats: hidden))
        XCTAssertEqual(PensionLogic.sourcesTitle([late]), "A month, by source:")
        XCTAssertEqual(PensionLogic.sourcesTitle([early, late]), "From 65, by source:")
        XCTAssertEqual(
            PensionLogic.barLabel(PensionLogic.parts(early), title: "A month, by source:", formats: hidden),
            "A month, by source: Pension fund CHF •••, Lump sum CHF •••, Pillar 3a CHF •••"
        )
    }

    func testSpendingSentences() {
        let average = PensionPage.Spending(monthly: 133_274, own: false)
        XCTAssertEqual(PensionLogic.spent(average), 133_000)
        XCTAssertEqual(
            PensionLogic.spendingSentence(average, phases: [late], formats: hidden),
            "You spend about CHF ••• a month. About CHF ••• is left over."
        )
        let own = PensionPage.Spending(monthly: 200_000, own: true)
        XCTAssertEqual(PensionLogic.spent(own), 200_000)
        XCTAssertEqual(
            PensionLogic.spendingSentence(own, phases: [early, late], formats: hidden),
            "You expect to spend CHF ••• a month.\nFrom 63 about CHF ••• is missing.\nFrom 65 about CHF ••• is left over."
        )
        let same = PensionPage.Spending(monthly: 379_123, own: true)
        XCTAssertEqual(
            PensionLogic.spendingSentence(same, phases: [late], formats: hidden),
            "You expect to spend CHF ••• a month. That is about the same."
        )
        XCTAssertTrue(
            PensionLogic.spendingSentence(same, phases: [early, late], formats: hidden)
                .hasSuffix("From 65 it is about the same.")
        )
    }

    func testRoundedFiguresHaveNoDecimals() {
        let text = Formats(localeTag: "en-GB").money(520_000, "CHF", whole: true)
        XCTAssertTrue(text.contains("5,200"))
        XCTAssertFalse(text.contains("."))
    }

    func testHiddenAmounts() throws {
        let page = try ContractTests.decode(PensionPage.self, "pension")
        let certificate = try XCTUnwrap(page.certificates.first)
        let rows = PensionLogic.certificateValues(certificate, formats: hidden)
        for item in rows where item.label != "Projection interest" {
            XCTAssertTrue(item.value.contains("•••"), item.label)
        }
        let profile = PensionLogic.profileValues(page, formats: hidden)
        XCTAssertEqual(profile.map { $0.label }, ["Birth month", "Canton", "AHV pension at 65", "Monthly spending"])
        XCTAssertEqual(profile.last?.value, "CHF •••")
        XCTAssertEqual(profile.last?.detail, "Your average of up to 12 months")
        XCTAssertEqual(PensionLogic.buyInHint(3_000_000, capped: false, formats: hidden), "Up to CHF •••")
        XCTAssertNil(PensionLogic.spendingPlaceholder(page.spending, formats: hidden))
        XCTAssertNotNil(PensionLogic.spendingPlaceholder(page.spending, formats: Formats()))
    }

    func testChoiceAndQuery() throws {
        let page = try ContractTests.decode(PensionPage.self, "pension")
        let untouched = PensionLogic.choice(PensionPick(), ages: page.ages, scenario: page.scenario)
        XCTAssertEqual(untouched, PensionChoice(age: 63, lumpBps: 2_500, buyIn: "5000.00"))
        XCTAssertTrue(PensionLogic.isChanged(untouched))
        let unknownAge = PensionLogic.choice(PensionPick(age: 50), ages: page.ages, scenario: page.scenario)
        XCTAssertEqual(unknownAge.age, page.scenario.age)
        let reset = PensionLogic.choice(PensionLogic.resetPick, ages: page.ages, scenario: page.scenario)
        XCTAssertFalse(PensionLogic.isChanged(reset))

        let none: [String: String] = [:]
        XCTAssertEqual(PensionLogic.query(PensionPick(), maxBuyIn: 3_000_000), none)
        XCTAssertEqual(PensionLogic.query(PensionLogic.resetPick, maxBuyIn: 3_000_000), none)
        let picked = PensionPick(age: 63, lumpBps: 2_500, buyIn: "5'000")
        XCTAssertEqual(
            PensionLogic.query(picked, maxBuyIn: 3_000_000),
            ["age": "63", "lump": "25", "buyIn": "5000.00"]
        )
        XCTAssertEqual(PensionLogic.query(PensionPick(buyIn: "99999"), maxBuyIn: 3_000_000), ["buyIn": "30000.00"])
        XCTAssertEqual(PensionLogic.query(PensionPick(buyIn: "abc"), maxBuyIn: 3_000_000), none)
    }

    func testBuyInAndOptions() {
        XCTAssertEqual(PensionLogic.buyIn("", limit: 100), PensionBuyIn())
        XCTAssertEqual(PensionLogic.buyIn("5", limit: nil), PensionBuyIn())
        XCTAssertEqual(PensionLogic.buyIn("0.5", limit: 100), PensionBuyIn(value: 50))
        XCTAssertEqual(PensionLogic.buyIn("2", limit: 100), PensionBuyIn(value: 100, capped: true))
        XCTAssertEqual(PensionLogic.buyIn("-1", limit: 100).error, "The amount must not be negative.")
        XCTAssertEqual(PensionLogic.buyIn("x", limit: 100).error, "Enter a valid amount, e.g. 5000.")
        XCTAssertEqual(PensionLogic.lumpOptions(0), [0, 2_500, 5_000, 7_500, 10_000])
        XCTAssertEqual(PensionLogic.lumpOptions(3_333), [0, 2_500, 3_333, 5_000, 7_500, 10_000])
        XCTAssertEqual(PensionLogic.lumpLabel(0), "Nothing")
        XCTAssertEqual(PensionLogic.lumpLabel(2_500), "25%")
    }

    func testAssumptions() throws {
        let page = try ContractTests.decode(PensionPage.self, "pension")
        let current = PensionLogic.currentCertificates(page)
        let lines = PensionLogic.assumptions(
            current, uncounted: [], conversionBps: 680, pillar3aYearly: 0, ahv: true, formats: hidden
        )
        XCTAssertEqual(lines.count, 5)
        XCTAssertEqual(
            lines.filter { $0.hasPrefix("Conversion rate") },
            ["Conversion rate 6.8%. Your fund can change it; 0.2 points less is about 3% less pension."]
        )
        let bare = PensionLogic.assumptions(
            [], uncounted: [], conversionBps: nil, pillar3aYearly: 0, ahv: false, formats: hidden
        )
        XCTAssertEqual(bare.count, 2)
        XCTAssertEqual(PensionLogic.earlierTitle(count: 1, hasCurrent: true), "1 earlier certificate")
        XCTAssertEqual(PensionLogic.earlierTitle(count: 2, hasCurrent: false), "2 certificates")
    }

    func testNotCountedLines() {
        let uncounted = [
            PensionPage.Uncounted(accountId: "a", name: "Example A", reason: "no_certificate"),
            PensionPage.Uncounted(accountId: "b", name: "Example B", reason: "empty"),
            PensionPage.Uncounted(accountId: "c", name: "Example C", reason: "no_certificate"),
            PensionPage.Uncounted(accountId: "d", name: "Example D", reason: "something_new"),
        ]
        let lines = PensionLogic.assumptions(
            [sampleCertificate()], uncounted: uncounted, conversionBps: nil, pillar3aYearly: 0, ahv: false, formats: hidden
        )
        XCTAssertEqual(lines.count, 5)
        XCTAssertEqual(
            Array(lines.dropFirst().prefix(2)),
            [
                "Not counted, because there is no certificate: Example A, Example C.",
                "Not counted, because the balance is zero: Example B.",
            ]
        )
        let without = PensionLogic.assumptions(
            [], uncounted: uncounted, conversionBps: nil, pillar3aYearly: 0, ahv: false, formats: hidden
        )
        XCTAssertEqual(
            without.filter { $0.hasPrefix("Not counted") },
            ["Not counted, because the balance is zero: Example B."]
        )
    }

    func testPillar3aAssumption() {
        let lines = PensionLogic.assumptions(
            [sampleCertificate()], uncounted: [], conversionBps: 680, pillar3aYearly: 702_800, ahv: false, formats: hidden
        )
        XCTAssertEqual(lines.count, 5)
        XCTAssertTrue(lines[1].hasPrefix("Conversion rate"))
        XCTAssertEqual(
            lines[2],
            "You keep paying about CHF ••• a year into pillar 3a, your average of the last years."
        )
        let shown = PensionLogic.assumptions(
            [], uncounted: [], conversionBps: nil, pillar3aYearly: 702_800, ahv: false, formats: Formats()
        )
        XCTAssertEqual(shown.first?.contains("7,030 a year into pillar 3a"), true)
    }

    func testEarlyNote() {
        XCTAssertTrue(PensionLogic.earlierAgeAhead(birthMonth: "1962-06", today: "2026-06-10"))
        XCTAssertFalse(PensionLogic.earlierAgeAhead(birthMonth: "1962-06", today: "2026-07-01"))
        XCTAssertFalse(PensionLogic.earlierAgeAhead(birthMonth: "1962-06", today: "2026-06-16"))
        XCTAssertFalse(PensionLogic.earlierAgeAhead(birthMonth: nil, today: "2026-06-10"))
        XCTAssertEqual(
            PensionLogic.earlyNote(ages: [65], certificates: [sampleCertificate()], ahead: true),
            "Ages before 65 appear once the certificate's early values are entered."
        )
        XCTAssertNil(PensionLogic.earlyNote(ages: [65], certificates: [sampleCertificate()], ahead: false))
        XCTAssertNil(PensionLogic.earlyNote(ages: [64, 65], certificates: [sampleCertificate()], ahead: true))
    }

    func testPreselectedFund() {
        let edited = PensionCertificateDraft(certificate: sampleCertificate(), choices: funds, defaultAccountId: "b")
        XCTAssertEqual(edited.accountId, "a")
        let counted = PensionCertificateDraft(certificate: nil, choices: funds, defaultAccountId: "b")
        XCTAssertEqual(counted.accountId, "b")
        XCTAssertEqual(counted.accountName, "")
        let first = PensionCertificateDraft(certificate: nil, choices: funds, defaultAccountId: nil)
        XCTAssertEqual(first.accountId, "a")
    }

    func testFundInTheForm() {
        var draft = PensionCertificateDraft(certificate: nil, choices: funds, defaultAccountId: "b")
        XCTAssertFalse(PensionLogic.namesFund(draft, choices: funds))
        let existing = PensionLogic.certificateForm(draft, choices: funds)
        XCTAssertEqual(value(existing, "accountId"), "b")
        XCTAssertNil(value(existing, "accountName"))

        draft.accountId = ""
        draft.accountName = "Example Foundation"
        XCTAssertTrue(PensionLogic.namesFund(draft, choices: funds))
        let named = PensionLogic.certificateForm(draft, choices: funds)
        XCTAssertEqual(value(named, "accountId"), "")
        XCTAssertEqual(value(named, "accountName"), "Example Foundation")

        let errors = ["accountId": "x"]
        XCTAssertEqual(PensionLogic.fundErrors(errors, naming: false).choice, "x")
        XCTAssertNil(PensionLogic.fundErrors(errors, naming: false).name)
        XCTAssertEqual(PensionLogic.fundErrors(errors, naming: true).name, "x")
        XCTAssertNil(PensionLogic.fundErrors(errors, naming: true).choice)
    }

    func testPensionPlanLink() throws {
        let page = try ContractTests.decode(AccountPage.self, "accounts.id.pension")
        XCTAssertTrue(PensionLogic.plansPension(type: page.account.type, currency: page.account.currency))
        XCTAssertFalse(PensionLogic.plansPension(type: "pension", currency: "EUR"))
        XCTAssertFalse(PensionLogic.plansPension(type: "pillar_3a", currency: "CHF"))
    }

    func testCertificateForm() throws {
        let page = try ContractTests.decode(PensionPage.self, "pension")
        let certificate = try XCTUnwrap(page.certificates.first)
        let choices = PensionLogic.accountChoices(page.accounts, certificate: certificate)
        var draft = PensionCertificateDraft(certificate: certificate, choices: choices, defaultAccountId: nil)
        XCTAssertEqual(draft.savings, "46250.00")
        XCTAssertEqual(draft.interest, "1.25")
        XCTAssertTrue(PensionLogic.hasMore(certificate))
        draft.early.append(PensionEarlyRow(age: "64", capital: "200000", pension: ""))
        let form = PensionLogic.certificateForm(draft, choices: choices)
        XCTAssertEqual(value(form, "id"), certificate.id)
        XCTAssertEqual(value(form, "accountId"), certificate.accountId)
        XCTAssertNil(value(form, "accountName"))
        XCTAssertEqual(values(form, "earlyAge"), ["63", "64"])
        XCTAssertEqual(values(form, "earlyPension"), ["9200.00", ""])

        let blank = PensionCertificateDraft(certificate: nil, choices: [], defaultAccountId: nil)
        let first = PensionLogic.certificateForm(blank, choices: [])
        XCTAssertEqual(value(first, "id"), "")
        XCTAssertEqual(value(first, "accountName"), "Pension fund")
        XCTAssertNil(value(first, "accountId"))
        XCTAssertEqual(value(first, "interest"), "1.25")
        XCTAssertEqual(value(first, "asOf"), "")
        XCTAssertTrue(values(first, "earlyAge").isEmpty)
    }

    func testProfileForm() throws {
        let page = try ContractTests.decode(PensionPage.self, "pension")
        var draft = PensionProfileDraft(page.profile)
        let estimate = PensionLogic.profileForm(draft, withTax: false)
        XCTAssertEqual(value(estimate, "birthMonth"), "1981-05")
        XCTAssertEqual(value(estimate, "ahvSource"), "estimate")
        XCTAssertEqual(value(estimate, "ahvIncome"), "88000.00")
        XCTAssertEqual(value(estimate, "ahvMissingYears"), "0")
        XCTAssertNil(value(estimate, "ahvMonthly"))
        XCTAssertEqual(value(estimate, "monthlySpending"), "")

        draft.source = "amount"
        draft.ahvMonthly = "2500"
        let official = PensionLogic.profileForm(draft, withTax: false)
        XCTAssertEqual(value(official, "ahvMonthly"), "2500")
        XCTAssertNil(value(official, "ahvIncome"))
        XCTAssertNil(value(official, "ahvMissingYears"))

        let blank = PensionLogic.profileForm(PensionProfileDraft(), withTax: false)
        XCTAssertEqual(value(blank, "birthMonth"), "")
        XCTAssertNil(value(blank, "ahvSource"))
        XCTAssertEqual(PensionLogic.monthValue(1), "01")
        XCTAssertEqual(PensionLogic.monthValue(12), "12")
    }

    func testTax() throws {
        let page = try ContractTests.decode(PensionPage.self, "pension.lump-sum")
        XCTAssertTrue(PensionLogic.showsTax(page))
        XCTAssertEqual(PensionLogic.canton(page)?.name, "Bern")
        let row = PensionLogic.profileValues(page, formats: hidden)[1]
        XCTAssertEqual(row, PensionValue(label: "Canton", value: "Bern", detail: "Married"))
        let tax = try XCTUnwrap(page.projection?.lumpSumTax)
        let figures = PensionLogic.taxFigures(tax)
        let payout = PensionPage.Payout(
            year: 2046, pensionFund: 10_500_000, pillar3a: 12_026_000, federalTax: 303_000, cantonalTax: 984_000
        )
        XCTAssertEqual(figures, PensionTaxFigures(payouts: [payout], savedApart: 387_000))
        XCTAssertEqual(figures.tax, 1_287_000)
        XCTAssertEqual(figures.left, 21_239_000)
        let labels = PensionLogic.payoutValues(payout, formats: hidden).map { $0.label }
        XCTAssertEqual(labels, ["Pension fund", "Pillar 3a", "Federal tax", "Tax of canton and municipality", "Left"])
        XCTAssertNotNil(PensionLogic.apartSentence(figures.savedApart, formats: hidden))
        XCTAssertNil(PensionLogic.apartSentence(0, formats: hidden))
        XCTAssertTrue(PensionLogic.ratesNote(tax).hasPrefix("With the rates of 2026 in Bern for married couples,"))
        XCTAssertFalse(PensionLogic.taxSentence(figures, formats: hidden).contains("12"))
    }

    func testTaxWithoutCantonAndOnAnOlderServer() throws {
        let page = try ContractTests.decode(PensionPage.self, "pension")
        XCTAssertNil(page.profile.canton)
        XCTAssertNil(page.projection?.lumpSumTax)
        XCTAssertTrue(PensionLogic.showsTax(page))
        let older = try changedPage { object in
            object["cantons"] = nil
            var projection = try XCTUnwrap(object["projection"] as? [String: Any])
            projection["lumpSumTax"] = nil
            projection["pillar3aCapital"] = nil
            object["projection"] = projection
            var profile = try XCTUnwrap(object["profile"] as? [String: Any])
            profile["canton"] = nil
            profile["married"] = nil
            object["profile"] = profile
        }
        XCTAssertFalse(PensionLogic.knowsTax(older))
        XCTAssertFalse(PensionLogic.showsTax(older))
        XCTAssertEqual(PensionLogic.profileValues(older, formats: hidden).count, 3)
        XCTAssertNotNil(PensionLogic.result(older))
    }

    func testCantonInTheForm() throws {
        let page = try ContractTests.decode(PensionPage.self, "pension.lump-sum")
        var draft = PensionProfileDraft(page.profile)
        XCTAssertEqual(value(PensionLogic.profileForm(draft, withTax: true), "canton"), "BE")
        XCTAssertEqual(value(PensionLogic.profileForm(draft, withTax: true), "married"), "yes")
        draft.married = false
        draft.canton = ""
        XCTAssertEqual(value(PensionLogic.profileForm(draft, withTax: true), "canton"), "")
        XCTAssertEqual(value(PensionLogic.profileForm(draft, withTax: true), "married"), "no")
        XCTAssertEqual(value(PensionLogic.profileForm(PensionProfileDraft(), withTax: true), "married"), "")
        XCTAssertNil(value(PensionLogic.profileForm(draft, withTax: false), "canton"))
        XCTAssertNil(value(PensionLogic.profileForm(draft, withTax: false), "married"))
    }

    func testReadCertificate() throws {
        let json = """
        {"success":true,"action":"readCertificate","certificate":{"asOf":"2026-01-01","savings":4625000,"projected":21000000,
        "interestBps":125,"yearlyPension":1050000,"maxBuyIn":null,"homeWithdrawal":1500000,
        "early":[{"age":63,"capital":19500000,"yearlyPension":null}]}}
        """
        let found = try JSONDecoder().decode(PensionRead.self, from: Data(json.utf8)).certificate
        var draft = PensionCertificateDraft()
        draft.accountId = "a"
        draft.maxBuyIn = "2"
        draft.fill(found, before: [])
        XCTAssertEqual(draft.accountId, "a")
        XCTAssertEqual(draft.asOf, "2026-01-01")
        XCTAssertEqual(draft.savings, "46250.00")
        XCTAssertEqual(draft.projected, "210000.00")
        XCTAssertEqual(draft.interest, "1.25")
        XCTAssertEqual(draft.yearlyPension, "10500.00")
        XCTAssertEqual(draft.maxBuyIn, "2")
        XCTAssertEqual(draft.homeWithdrawal, "15000.00")
        XCTAssertEqual(draft.early.map { [$0.age, $0.capital, $0.pension] }, [["63", "195000.00", ""]])
        XCTAssertTrue(PensionLogic.hasMore(found))
        XCTAssertTrue(PensionLogic.readSentence(found).hasSuffix("Not found: maximum buy-in."))

        let other = PensionRead.Certificate(
            asOf: nil, savings: 100, projected: nil, interestBps: nil, yearlyPension: nil, maxBuyIn: nil,
            homeWithdrawal: nil, early: nil
        )
        var typed = draft
        typed.fill(other, before: [])
        XCTAssertEqual(typed.early.count, 1)
        XCTAssertEqual(typed.savings, "1.00")
        // The ages of the document read before do not stay beside the numbers of this one.
        draft.fill(other, before: draft.early)
        XCTAssertTrue(draft.early.isEmpty)
    }

    func testErrorsAndSaved() throws {
        XCTAssertNil(PensionLogic.formError(["savings": "x"], shown: ["savings"]))
        XCTAssertEqual(PensionLogic.formError(["form": "A", "name": "B", "savings": "C"], shown: ["savings"]), "A B")
        XCTAssertTrue(PensionLogic.moreHasError(["earlyAge": "x"]))
        XCTAssertFalse(PensionLogic.moreHasError(["savings": "x"]))
        XCTAssertEqual(PensionLogic.earlyErrors(["earlyPension": "b", "earlyAge": "a"]), ["a", "b"])
        let json = "{\"success\":true,\"certificateId\":\"c\",\"accountId\":\"a\",\"balanceKept\":true}"
        let saved = try JSONDecoder().decode(PensionSaved.self, from: Data(json.utf8))
        XCTAssertEqual(saved.balanceKept, true)
    }

    func testRoute() {
        XCTAssertEqual(Route(webPath: "/pension"), .pension)
    }
}
