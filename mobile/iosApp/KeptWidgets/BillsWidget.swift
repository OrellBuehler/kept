import SwiftUI
import WidgetKit

struct BillsWidget: Widget {
    var body: some WidgetConfiguration {
        StaticConfiguration(kind: "ch.orellbuehler.kept.bills", provider: SnapshotProvider()) { entry in
            BillsWidgetView(entry: entry).widgetCard()
        }
        .configurationDisplayName("Next bills")
        .description("The bills that are due next. Amounts are hidden while the phone is locked.")
        .supportedFamilies([.systemSmall, .systemMedium, .accessoryRectangular, .accessoryInline])
    }
}

private struct BillsWidgetView: View {
    let entry: SnapshotEntry

    @Environment(\.widgetFamily) private var family

    var body: some View {
        if let overview = entry.snapshot?.overview {
            content(overview).widgetURL(target(overview).url)
        } else {
            WidgetHint.missing(entry).widgetURL(WidgetLink.overview.url)
        }
    }

    @ViewBuilder
    private func content(_ overview: WidgetSnapshot.Overview) -> some View {
        switch family {
        case .accessoryInline: inline(overview)
        case .accessoryRectangular: rectangular(overview)
        case .systemMedium: medium(overview)
        default: small(overview)
        }
    }

    /// The widgets that show one bill open it; the list opens the list.
    private func target(_ overview: WidgetSnapshot.Overview) -> WidgetLink {
        guard family != .systemMedium, let bill = overview.bills.first else { return .bills }
        return .bill(bill.id)
    }

    private func due(_ bill: WidgetSnapshot.Bill) -> String {
        WidgetDates.due(bill.dueDate, at: entry.date, formats: entry.formats)
    }

    private func isOverdue(_ bill: WidgetSnapshot.Bill) -> Bool {
        (WidgetDates.days(until: bill.dueDate, at: entry.date) ?? 0) < 0
    }

    private func overdueText(_ overview: WidgetSnapshot.Overview) -> String? {
        let count = WidgetDates.overdue(overview, at: entry.date)
        return count == 0 ? nil : "\(count) overdue"
    }

    // MARK: Home Screen

    private func small(_ overview: WidgetSnapshot.Overview) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            WidgetTitle(entry: entry, title: "Next bill", symbol: "doc.text")
            if let bill = overview.bills.first {
                Text(bill.name)
                    .font(.subheadline.weight(.medium))
                    .lineLimit(2)
                    .shownWhileLocked(entry)
                WidgetAmount(entry: entry, minor: bill.remaining, currency: bill.currency)
                    .font(.title3.weight(.semibold))
                dueLabel(bill)
            } else if overdueText(overview) == nil {
                WidgetHint(entry: entry, text: "No open bills")
            }
            Spacer(minLength: 0)
            footer(overview)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func medium(_ overview: WidgetSnapshot.Overview) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                WidgetTitle(entry: entry, title: "Next bills", symbol: "doc.text")
                Spacer()
                overdueLabel(overview)
            }
            if overview.bills.isEmpty, overdueText(overview) == nil {
                WidgetHint(entry: entry, text: "No open bills")
            }
            ForEach(overview.bills.prefix(3)) { bill in
                if let url = WidgetLink.bill(bill.id).url {
                    Link(destination: url) { row(bill) }
                } else {
                    row(bill)
                }
            }
            Spacer(minLength: 0)
            WidgetAge(entry: entry, loadedAt: overview.loadedAt)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func row(_ bill: WidgetSnapshot.Bill) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(bill.name)
                .font(.subheadline)
                .lineLimit(1)
                .shownWhileLocked(entry)
                .frame(maxWidth: .infinity, alignment: .leading)
            dueLabel(bill)
            WidgetAmount(entry: entry, minor: bill.remaining, currency: bill.currency)
                .font(.subheadline.weight(.medium))
                .layoutPriority(1)
        }
    }

    private func dueLabel(_ bill: WidgetSnapshot.Bill) -> some View {
        Text(due(bill))
            .font(.caption)
            .foregroundStyle(isOverdue(bill) ? AnyShapeStyle(KeptColor.negative) : AnyShapeStyle(.secondary))
            .lineLimit(1)
            .shownWhileLocked(entry)
    }

    @ViewBuilder
    private func overdueLabel(_ overview: WidgetSnapshot.Overview) -> some View {
        if let text = overdueText(overview) {
            Text(text)
                .font(.caption.weight(.semibold))
                .foregroundStyle(KeptColor.negative)
                .lineLimit(1)
                .shownWhileLocked(entry)
        }
    }

    private func footer(_ overview: WidgetSnapshot.Overview) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            overdueLabel(overview)
            WidgetAge(entry: entry, loadedAt: overview.loadedAt)
        }
    }

    // MARK: Lock Screen

    @ViewBuilder
    private func rectangular(_ overview: WidgetSnapshot.Overview) -> some View {
        if let bill = overview.bills.first {
            VStack(alignment: .leading, spacing: 0) {
                Text(bill.name)
                    .font(.headline)
                    .lineLimit(1)
                    .shownWhileLocked(entry)
                Text(due(bill))
                    .lineLimit(1)
                    .shownWhileLocked(entry)
                WidgetAmount(entry: entry, minor: bill.remaining, currency: bill.currency)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        } else {
            WidgetHint(entry: entry, text: overdueText(overview) ?? "No open bills")
        }
    }

    private func inline(_ overview: WidgetSnapshot.Overview) -> some View {
        let text = overview.bills.first.map { "\(due($0)): \($0.name)" }
        return Text(text ?? overdueText(overview) ?? "No open bills").shownWhileLocked(entry)
    }
}
