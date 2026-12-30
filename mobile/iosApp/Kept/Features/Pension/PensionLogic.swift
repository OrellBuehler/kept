import Foundation

/// What the user has changed under "What if"; nil follows the page.
struct PensionPick: Equatable, Sendable {
    var age: Int?
    var lumpBps: Int?
    var buyIn: String?
}

/// What the "What if" fields show.
struct PensionChoice: Equatable, Sendable {
    let age: Int
    let lumpBps: Int
    let buyIn: String
}

/// The typed buy-in: what of it counts, or why nothing does.
struct PensionBuyIn: Equatable, Sendable {
    var value: Int64 = 0
    var error: String?
    var capped = false
}

/// Where a month's money comes from, in the order of the bar.
enum PensionSource: CaseIterable, Sendable {
    case ahv, pensionFund, lumpSum, pillar3a
}

struct PensionPart: Identifiable, Equatable, Sendable {
    let source: PensionSource
    let amount: Int64
    var id: PensionSource { source }
}

/// The stacked bar. Fractions of its width, for drawing only.
struct PensionBar: Sendable {
    struct Segment: Identifiable, Sendable {
        let source: PensionSource
        let fraction: Double
        var id: PensionSource { source }
    }

    let segments: [Segment]
    /// Where the monthly spending lies.
    let marker: Double?
}

/// How much the monthly spending is above or below the income.
struct PensionGap: Equatable, Sendable {
    enum Kind: Equatable, Sendable {
        case more, less, same
    }

    let kind: Kind
    let amount: Int64
}

enum PensionTodo: String, Identifiable, Sendable {
    case certificate, birthMonth, ahv

    var id: String { rawValue }

    var title: String {
        switch self {
        case .certificate: return "Add your pension certificate"
        case .birthMonth: return "Add your birth month"
        case .ahv: return "Add your AHV pension"
        }
    }
}

/// A line of a label and a figure.
struct PensionValue: Identifiable, Equatable, Sendable {
    let label: String
    let value: String
    var detail: String?
    var id: String { label }
}

/// One earlier retirement age in the certificate form, as typed.
struct PensionEarlyRow: Identifiable, Equatable, Sendable {
    let id = UUID()
    var age = ""
    var capital = ""
    var pension = ""

    static func rows(_ values: [PensionPage.Early]) -> [PensionEarlyRow] {
        values.map { (value: PensionPage.Early) -> PensionEarlyRow in
            PensionEarlyRow(
                age: String(value.age),
                capital: PensionLogic.input(value.capital),
                pension: PensionLogic.input(value.yearlyPension)
            )
        }
    }
}

/// The certificate form, as typed.
struct PensionCertificateDraft: Equatable, Sendable {
    var id = ""
    var accountId = ""
    var accountName = ""
    var asOf = ""
    var savings = ""
    var projected = ""
    var interest = PensionLogic.defaultInterest
    var yearlyPension = ""
    var maxBuyIn = ""
    var homeWithdrawal = ""
    var early: [PensionEarlyRow] = []

    init() {}

    init(certificate: PensionPage.Certificate?, choices: [PensionPage.AccountRef], defaultAccountId: String?) {
        accountId = certificate?.accountId ?? defaultAccountId ?? choices.first?.id ?? ""
        if choices.isEmpty { accountName = "Pension fund" }
        guard let certificate else { return }
        id = certificate.id
        asOf = certificate.asOf
        savings = PensionLogic.input(certificate.savings)
        projected = PensionLogic.input(certificate.projected)
        interest = AccountsLogic.shareInput(certificate.interestBps)
        yearlyPension = PensionLogic.input(certificate.yearlyPension)
        maxBuyIn = PensionLogic.input(certificate.maxBuyIn)
        homeWithdrawal = PensionLogic.input(certificate.homeWithdrawal)
        early = PensionEarlyRow.rows(certificate.early)
    }

    /// Fills in what a document says; what it does not say stays, but not the ages of a document read before it.
    mutating func fill(_ found: PensionRead.Certificate, before: [PensionEarlyRow]) {
        if let date = found.asOf { asOf = date }
        if let value = found.savings { savings = PensionLogic.input(value) }
        if let value = found.projected { projected = PensionLogic.input(value) }
        if let value = found.interestBps { interest = AccountsLogic.shareInput(value) }
        if let value = found.yearlyPension { yearlyPension = PensionLogic.input(value) }
        if let value = found.maxBuyIn { maxBuyIn = PensionLogic.input(value) }
        if let value = found.homeWithdrawal { homeWithdrawal = PensionLogic.input(value) }
        let rows = PensionEarlyRow.rows(found.early ?? [])
        if !rows.isEmpty || early == before { early = rows }
    }
}

/// The "You" form, as typed.
struct PensionProfileDraft: Equatable, Sendable {
    var month = ""
    var year = ""
    var source = ""
    var ahvMonthly = ""
    var ahvIncome = ""
    var missingYears = ""
    var spending = ""
    var canton = ""
    /// Nil until answered.
    var married: Bool?

    init() {}

    init(_ profile: PensionPage.Profile) {
        let parts = (profile.birthMonth ?? "").split(separator: "-").map(String.init)
        if parts.count == 2 {
            year = parts[0]
            month = parts[1]
        }
        source = profile.ahvSource ?? ""
        ahvMonthly = PensionLogic.input(profile.ahvMonthly)
        ahvIncome = PensionLogic.input(profile.ahvIncome)
        missingYears = String(profile.ahvMissingYears)
        spending = PensionLogic.input(profile.monthlySpending)
        canton = profile.canton ?? ""
        married = profile.married
    }
}

/// The tax on what is paid out once, to 10 francs: `left` is what the other figures add up to.
struct PensionTaxFigures: Equatable, Sendable {
    let payouts: [PensionPage.Payout]
    let savedApart: Int64

    var tax: Int64 { payouts.reduce(Int64(0)) { $0 + $1.tax } }
    var left: Int64 { payouts.reduce(Int64(0)) { $0 + $1.left } }
}

/// Pure helpers of the pension screen (no UI, no state), so tests can call them.
enum PensionLogic {
    static let currency = "CHF"
    static let referenceAge = 65
    static let defaultInterest = "1.25"
    static let maxEarlyRows = 7
    /// Monthly figures are shown to 10 francs.
    static let step: Int64 = 1_000
    static let resetPick = PensionPick(age: referenceAge, lumpBps: 0, buyIn: "")

    // MARK: Figures

    /// Half up to a multiple of `step`, in integers.
    static func rounded(_ value: Int64, to step: Int64) -> Int64 {
        let shifted = value + step / 2
        var steps = shifted / step
        if shifted % step < 0 { steps -= 1 }
        return steps * step
    }

    static func roundToTen(_ value: Int64) -> Int64 {
        rounded(value, to: step)
    }

    /// "1234.50" for a form field; empty when there is no amount.
    static func input(_ value: Int64?) -> String {
        guard let value else { return "" }
        return Formats.amountInput(value, currency)
    }

    static func amount(of source: PensionSource, in phase: PensionPage.Phase) -> Int64 {
        switch source {
        case .ahv: return phase.ahv
        case .pensionFund: return phase.pensionFund
        case .lumpSum: return phase.lumpSum
        case .pillar3a: return phase.pillar3a
        }
    }

    static func label(_ source: PensionSource) -> String {
        switch source {
        case .ahv: return "AHV"
        case .pensionFund: return "Pension fund"
        case .lumpSum: return "Lump sum"
        case .pillar3a: return "Pillar 3a"
        }
    }

    /// The parts of a month, rounded so that they add up to the rounded total; those that round to nothing are
    /// left out.
    static func parts(_ phase: PensionPage.Phase) -> [PensionPart] {
        let sources: [PensionSource] = PensionSource.allCases
        let amounts: [Int64] = sources.map { (source: PensionSource) -> Int64 in amount(of: source, in: phase) }
        var steps: [Int64] = amounts.map { (value: Int64) -> Int64 in value / step }
        let order: [Int] = amounts.indices.sorted { (first: Int, second: Int) -> Bool in
            let left = amounts[first] % step
            let right = amounts[second] % step
            return left == right ? first < second : left > right
        }
        var spare = roundToTen(phase.total) / step
        for value in steps { spare -= value }
        for index in order where spare > 0 {
            steps[index] += 1
            spare -= 1
        }
        var result: [PensionPart] = []
        for (index, source) in sources.enumerated() where steps[index] > 0 {
            result.append(PensionPart(source: source, amount: steps[index] * step))
        }
        return result
    }

    /// The figures for a lower and a higher interest; nil when both round to the same.
    static func range(_ phase: PensionPage.Phase) -> (low: Int64, high: Int64)? {
        let low = roundToTen(phase.low)
        let high = roundToTen(phase.high)
        if low == high { return nil }
        return (low, high)
    }

    /// The bar as parts of the larger of income and spending, so that spending above the income leaves a part of
    /// it empty.
    static func bar(_ parts: [PensionPart], spending: Int64?) -> PensionBar {
        var income: Int64 = 0
        for part in parts { income += part.amount }
        let scale = Swift.max(income, spending ?? 0)
        if scale <= 0 { return PensionBar(segments: [], marker: nil) }
        let segments = parts.map { (part: PensionPart) -> PensionBar.Segment in
            PensionBar.Segment(source: part.source, fraction: Double(part.amount) / Double(scale))
        }
        var marker: Double?
        if let spending { marker = Double(spending) / Double(scale) }
        return PensionBar(segments: segments, marker: marker)
    }

    static func gap(income: Int64, spending: Int64) -> PensionGap {
        let above = roundToTen(spending) - roundToTen(income)
        var kind = PensionGap.Kind.same
        if above > 0 { kind = .more }
        if above < 0 { kind = .less }
        return PensionGap(kind: kind, amount: Swift.abs(above))
    }

    // MARK: State of the page

    /// Whether the page of an account links to the pension page.
    static func plansPension(type: String, currency code: String) -> Bool {
        type == "pension" && code == currency
    }

    /// Numbers of a counted certificate do not fit together, so the estimate can be off.
    static func hasProblem(_ page: PensionPage) -> Bool {
        currentCertificates(page).contains { $0.problem != nil }
    }

    /// Nothing filled in yet: the page is one invitation.
    static func isEmpty(_ page: PensionPage) -> Bool {
        page.certificates.isEmpty && page.profile.birthMonth == nil && page.profile.ahvSource == nil
    }

    /// 65 is reached: there is nothing left to plan.
    static func reached(_ page: PensionPage) -> Bool {
        page.profile.birthMonth != nil && page.ages.isEmpty
    }

    /// The last phase, when there is something to say about it.
    static func result(_ page: PensionPage) -> PensionPage.Phase? {
        if reached(page) { return nil }
        guard let last = page.projection?.phases.last, roundToTen(last.total) > 0 else { return nil }
        return last
    }

    static func currentCertificates(_ page: PensionPage) -> [PensionPage.Certificate] {
        page.certificates.filter { page.current.contains($0.id) }
    }

    static func earlierCertificates(_ page: PensionPage) -> [PensionPage.Certificate] {
        page.certificates.filter { !page.current.contains($0.id) }
    }

    static func showsWhatIf(_ page: PensionPage) -> Bool {
        !reached(page) && !currentCertificates(page).isEmpty && page.projection != nil
    }

    /// The to-dos in the server's order; codes the app does not know are left out.
    static func todos(_ missing: [String]) -> [PensionTodo] {
        missing.compactMap { PensionTodo(rawValue: $0) }
    }

    /// The spending to compare with: without the pension fund a gap would say nothing about the real one.
    static func compared(_ page: PensionPage) -> PensionPage.Spending? {
        page.missing.isEmpty ? page.spending : nil
    }

    /// The spending shown and marked: what the user typed as it is, their average to 10 francs.
    static func spent(_ spending: PensionPage.Spending) -> Int64 {
        spending.own ? spending.monthly : roundToTen(spending.monthly)
    }

    // MARK: Sentences

    private static func whole(_ value: Int64, _ formats: Formats) -> String {
        formats.money(value, currency, whole: true)
    }

    static func headline(_ phase: PensionPage.Phase, formats: Formats) -> String {
        let figure = whole(roundToTen(phase.total), formats)
        return "From \(phase.fromAge): about \(figure) a month"
    }

    static func beforeTax(_ phases: [PensionPage.Phase], formats: Formats) -> String {
        guard let last = phases.last, let spread = range(last) else { return "Before tax." }
        let prefix = phases.count > 1 ? "From \(last.fromAge): " : ""
        let low = whole(spread.low, formats)
        let high = whole(spread.high, formats)
        return "Before tax. \(prefix)\(low) to \(high), depending on the interest your fund pays."
    }

    /// What is spent a month, then how each phase compares with it; one line each when there are several.
    static func spendingSentence(
        _ spending: PensionPage.Spending,
        phases: [PensionPage.Phase],
        formats: Formats
    ) -> String {
        let lead = spending.own ? "You expect to spend" : "You spend about"
        let figure = whole(spent(spending), formats)
        let several = phases.count > 1
        var sentences: [String] = ["\(lead) \(figure) a month."]
        for phase in phases {
            let difference = gap(income: phase.total, spending: spending.monthly)
            sentences.append(gapSentence(difference, fromAge: several ? phase.fromAge : nil, formats: formats))
        }
        return sentences.joined(separator: several ? "\n" : " ")
    }

    private static func gapSentence(_ gap: PensionGap, fromAge: Int?, formats: Formats) -> String {
        var start = "About"
        if let fromAge { start = "From \(fromAge) about" }
        let figure = whole(gap.amount, formats)
        switch gap.kind {
        case .same:
            if let fromAge { return "From \(fromAge) it is about the same." }
            return "That is about the same."
        case .more: return "\(start) \(figure) is missing."
        case .less: return "\(start) \(figure) is left over."
        }
    }

    /// What is paid out once, to 100 francs; nil without a lump sum.
    static func lumpSumSentence(_ lumpSum: Int64, formats: Formats) -> String? {
        if lumpSum <= 0 { return nil }
        let figure = whole(rounded(lumpSum, to: 10_000), formats)
        return "The pension fund pays about \(figure) once. It is counted here spread to age 90."
    }

    /// What the bar is about: with several phases it shows the last one.
    static func sourcesTitle(_ phases: [PensionPage.Phase]) -> String {
        guard phases.count > 1, let last = phases.last else { return "A month, by source:" }
        return "From \(last.fromAge), by source:"
    }

    /// The one label of the bar and its legend for VoiceOver.
    static func barLabel(_ parts: [PensionPart], title: String, formats: Formats) -> String {
        let texts = parts.map { (part: PensionPart) -> String in
            "\(label(part.source)) \(whole(part.amount, formats))"
        }
        let list = texts.joined(separator: ", ")
        return "\(title) \(list)"
    }

    static func warningText(_ code: String) -> String? {
        switch code {
        case "buy_in_lump_sum":
            return "Money from a buy-in cannot be taken as a lump sum for three years."
        case "home_withdrawal_first":
            return "Money taken out for a home must be paid back before a buy-in."
        case "lump_sum_consent":
            return "If you are married or in a registered partnership, your partner must agree in writing to a lump sum."
        case "ahv_until_65":
            return "AHV is counted from 65. When you stop working earlier, contributions to it continue until then."
        case "ahv_women_born_1961_1969":
            return "Women born from 1961 to 1969 can have an earlier reference age, also at the pension fund, or an AHV supplement. The official AHV projection and your certificate show yours."
        default:
            return nil
        }
    }

    static func warningTexts(_ codes: [String]) -> [String] {
        codes.compactMap { warningText($0) }
    }

    static func problemText(_ code: String?) -> String? {
        switch code ?? "" {
        case "projected_too_low":
            return "The projected savings are lower than today's savings with interest. Check the two numbers."
        case "after_retirement":
            return "This date is after your 65th birthday."
        case "early_too_high":
            return "The savings and the pension cannot be higher at an earlier age than at a later one."
        default:
            return nil
        }
    }

    static func assumptions(
        _ certificates: [PensionPage.Certificate],
        uncounted: [PensionPage.Uncounted],
        conversionBps: Int?,
        pillar3aYearly: Int64,
        ahv: Bool,
        formats: Formats
    ) -> [String] {
        var lines: [String] = []
        if !certificates.isEmpty {
            var dates: [String] = []
            for certificate in certificates {
                let date = formats.date(certificate.asOf)
                if !dates.contains(date) { dates.append(date) }
            }
            let noun = certificates.count == 1 ? "certificate" : "certificates"
            let joined = dates.joined(separator: " and ")
            lines.append("From your \(noun) of \(joined). Salary, workload and plan stay the same.")
            if let line = notCounted(uncounted, reason: "no_certificate", because: "there is no certificate") {
                lines.append(line)
            }
        }
        if let line = notCounted(uncounted, reason: "empty", because: "the balance is zero") { lines.append(line) }
        if let conversionBps, conversionBps > 0 {
            let rate = AccountsLogic.shareText(conversionBps)
            // 0.2 points of the rate as a share of the pension, rounded half up.
            let less = (4_000 + conversionBps) / (2 * conversionBps)
            lines.append("Conversion rate \(rate). Your fund can change it; 0.2 points less is about \(less)% less pension.")
        }
        if pillar3aYearly > 0 {
            let figure = whole(roundToTen(pillar3aYearly), formats)
            lines.append("You keep paying about \(figure) a year into pillar 3a, your average of the last years.")
        }
        lines.append("Before tax and in today's rules. Prices are not adjusted for inflation.")
        lines.append("Pillar 3a and lump sums are spread to age 90 without return. The pension is paid for life.")
        if ahv { lines.append("AHV includes the 13th pension, spread over the year.") }
        return lines
    }

    /// The accounts left out for one reason, by name; nil without any.
    private static func notCounted(_ uncounted: [PensionPage.Uncounted], reason: String, because: String) -> String? {
        let names: [String] = uncounted.filter { $0.reason == reason }.map { $0.name }
        if names.isEmpty { return nil }
        let list = names.joined(separator: ", ")
        return "Not counted, because \(because): \(list)."
    }

    // MARK: Tax

    /// Whether the server estimates the tax on payouts and reads certificates; one before 0.11.0 does neither.
    static func knowsTax(_ page: PensionPage) -> Bool {
        !(page.cantons ?? []).isEmpty
    }

    static func canton(_ page: PensionPage) -> PensionPage.Canton? {
        (page.cantons ?? []).first { $0.code == page.profile.canton }
    }

    /// Something is paid out once, and the server can estimate its tax: with a canton it did.
    static func showsTax(_ page: PensionPage) -> Bool {
        guard knowsTax(page), !reached(page), let projection = page.projection else { return false }
        if projection.lumpSum + (projection.pillar3aCapital ?? 0) <= 0 { return false }
        return projection.lumpSumTax != nil || page.profile.canton == nil
    }

    static func taxFigures(_ tax: PensionPage.LumpSumTax) -> PensionTaxFigures {
        let payouts = tax.payouts.map { (value: PensionPage.Payout) -> PensionPage.Payout in
            PensionPage.Payout(
                year: value.year,
                pensionFund: roundToTen(value.pensionFund),
                pillar3a: roundToTen(value.pillar3a),
                federalTax: roundToTen(value.federalTax),
                cantonalTax: roundToTen(value.cantonalTax)
            )
        }
        return PensionTaxFigures(payouts: payouts, savedApart: roundToTen(tax.savedApart))
    }

    static func taxSentence(_ figures: PensionTaxFigures, formats: Formats) -> String {
        let tax = whole(figures.tax, formats)
        let left = whole(figures.left, formats)
        return "About \(tax) tax, once. \(left) is left."
    }

    static func payoutValues(_ payout: PensionPage.Payout, formats: Formats) -> [PensionValue] {
        var rows: [PensionValue] = []
        if payout.pensionFund > 0 {
            rows.append(PensionValue(label: "Pension fund", value: whole(payout.pensionFund, formats)))
        }
        if payout.pillar3a > 0 {
            rows.append(PensionValue(label: "Pillar 3a", value: whole(payout.pillar3a, formats)))
        }
        rows.append(PensionValue(label: "Federal tax", value: whole(payout.federalTax, formats)))
        rows.append(PensionValue(label: "Tax of canton and municipality", value: whole(payout.cantonalTax, formats)))
        rows.append(PensionValue(label: "Left", value: whole(payout.left, formats)))
        return rows
    }

    /// What pillar 3a in a year of its own would save; nil when nothing.
    static func apartSentence(_ savedApart: Int64, formats: Formats) -> String? {
        if savedApart <= 0 { return nil }
        let figure = whole(savedApart, formats)
        return "What is paid out in the same year is taxed together. With pillar 3a in an earlier year than the pension fund it would be about \(figure) less."
    }

    static func ratesNote(_ tax: PensionPage.LumpSumTax) -> String {
        let people = tax.married ? "married couples" : "single people"
        let year = String(tax.ratesOf)
        let note = "With the rates of \(year) in \(tax.canton.town) for \(people), without church tax. Other municipalities differ."
        if !tax.married { return note }
        return note + " In most cantons, what your partner is paid out in the same year counts too."
    }

    // MARK: What if

    static func choice(_ picked: PensionPick, ages: [Int], scenario: PensionPage.Scenario) -> PensionChoice {
        var age = scenario.age
        if let own = picked.age, ages.contains(own) { age = own }
        var stored = ""
        if scenario.buyIn > 0 { stored = Formats.amountInput(scenario.buyIn, currency) }
        return PensionChoice(age: age, lumpBps: picked.lumpBps ?? scenario.lumpBps, buyIn: picked.buyIn ?? stored)
    }

    static func isChanged(_ choice: PensionChoice) -> Bool {
        choice.age != referenceAge || choice.lumpBps != 0 || !choice.buyIn.trimmingCharacters(in: .whitespaces).isEmpty
    }

    /// The typed buy-in, never above the certificate's maximum.
    static func buyIn(_ text: String, limit: Int64?) -> PensionBuyIn {
        let typed = text.trimmingCharacters(in: .whitespaces)
        guard let limit, !typed.isEmpty else { return PensionBuyIn() }
        guard let value = AccountsAmount.parse(typed, decimals: Formats.exponent(currency)) else {
            return PensionBuyIn(error: "Enter a valid amount, e.g. 5000.")
        }
        if value < 0 { return PensionBuyIn(error: "The amount must not be negative.") }
        if value > limit { return PensionBuyIn(value: limit, capped: true) }
        return PensionBuyIn(value: value)
    }

    static func buyInHint(_ limit: Int64, capped: Bool, formats: Formats) -> String {
        let lead = capped ? "Counted up to the maximum of" : "Up to"
        return "\(lead) \(formats.money(limit, currency))"
    }

    /// The page's query for what was picked; the defaults are left out.
    static func query(_ picked: PensionPick, maxBuyIn: Int64?) -> [String: String] {
        var query: [String: String] = [:]
        if let age = picked.age, age != referenceAge { query["age"] = String(age) }
        if let lump = picked.lumpBps, lump > 0 { query["lump"] = AccountsLogic.shareInput(lump) }
        let counted = buyIn(picked.buyIn ?? "", limit: maxBuyIn).value
        if counted > 0 { query["buyIn"] = Formats.amountInput(counted, currency) }
        return query
    }

    /// Quarters, and whatever else the page echoes.
    static func lumpOptions(_ current: Int) -> [Int] {
        let options: Set<Int> = [0, 2_500, 5_000, 7_500, 10_000, current]
        return options.sorted()
    }

    static func lumpLabel(_ basisPoints: Int) -> String {
        basisPoints == 0 ? "Nothing" : AccountsLogic.shareText(basisPoints)
    }

    /// Whether a pension could still start before 65: one at 64 starts on the first of the month after the
    /// birthday. `today` counts as the nearest month boundary, as on the server.
    static func earlierAgeAhead(birthMonth: String?, today: String) -> Bool {
        let birth: [Int] = (birthMonth ?? "").split(separator: "-").compactMap { Int($0) }
        let date: [Int] = today.split(separator: "-").compactMap { Int($0) }
        guard birth.count == 2, date.count == 3 else { return false }
        // Both in months since year 0.
        let start = (birth[0] + referenceAge - 1) * 12 + birth[1]
        let nextMonth = date[2] > 15 ? 1 : 0
        let now = date[0] * 12 + date[1] - 1 + nextMonth
        return start > now
    }

    /// Why no age but 65 can be tried, when the certificates are the reason. `ahead`: an earlier age is still ahead.
    static func earlyNote(ages: [Int], certificates: [PensionPage.Certificate], ahead: Bool) -> String? {
        if !ahead || ages.count != 1 || certificates.allSatisfy({ !$0.early.isEmpty }) { return nil }
        return certificates.count == 1
            ? "Ages before 65 appear once the certificate's early values are entered."
            : "Ages before 65 appear once every certificate has its early values."
    }

    // MARK: Certificates

    static func certificateValues(_ certificate: PensionPage.Certificate, formats: Formats) -> [PensionValue] {
        let money = { (value: Int64) -> String in formats.money(value, PensionLogic.currency) }
        var pension = "None, capital only"
        if let yearly = certificate.yearlyPension { pension = money(yearly) }
        var rows: [PensionValue] = [
            PensionValue(label: "Savings today", value: money(certificate.savings)),
            PensionValue(label: "Projected savings at 65", value: money(certificate.projected)),
            PensionValue(label: "Projection interest", value: AccountsLogic.shareText(certificate.interestBps)),
            PensionValue(label: "Yearly pension at 65", value: pension),
        ]
        if let maxBuyIn = certificate.maxBuyIn {
            rows.append(PensionValue(label: "Maximum buy-in", value: money(maxBuyIn)))
        }
        if let withdrawn = certificate.homeWithdrawal {
            rows.append(PensionValue(label: "Withdrawn for a home", value: money(withdrawn)))
        }
        for early in certificate.early {
            var detail: String?
            if let yearly = early.yearlyPension { detail = "\(money(yearly)) a year" }
            rows.append(PensionValue(label: "Retiring at \(early.age)", value: money(early.capital), detail: detail))
        }
        return rows
    }

    static func earlierTitle(count: Int, hasCurrent: Bool) -> String {
        let earlier = hasCurrent ? "earlier " : ""
        let noun = count == 1 ? "certificate" : "certificates"
        return "\(count) \(earlier)\(noun)"
    }

    /// The older certificates start open when they are all there is, or one of them has a problem.
    static func opensEarlier(current: [PensionPage.Certificate], earlier: [PensionPage.Certificate]) -> Bool {
        current.isEmpty || earlier.contains { $0.problem != nil }
    }

    // MARK: You

    static func profileValues(_ page: PensionPage, formats: Formats) -> [PensionValue] {
        let missing = "Not filled in"
        var birth = missing
        if let month = page.profile.birthMonth { birth = formats.month(month) }

        var ahv = PensionValue(label: "AHV pension at 65", value: missing)
        if page.profile.ahvSource == "none" {
            ahv = PensionValue(label: ahv.label, value: "None")
        } else if let known = page.ahv {
            let origin = page.profile.ahvSource == "estimate" ? "Estimated" : "Official projection"
            ahv = PensionValue(
                label: ahv.label,
                value: "\(formats.money(known.monthly, currency)) a month",
                detail: "\(origin), without the 13th"
            )
        }

        var spending = PensionValue(label: "Monthly spending", value: missing)
        if let known = page.spending {
            spending = PensionValue(
                label: spending.label,
                value: known.own ? formats.money(known.monthly, currency) : whole(spent(known), formats),
                detail: known.own ? "Your figure" : "Your average of up to 12 months"
            )
        }
        var rows: [PensionValue] = [PensionValue(label: "Birth month", value: birth)]
        if knowsTax(page) {
            let home = canton(page)
            let married = home != nil && page.profile.married == true
            rows.append(PensionValue(label: "Canton", value: home?.name ?? missing, detail: married ? "Married" : nil))
        }
        rows.append(ahv)
        rows.append(spending)
        return rows
    }

    /// The own average as the placeholder of the spending field; nil when it is not known or amounts are hidden.
    static func spendingPlaceholder(_ spending: PensionPage.Spending?, formats: Formats) -> String? {
        guard let spending, !spending.own, !formats.hideAmounts else { return nil }
        return Formats.amountInput(roundToTen(spending.monthly), currency)
    }

    static func spendingHint(_ spending: PensionPage.Spending?) -> String {
        let hint = "What you expect to spend a month in retirement."
        return spending == nil ? hint : "\(hint) Leave empty to use your own average."
    }

    /// "01" for January.
    static func monthValue(_ number: Int) -> String {
        number < 10 ? "0\(number)" : "\(number)"
    }

    static func monthNames(_ locale: Locale) -> [String] {
        let formatter = DateFormatter()
        formatter.locale = locale
        let names: [String] = formatter.standaloneMonthSymbols ?? []
        return names
    }

    // MARK: Forms

    /// The accounts a certificate can belong to: the open ones, and the one it is on.
    static func accountChoices(
        _ accounts: [PensionPage.AccountRef],
        certificate: PensionPage.Certificate?
    ) -> [PensionPage.AccountRef] {
        accounts.filter { !$0.archived || $0.id == certificate?.accountId }
    }

    /// Whether what is under "More" holds something to see.
    static func hasMore(_ certificate: PensionPage.Certificate?) -> Bool {
        guard let certificate else { return false }
        return certificate.homeWithdrawal != nil || !certificate.early.isEmpty
    }

    /// Whether a document said something that is under "More".
    static func hasMore(_ found: PensionRead.Certificate) -> Bool {
        found.homeWithdrawal != nil || !(found.early ?? []).isEmpty
    }

    /// What to do with the numbers of a document, and which of them it did not say.
    static func readSentence(_ found: PensionRead.Certificate) -> String {
        var missing: [String] = []
        if found.asOf == nil { missing.append("the date") }
        if found.savings == nil { missing.append("savings today") }
        if found.projected == nil { missing.append("projected savings") }
        if found.interestBps == nil { missing.append("projection interest") }
        if found.yearlyPension == nil { missing.append("yearly pension") }
        if found.maxBuyIn == nil { missing.append("maximum buy-in") }
        if (found.early ?? []).isEmpty { missing.append("retiring earlier") }
        let done = "Filled in. Compare the numbers with your certificate before you save."
        if missing.isEmpty { return done }
        let list = missing.joined(separator: ", ")
        return "\(done) Not found: \(list)."
    }

    static func moreHasError(_ errors: [String: String]) -> Bool {
        ["homeWithdrawal", "earlyAge", "earlyCapital", "earlyPension"].contains { errors[$0] != nil }
    }

    /// The errors of the repeated rows, which name a column and not a row.
    static func earlyErrors(_ errors: [String: String]) -> [String] {
        ["earlyAge", "earlyCapital", "earlyPension"].compactMap { errors[$0] }
    }

    /// What belongs to no field on screen: "form" and anything the sheet does not show.
    static func formError(_ errors: [String: String], shown: Set<String>) -> String? {
        let keys: [String] = errors.keys.filter { !shown.contains($0) }.sorted()
        let texts: [String] = keys.compactMap { errors[$0] }
        return texts.isEmpty ? nil : texts.joined(separator: " ")
    }

    /// Whether the certificate gets a new account: there is none to choose, or "Another pension fund" is chosen.
    static func namesFund(_ draft: PensionCertificateDraft, choices: [PensionPage.AccountRef]) -> Bool {
        choices.isEmpty || draft.accountId.isEmpty
    }

    /// The server's errors about the fund: at the name field while a new one is named, else at the choice.
    static func fundErrors(_ errors: [String: String], naming: Bool) -> (choice: String?, name: String?) {
        if naming { return (choice: nil, name: errors["accountName"] ?? errors["accountId"]) }
        return (choice: errors["accountId"], name: nil)
    }

    /// The fields of `saveCertificate`. An update replaces the whole certificate, so every field is sent.
    static func certificateForm(_ draft: PensionCertificateDraft, choices: [PensionPage.AccountRef]) -> FormFields {
        var form = FormFields()
        form.set("id", draft.id)
        if !choices.isEmpty { form.set("accountId", draft.accountId) }
        if namesFund(draft, choices: choices) { form.set("accountName", draft.accountName) }
        form.set("asOf", draft.asOf)
        form.set("savings", draft.savings)
        form.set("projected", draft.projected)
        form.set("interest", draft.interest)
        form.set("yearlyPension", draft.yearlyPension)
        form.set("maxBuyIn", draft.maxBuyIn)
        form.set("homeWithdrawal", draft.homeWithdrawal)
        for row in draft.early {
            form.add("earlyAge", row.age)
            form.add("earlyCapital", row.capital)
            form.add("earlyPension", row.pension)
        }
        return form
    }

    /// The fields of `saveProfile`, which replaces the whole profile. Where the form does not ask for the canton
    /// (`withTax` is false), it is not sent either.
    static func profileForm(_ draft: PensionProfileDraft, withTax: Bool) -> FormFields {
        var form = FormFields()
        let year = draft.year.trimmingCharacters(in: .whitespaces)
        // Half a birth month is sent as it is, so that the server asks for the rest.
        form.set("birthMonth", year.isEmpty && draft.month.isEmpty ? "" : "\(year)-\(draft.month)")
        if !draft.source.isEmpty { form.set("ahvSource", draft.source) }
        if draft.source == "amount" { form.set("ahvMonthly", draft.ahvMonthly) }
        if draft.source == "estimate" {
            form.set("ahvIncome", draft.ahvIncome)
            form.set("ahvMissingYears", draft.missingYears)
        }
        form.set("monthlySpending", draft.spending)
        if withTax {
            form.set("canton", draft.canton)
            // An unanswered question stays unanswered.
            var married = ""
            if let answer = draft.married { married = answer ? "yes" : "no" }
            form.set("married", married)
        }
        return form
    }
}
