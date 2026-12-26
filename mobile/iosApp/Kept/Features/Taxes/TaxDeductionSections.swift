import SwiftUI

/// The deductions: what counts per type (folded), what is left out, and which categories count.
struct TaxDeductionSections: View {
    let store: PageStore<TaxYearPage>
    let page: TaxYearPage

    /// The groups the user opened or closed.
    @State private var toggled: Set<String> = []
    @State private var excludedOpen = false
    /// Nil until the user opened or closed it.
    @State private var mappingOpen: Bool?
    @Environment(\.formats) private var formats

    private var year: String { String(page.deductions.year) }

    private var mixedCurrencies: Bool {
        Set(page.deductions.totals.map(\.currency)).count > 1
    }

    var body: some View {
        Group {
            totalsSection
            mappingSection
        }
    }

    // MARK: Totals

    private var totalsSection: some View {
        Section {
            if page.deductions.totals.isEmpty {
                Text("Nothing to deduct for \(year) yet. Choose below which of your categories count.")
                    .foregroundStyle(.secondary)
            }
            ForEach(page.deductions.totals) { group in
                groupRows(group)
            }
            if let pillar = page.pillar3a, !hasPillarGroup {
                Text("Pillar 3a: nothing to deduct for \(year) yet")
                pillarNote(pillar)
            }
            if !page.deductions.excluded.isEmpty {
                excludedGroup
            }
        } header: {
            Text("Deductions \(year)")
        } footer: {
            Text("Spending you can usually subtract from your taxable income.")
        }
    }

    private var hasPillarGroup: Bool {
        page.deductions.totals.contains { $0.type == "pillar_3a" && $0.currency == "CHF" }
    }

    @ViewBuilder
    private func groupRows(_ group: TaxYearPage.Total) -> some View {
        DisclosureGroup(isExpanded: openBinding(group)) {
            ForEach(group.lines) { line in
                lineRow(line)
            }
        } label: {
            groupLabel(group)
        }
        if group.type == "pillar_3a", group.currency == "CHF", let pillar = page.pillar3a {
            pillarNote(pillar)
        }
    }

    private func groupLabel(_ group: TaxYearPage.Total) -> some View {
        var title = TaxText.deductionLabel(group.type)
        if mixedCurrencies { title += " (" + group.currency + ")" }
        return HStack {
            Text(title)
            Spacer(minLength: 8)
            AmountText(group.total, group.currency).fontWeight(.semibold)
        }
    }

    /// Open where a year was set by hand, until the user opens or closes it.
    private func openBinding(_ group: TaxYearPage.Total) -> Binding<Bool> {
        let preset = group.lines.contains { $0.explicitYear }
        let id = group.id
        return Binding(
            get: { preset != toggled.contains(id) },
            set: { open in
                if open != preset { toggled.insert(id) } else { toggled.remove(id) }
            }
        )
    }

    private func pillarNote(_ pillar: TaxYearPage.Pillar3a) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(pillarText(pillar)).font(.footnote).foregroundStyle(.secondary)
            NavigationLink("Open Pillar 3a", value: Route.pillar3a).font(.footnote)
        }
    }

    private func pillarText(_ pillar: TaxYearPage.Pillar3a) -> String {
        var parts: [String] = []
        if let limit = pillar.limit {
            let estimate: String = pillar.limitUnconfirmed ? " (estimate)" : ""
            parts.append("Limit " + formats.money(limit, "CHF") + estimate)
        }
        parts.append("Regular payments " + formats.money(pillar.ordinary, "CHF"))
        if pillar.buyIn != 0 { parts.append("Buy-ins " + formats.money(pillar.buyIn, "CHF")) }
        if pillar.excluded != 0 { parts.append("Left out " + formats.money(pillar.excluded, "CHF")) }
        return parts.joined(separator: " · ")
    }

    private func lineTitle(_ line: TaxYearPage.Line) -> String {
        var text = formats.date(line.date)
        if let label = line.label, !label.isEmpty { text += " · " + label }
        return text
    }

    private func lineRow(_ line: TaxYearPage.Line) -> some View {
        let subtitle: String? = line.explicitYear ? "Year set by hand" : nil
        return ValueRow(lineTitle(line), subtitle: subtitle) {
            AmountText(line.amount, line.currency)
        }
        .swipeActions { excludeButton(line) }
        .contextMenu { excludeButton(line) }
    }

    @ViewBuilder
    private func excludeButton(_ line: TaxYearPage.Line) -> some View {
        if let transactionId = line.transactionId {
            Button {
                Task { await exclude(transactionId) }
            } label: {
                Label("Leave out", systemImage: "xmark.circle")
            }
            .tint(.orange)
        }
    }

    private func exclude(_ transactionId: String) async {
        await store.submit("excludeDeduction", form: TaxText.transactionForm(transactionId), showRefusal: true)
    }

    private func include(_ transactionId: String) async {
        await store.submit("includeDeduction", form: TaxText.transactionForm(transactionId), showRefusal: true)
    }

    // MARK: Left out

    private var excludedGroup: some View {
        DisclosureGroup("Left out (\(page.deductions.excluded.count))", isExpanded: $excludedOpen) {
            ForEach(page.deductions.excluded) { line in
                excludedRow(line)
            }
        }
    }

    private func excludedRow(_ line: TaxYearPage.Line) -> some View {
        let kind: String = line.type.map { TaxText.deductionLabel($0) } ?? ""
        return ValueRow(lineTitle(line), subtitle: kind) {
            AmountText(line.amount, line.currency)
        }
        .foregroundStyle(.secondary)
        .swipeActions { includeButton(line) }
        .contextMenu { includeButton(line) }
    }

    @ViewBuilder
    private func includeButton(_ line: TaxYearPage.Line) -> some View {
        if let transactionId = line.transactionId {
            Button {
                Task { await include(transactionId) }
            } label: {
                Label("Count again", systemImage: "arrow.uturn.backward")
            }
            .tint(.accentColor)
        }
    }

    // MARK: Mapping

    private var mappingSection: some View {
        let open = Binding<Bool>(
            get: { mappingOpen ?? page.deductions.totals.isEmpty },
            set: { mappingOpen = $0 }
        )
        return Section {
            DisclosureGroup("Which categories count", isExpanded: open) {
                Text("Choose a deduction type per category. Subcategories follow their parent unless you set their own.")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
                if page.deductionMappings.isEmpty {
                    NavigationLink("Create categories first", value: Route.settingsCategories)
                }
                ForEach(page.deductionMappings) { mapping in
                    TaxMappingRow(store: store, mapping: mapping)
                }
            }
        }
    }
}

private struct TaxMappingRow: View {
    let store: PageStore<TaxYearPage>
    let mapping: TaxYearPage.Mapping

    private var selection: Binding<String> {
        Binding(
            get: { mapping.own ?? "" },
            set: { value in
                if value == (mapping.own ?? "") { return }
                Task {
                    let form = TaxText.setDeductionForm(categoryId: mapping.categoryId, type: value)
                    await store.submit("setDeduction", form: form, showRefusal: true)
                }
            }
        )
    }

    var body: some View {
        Picker(mapping.name, selection: selection) {
            Text(TaxText.mappingNoneLabel(inherited: mapping.inherited, effective: mapping.effective)).tag("")
            ForEach(TaxText.deductionTypes, id: \.self) { type in
                Text(TaxText.deductionLabel(type)).tag(type)
            }
        }
        .padding(.leading, mapping.parentId == nil ? 0 : 16)
        .disabled(store.busy)
    }
}
