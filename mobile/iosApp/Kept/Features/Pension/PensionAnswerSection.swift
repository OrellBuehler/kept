import SwiftUI

/// The answer: what a month brings, where it comes from and how it compares with the spending.
struct PensionAnswerSection: View {
    let page: PensionPage
    /// False when the warnings stand under "What if".
    let showsWarnings: Bool
    let onAddCertificate: () -> Void
    let onEditProfile: () -> Void

    @Environment(\.formats) private var formats

    var body: some View {
        Section {
            if PensionLogic.reached(page) {
                Text("This page plans ahead until 65.")
            } else if let last = PensionLogic.result(page), let projection = page.projection {
                estimate(projection, last: last)
            } else if !PensionLogic.todos(page.missing).isEmpty {
                stillMissing
            } else {
                Text("There is nothing to estimate yet.")
            }
            warnings
        }
    }

    @ViewBuilder
    private func estimate(_ projection: PensionPage.Projection, last: PensionPage.Phase) -> some View {
        headline(projection.phases)
        sources(projection.phases, last: last)
        if let spending = PensionLogic.compared(page) {
            spendingRow(PensionLogic.spendingSentence(spending, phases: projection.phases, formats: formats))
        }
        if let note = PensionLogic.lumpSumSentence(projection.lumpSum, formats: formats) {
            Text(note).font(.subheadline).foregroundStyle(.secondary)
        }
        if page.missing.contains("certificate") {
            Text("Your pension fund is not in this yet.").font(.subheadline)
            todoButton(.certificate)
        }
    }

    private func headline(_ phases: [PensionPage.Phase]) -> some View {
        let font: Font = phases.count > 1 ? .title3.weight(.semibold) : .title2.weight(.semibold)
        return VStack(alignment: .leading, spacing: 6) {
            ForEach(phases, id: \.from) { phase in
                Text(PensionLogic.headline(phase, formats: formats)).font(font)
            }
            Text(PensionLogic.beforeTax(phases, formats: formats))
                .font(.subheadline)
                .foregroundStyle(.secondary)
            if PensionLogic.hasProblem(page) {
                Text("Some numbers on your certificate do not fit together, so this can be off. See below.")
                    .font(.subheadline)
                    .foregroundStyle(KeptColor.negative)
            }
        }
        .accessibilityElement(children: .combine)
    }

    /// The bar and its legend, read by VoiceOver as one. With several phases they show the last one, and say so.
    private func sources(_ phases: [PensionPage.Phase], last: PensionPage.Phase) -> some View {
        let parts = PensionLogic.parts(last)
        let title = PensionLogic.sourcesTitle(phases)
        let spent: Int64? = PensionLogic.compared(page).map { (spending: PensionPage.Spending) -> Int64 in
            PensionLogic.spent(spending)
        }
        return VStack(alignment: .leading, spacing: 10) {
            if phases.count > 1 {
                Text(title).font(.subheadline).foregroundStyle(.secondary)
            }
            PensionStackedBar(bar: PensionLogic.bar(parts, spending: spent))
            ForEach(parts) { part in
                PensionLegendRow(part: part)
            }
        }
        .padding(.vertical, 4)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(PensionLogic.barLabel(parts, title: title, formats: formats))
    }

    private func spendingRow(_ sentence: String) -> some View {
        HStack(alignment: .top, spacing: 10) {
            // The same mark as on the bar.
            Capsule()
                .fill(Color.primary)
                .frame(width: 3, height: 18)
                .accessibilityHidden(true)
            Text(sentence).font(.subheadline)
        }
    }

    @ViewBuilder
    private var stillMissing: some View {
        Text("Still missing for your estimate").font(.headline)
        ForEach(PensionLogic.todos(page.missing)) { todo in
            todoButton(todo)
        }
    }

    private func todoButton(_ todo: PensionTodo) -> some View {
        Button(todo.title) {
            if todo == .certificate {
                onAddCertificate()
            } else {
                onEditProfile()
            }
        }
    }

    @ViewBuilder
    private var warnings: some View {
        if showsWarnings {
            ForEach(PensionLogic.warningTexts(page.projection?.warnings ?? []), id: \.self) { text in
                Text(text).font(.subheadline).foregroundStyle(.secondary)
            }
        }
    }
}

/// The colours of the parts, as on the web.
private enum PensionColor {
    static func of(_ source: PensionSource) -> Color {
        switch source {
        case .ahv: return KeptColor.charts[1]
        case .pensionFund: return KeptColor.charts[0]
        case .lumpSum: return KeptColor.charts[3]
        case .pillar3a: return KeptColor.charts[2]
        }
    }
}

/// One bar stacked from the parts of a month, with a mark for the monthly spending.
private struct PensionStackedBar: View {
    let bar: PensionBar

    var body: some View {
        GeometryReader { proxy in
            let width: CGFloat = proxy.size.width
            ZStack(alignment: .leading) {
                track(width)
                if let marker = bar.marker {
                    Capsule()
                        .fill(Color.primary)
                        .frame(width: 3, height: 24)
                        .offset(x: markerOffset(marker, width: width))
                }
            }
        }
        .frame(height: 24)
    }

    private func track(_ width: CGFloat) -> some View {
        HStack(spacing: 0) {
            ForEach(bar.segments) { segment in
                Rectangle()
                    .fill(PensionColor.of(segment.source))
                    .frame(width: width * CGFloat(segment.fraction))
                    .overlay(alignment: .leading) { separator(segment) }
            }
            Spacer(minLength: 0)
        }
        .frame(height: 16)
        .background(KeptColor.muted)
        .clipShape(Capsule())
    }

    @ViewBuilder
    private func separator(_ segment: PensionBar.Segment) -> some View {
        if segment.source != bar.segments.first?.source {
            Rectangle().fill(KeptColor.card).frame(width: 2)
        }
    }

    private func markerOffset(_ marker: Double, width: CGFloat) -> CGFloat {
        let position: CGFloat = width * CGFloat(marker) - 1.5
        return max(0, min(position, width - 3))
    }
}

private struct PensionLegendRow: View {
    let part: PensionPart

    @Environment(\.formats) private var formats

    var body: some View {
        HStack(spacing: 8) {
            RoundedRectangle(cornerRadius: 3)
                .fill(PensionColor.of(part.source))
                .frame(width: 10, height: 10)
            Text(PensionLogic.label(part.source))
            Spacer(minLength: 8)
            Text(formats.money(part.amount, PensionLogic.currency, whole: true)).monospacedDigit()
        }
        .font(.subheadline)
    }
}
