import SwiftUI

/// The answer for this year: what still fits, what is paid in, and the limit behind it.
struct Pillar3aThisYearSection: View {
    let year: Pillar3aPage.Year
    let today: String
    /// Earlier years whose gap can still be bought in.
    let buyIn: [Pillar3aPage.Year]
    let onLimit: () -> Void

    @Environment(\.formats) private var formats

    private var hasDeduction: Bool { year.deduction != "none" }
    private var isOver: Bool { hasDeduction && year.overLimit > 0 }
    private var isOpen: Bool { hasDeduction && year.overLimit <= 0 && year.gap > 0 }

    var body: some View {
        Section {
            answer
            progress
            ForEach(buyIn) { past in
                Text(buyInText(past)).font(.subheadline)
            }
            limitRow
        }
    }

    private var headline: String {
        if !hasDeduction { return "No deduction in \(String(year.year))" }
        if year.overLimit > 0 { return francs(year.overLimit) + " too much" }
        if year.gap > 0 { return francs(year.gap) }
        return "\(String(year.year)) is paid in full"
    }

    private var answer: some View {
        VStack(alignment: .leading, spacing: 4) {
            if isOpen {
                hint("You can still pay in for \(String(year.year))")
            }
            Text(headline)
                .font(.title.weight(.semibold))
                .foregroundStyle(isOver ? KeptColor.negative : Color.primary)
                .accessibilityAddTraits(.isHeader)
            if isOver {
                hint("Over the \(String(year.year)) limit. The excess is not deductible.")
            }
            if isOpen {
                hint("Until " + formats.date("\(year.year)-12-31"))
            }
        }
    }

    private var paidText: String {
        var text = francs(year.ordinary) + " paid in"
        if hasDeduction { text += " of " + francs(year.limit) }
        if year.buyIn > 0 { text += ", plus " + francs(year.buyIn) + " buy-in" }
        return text
    }

    private var progress: some View {
        VStack(alignment: .leading, spacing: 6) {
            if hasDeduction {
                ProgressBar(
                    fraction: Pillar3aText.fraction(ordinary: year.ordinary, limit: year.limit),
                    color: isOver ? KeptColor.negative : Color.accentColor
                )
            }
            Text(paidText).font(.subheadline)
            if Pillar3aText.isLate(gap: year.gap, today: today) {
                Text("A payment made now may only be credited next year.")
                    .font(.footnote)
                    .foregroundStyle(KeptColor.warning)
            }
            if year.limitUnconfirmed {
                hint(Pillar3aText.limitHint(deduction: year.deduction, earnedIncome: year.earnedIncome))
            }
        }
        .padding(.vertical, 2)
    }

    private var limitRow: some View {
        Button {
            onLimit()
        } label: {
            ValueRow(Pillar3aText.deductionLabel(year.deduction)) {
                Text("Change").foregroundStyle(Color.accentColor)
            }
            .font(.subheadline)
        }
        .tint(.primary)
    }

    private func buyInText(_ past: Pillar3aPage.Year) -> String {
        "\(String(past.year)) still has a gap of " + francs(past.gap) + ". You can make it up with a buy-in."
    }

    private func francs(_ amount: Int64) -> String {
        formats.money(amount, "CHF")
    }

    private func hint(_ text: String) -> some View {
        Text(text).font(.footnote).foregroundStyle(.secondary)
    }
}

/// What it is all worth, and the portfolios in short; a portfolio opens to its figures.
struct Pillar3aValueSection: View {
    let page: Pillar3aPage

    @State private var expanded: Set<String> = []
    @State private var closedOpen = false
    @Environment(\.formats) private var formats
    @Environment(Router.self) private var router

    var body: some View {
        if page.overview.portfolios.isEmpty {
            emptySection
        } else {
            valueSection
        }
    }

    private var emptySection: some View {
        Section {
            Text("Open your Pillar 3a account and add a portfolio. Payments and its value are tracked there.")
                .foregroundStyle(.secondary)
            ForEach(page.accounts) { account in
                Button("Open " + account.name) { router.push(.account(account.id)) }
            }
        } header: {
            Text("Add your first portfolio")
        }
    }

    private var valueSection: some View {
        let open = page.overview.portfolios.filter { $0.closedOn == nil }
        let closed = page.overview.portfolios.filter { $0.closedOn != nil }
        return Section {
            totals
            ForEach(open) { portfolio in
                portfolioGroup(portfolio, showValue: open.count > 1)
            }
            if !closed.isEmpty {
                closedGroup(closed)
            }
        } footer: {
            Text("Locked until you withdraw it, and not taxed as wealth.")
        }
    }

    private var totals: some View {
        let sums = page.overview.totals
        return VStack(alignment: .leading, spacing: 4) {
            Text("Value").font(.caption).foregroundStyle(.secondary)
            AmountText(sums.value, "CHF").font(.title.weight(.semibold))
            HStack(spacing: 4) {
                Text("Paid in " + formats.money(sums.contributed, "CHF") + ", gain")
                    .foregroundStyle(.secondary)
                AmountText(sums.gain, "CHF", tone: .signed, showPlus: true)
            }
            .font(.subheadline)
        }
    }

    private func closedGroup(_ closed: [Pillar3aPage.Portfolio]) -> some View {
        let title = closed.count == 1 ? "1 closed portfolio" : "\(closed.count) closed portfolios"
        return DisclosureGroup(title, isExpanded: $closedOpen) {
            ForEach(closed) { portfolio in
                portfolioGroup(portfolio, showValue: true)
            }
        }
    }

    private func expandedBinding(_ id: String) -> Binding<Bool> {
        Binding(
            get: { expanded.contains(id) },
            set: { open in
                if open { expanded.insert(id) } else { expanded.remove(id) }
            }
        )
    }

    private func portfolioGroup(_ portfolio: Pillar3aPage.Portfolio, showValue: Bool) -> some View {
        DisclosureGroup(isExpanded: expandedBinding(portfolio.portfolioId)) {
            details(portfolio)
        } label: {
            summary(portfolio, showValue: showValue)
        }
    }

    private func subtitle(_ portfolio: Pillar3aPage.Portfolio) -> String? {
        if let closedOn = portfolio.closedOn { return "Closed " + formats.date(closedOn) }
        return portfolio.strategy
    }

    private func summary(_ portfolio: Pillar3aPage.Portfolio, showValue: Bool) -> some View {
        ValueRow(portfolio.name, subtitle: subtitle(portfolio)) {
            if let value = portfolio.latestValue {
                if showValue { AmountText(value, "CHF") }
            } else {
                Text("No value yet").font(.caption).foregroundStyle(.secondary)
            }
            if let bps = portfolio.returnBps {
                Text(formats.signedPercent(basisPoints: bps))
                    .font(.caption)
                    .monospacedDigit()
                    .foregroundStyle(.secondary)
            }
        }
    }

    @ViewBuilder
    private func details(_ portfolio: Pillar3aPage.Portfolio) -> some View {
        LabeledContent("Account") { Text(portfolio.accountName) }
        if let value = portfolio.latestValue {
            LabeledContent(valueTitle(portfolio)) { AmountText(value, "CHF") }
        }
        LabeledContent("Paid in") { AmountText(portfolio.contributed, "CHF") }
        if let reported = portfolio.reportedGain {
            LabeledContent("Gain, as reported") { AmountText(reported, "CHF", tone: .signed, showPlus: true) }
        } else if let gain = portfolio.gain {
            LabeledContent("Gain") { AmountText(gain, "CHF", tone: .signed, showPlus: true) }
        }
        Text("Values are entered by hand on the account page.").font(.footnote).foregroundStyle(.secondary)
        Button("Open the account") { router.push(.account(portfolio.accountId)) }
    }

    private func valueTitle(_ portfolio: Pillar3aPage.Portfolio) -> String {
        guard let date = portfolio.latestValueDate else { return "Value" }
        return "Value, " + formats.date(date)
    }
}

/// The reported return of each portfolio at its latest figures, folded.
struct Pillar3aPerformanceSection: View {
    let page: Pillar3aPage

    @State private var open = false
    @Environment(\.formats) private var formats

    var body: some View {
        let latest = Pillar3aText.latestReturns(page)
        if !latest.isEmpty {
            Section {
                DisclosureGroup("Performance over time", isExpanded: $open) {
                    Text("Total return of each portfolio, from the gains entered with its values.")
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                    ForEach(latest) { item in
                        row(item)
                    }
                }
            }
        }
    }

    private func row(_ item: Pillar3aLatestReturn) -> some View {
        ValueRow(item.name, subtitle: item.strategy) {
            Text(formats.signedPercent(basisPoints: item.basisPoints)).font(.headline).monospacedDigit()
            if let gain = item.gain {
                AmountText(gain, "CHF", tone: .signed, showPlus: true).font(.caption)
            }
            Text("as of " + formats.date(item.date)).font(.caption2).foregroundStyle(.secondary)
        }
    }
}

/// Each earlier year in one line; opened, its figures and its limit.
struct Pillar3aPastYearsSection: View {
    let years: [Pillar3aPage.Year]
    let onLimit: (Pillar3aPage.Year) -> Void

    @State private var expanded: Set<Int> = []
    @Environment(\.formats) private var formats

    var body: some View {
        if !years.isEmpty {
            Section {
                ForEach(years) { year in
                    yearGroup(year)
                }
            } header: {
                Text("Earlier years")
            }
        }
    }

    private func expandedBinding(_ year: Int) -> Binding<Bool> {
        Binding(
            get: { expanded.contains(year) },
            set: { open in
                if open { expanded.insert(year) } else { expanded.remove(year) }
            }
        )
    }

    private func yearGroup(_ year: Pillar3aPage.Year) -> some View {
        DisclosureGroup(isExpanded: expandedBinding(year.year)) {
            details(year)
        } label: {
            ValueRow(String(year.year)) {
                Text(statusText(year))
                    .font(.subheadline)
                    .foregroundStyle(year.overLimit > 0 ? KeptColor.negative : Color.secondary)
            }
        }
    }

    private func francs(_ amount: Int64) -> String {
        formats.money(amount, "CHF")
    }

    private func statusText(_ year: Pillar3aPage.Year) -> String {
        switch Pillar3aText.status(year) {
        case .noDeduction:
            if year.ordinary > 0 { return "No deduction, " + francs(year.ordinary) + " paid in" }
            return "No deduction"
        case .overLimit: return "Over the limit"
        case .boughtIn: return "Bought in"
        case .gap: return francs(year.gap) + " not paid in"
        case .full: return "Paid in full"
        }
    }

    @ViewBuilder
    private func details(_ year: Pillar3aPage.Year) -> some View {
        LabeledContent("Paid in") { Text(paidText(year)).monospacedDigit() }
        if year.buyIn > 0 {
            LabeledContent("Buy-in made") { AmountText(year.buyIn, "CHF") }
        }
        if year.overLimit > 0, year.deduction != "none" {
            LabeledContent("Too much, not deductible") { AmountText(year.overLimit, "CHF") }
        }
        if year.settingInherited {
            Text("Carried over from the previous year until you save.")
                .font(.footnote)
                .foregroundStyle(.secondary)
        }
        Button("Change limit: " + Pillar3aText.deductionLabel(year.deduction)) { onLimit(year) }
    }

    private func paidText(_ year: Pillar3aPage.Year) -> String {
        if year.deduction == "none" { return francs(year.ordinary) }
        return francs(year.ordinary) + " of " + francs(year.limit)
    }
}
