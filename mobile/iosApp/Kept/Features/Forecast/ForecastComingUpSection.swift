import SwiftUI

/// Open bills, planned and recurring payments of the period; planned ones outside it are folded.
struct ForecastComingUpSection: View {
    let page: ForecastPage
    let onEdit: (ForecastPage.Planned) -> Void
    let onDelete: (ForecastPage.Planned) -> Void

    @State private var showAll = false
    @State private var showLater = false
    @State private var showPast = false
    @Environment(\.formats) private var formats

    var body: some View {
        let coming: ForecastComingUp = ForecastLogic.comingUp(page.forecast.items, planned: page.planned)
        Section {
            rows(coming.rows)
            if !coming.later.isEmpty {
                DisclosureGroup(laterTitle(coming.later.count), isExpanded: $showLater) {
                    ForEach(coming.later) { row in entry(row) }
                }
            }
            if !coming.past.isEmpty {
                DisclosureGroup(pastTitle(coming.past.count), isExpanded: $showPast) {
                    ForEach(coming.past) { row in entry(row) }
                }
            }
        } header: {
            Text("Coming up")
        } footer: {
            Text("Unpaid bills, planned and recurring payments, next \(page.days) days. Overdue bills count today.")
        }
    }

    private func laterTitle(_ count: Int) -> String {
        DashboardLogic.plural(count, "planned payment") + " after " + formats.date(page.forecast.to)
    }

    private func pastTitle(_ count: Int) -> String {
        DashboardLogic.plural(count, "past planned payment") + ", not counted"
    }

    @ViewBuilder
    private func rows(_ rows: [ForecastComingRow]) -> some View {
        if rows.isEmpty {
            Text("Nothing expected in this period. Add a planned payment, such as a salary or a tax instalment, to see its effect.")
                .foregroundStyle(.secondary)
        }
        let visible: [ForecastComingRow] = showAll ? rows : Array(rows.prefix(ForecastLogic.comingUpPreview))
        ForEach(visible) { row in entry(row) }
        if rows.count > ForecastLogic.comingUpPreview {
            Button(showAll ? "Show fewer" : "Show all \(rows.count)") { showAll.toggle() }
        }
    }

    @ViewBuilder
    private func entry(_ row: ForecastComingRow) -> some View {
        if let planned = row.planned {
            plannedEntry(row, planned: planned)
        } else if row.source == "bill", let ref = row.ref {
            NavigationLink(value: Route.bill(ref)) { label(row) }
        } else if row.source == "recurring" {
            NavigationLink(value: Route.recurring) { label(row) }
        } else {
            label(row)
        }
    }

    private func plannedEntry(_ row: ForecastComingRow, planned: ForecastPage.Planned) -> some View {
        Button {
            onEdit(planned)
        } label: {
            label(row)
        }
        .tint(.primary)
        .swipeActions {
            Button(role: .destructive) {
                onDelete(planned)
            } label: {
                Label("Delete", systemImage: "trash")
            }
        }
        .contextMenu {
            Button {
                onEdit(planned)
            } label: {
                Label("Edit", systemImage: "pencil")
            }
            Button(role: .destructive) {
                onDelete(planned)
            } label: {
                Label("Delete", systemImage: "trash")
            }
        }
    }

    private func label(_ row: ForecastComingRow) -> some View {
        let over: Bool = row.planned?.over == true
        let account: String = ForecastLogic.accountName(row.accountId, in: page.forecast.accounts)
        let source: String = over ? "Past, not counted" : ForecastLogic.sourceLabel(row.source)
        let subtitle: String = [formats.date(row.date), account, source].joined(separator: " · ")
        return ValueRow(row.label, subtitle: subtitle) {
            if over {
                Text(formats.money(row.amount, row.currency, showPlus: true))
                    .monospacedDigit()
                    .foregroundStyle(.secondary)
            } else {
                AmountText(row.amount, row.currency, tone: .signed, showPlus: true)
            }
        }
    }
}
