import SwiftUI

/// What you paid against what the tax office counted, year by year.
struct TaxesView: View {
    @State private var store = PageStore<TaxesPage>(path: "taxes")
    @State private var adding = false
    @State private var appeared = false
    @Environment(\.formats) private var formats

    var body: some View {
        PageView("Taxes", store: store) { page in
            content(page)
        }
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button {
                    adding = true
                } label: {
                    Image(systemName: "plus")
                }
                .accessibilityLabel("Add tax year")
            }
        }
        .sheet(isPresented: $adding) {
            addSheet
        }
        .onAppear {
            // Coming back from a year (it may have been deleted): the first appearance loads through the page view.
            if appeared { Task { await store.load() } }
            appeared = true
        }
    }

    @ViewBuilder
    private var addSheet: some View {
        let page = store.state.value
        TaxDetailsSheet(
            store: store,
            title: "Add a tax year",
            submitLabel: "Add",
            action: "create",
            fixedYear: nil,
            initialYear: String(page?.defaultYear ?? 2025),
            authority: "",
            currency: page?.defaultCurrency ?? "CHF",
            assessedTotal: "",
            notes: ""
        )
    }

    @ViewBuilder
    private func content(_ page: TaxesPage) -> some View {
        List {
            Section {
                if page.years.isEmpty {
                    Text("No tax years yet. Add a year, or set the tax year on a tax payment.")
                        .foregroundStyle(.secondary)
                }
                ForEach(page.years) { year in
                    NavigationLink(value: Route.taxYear(String(year.year))) {
                        TaxesYearRow(year: year)
                    }
                }
            } footer: {
                Text("A payment counts for a year once you set the tax year on it, or on its bill.")
            }
        }
    }
}

private struct TaxesYearRow: View {
    let year: TaxesPage.Year

    @Environment(\.formats) private var formats

    var body: some View {
        HStack(alignment: .top, spacing: 16) {
            Text(String(year.year)).font(.title3.weight(.semibold)).monospacedDigit()
            VStack(alignment: .leading, spacing: 2) {
                Text(outcome).fontWeight(.medium).foregroundStyle(outcomeColor)
                Text(paidLine).font(.caption).foregroundStyle(.secondary)
                noteLine
            }
        }
        .padding(.vertical, 2)
    }

    private var outcome: String {
        TaxText.outcome(year.balance) { formats.money($0, year.currency) }
    }

    private var outcomeColor: Color {
        if year.balance.outcome == "unknown" { return .secondary }
        if year.balance.outcome != "due", !year.balance.byPayments { return KeptColor.positive }
        return .primary
    }

    private var paidLine: String {
        let paid = "You paid " + formats.money(year.balance.paidByMe, year.currency)
        guard let authority = year.authority, !authority.isEmpty else { return paid }
        return paid + " · " + authority
    }

    @ViewBuilder
    private var noteLine: some View {
        if year.balance.byPayments {
            if year.balance.outcome != "unknown" {
                Text("Not confirmed by the tax office yet. Add its statement to check.")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
        } else if year.discrepancies > 0 {
            Text(TaxText.differencesText(year.discrepancies) + " to check")
                .font(.caption)
                .foregroundStyle(KeptColor.negative)
        }
    }
}
