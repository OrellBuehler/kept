import SwiftUI
import WidgetKit

struct AvailableWidget: Widget {
    var body: some WidgetConfiguration {
        StaticConfiguration(kind: "ch.orellbuehler.kept.available", provider: SnapshotProvider()) { entry in
            AvailableWidgetView(entry: entry)
                .widgetURL(WidgetLink.overview.url)
                .widgetCard()
        }
        .configurationDisplayName("Available money")
        .description("What you can spend now. Hidden while the phone is locked.")
        .supportedFamilies([.systemSmall, .accessoryRectangular, .accessoryInline])
    }
}

private struct AvailableWidgetView: View {
    let entry: SnapshotEntry

    @Environment(\.widgetFamily) private var family

    var body: some View {
        if let overview = entry.snapshot?.overview {
            content(entry.snapshot?.available ?? [], overview.loadedAt)
        } else {
            WidgetHint.missing(entry)
        }
    }

    @ViewBuilder
    private func content(_ available: [WidgetSnapshot.Money], _ loadedAt: Date) -> some View {
        if let first = available.first {
            switch family {
            case .accessoryInline: inline(first)
            case .accessoryRectangular: rectangular(available)
            default: small(first, Array(available.dropFirst().prefix(2)), loadedAt)
            }
        } else {
            WidgetHint(entry: entry, text: "No accounts")
        }
    }

    private func small(
        _ first: WidgetSnapshot.Money,
        _ others: [WidgetSnapshot.Money],
        _ loadedAt: Date
    ) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            WidgetTitle(entry: entry, title: "Available", symbol: "banknote")
            WidgetAmount(entry: entry, minor: first.amount, currency: first.currency, whole: true)
                .font(.title2.weight(.semibold))
            ForEach(others) { money in
                WidgetAmount(entry: entry, minor: money.amount, currency: money.currency, whole: true)
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
            }
            Spacer(minLength: 0)
            WidgetAge(entry: entry, loadedAt: loadedAt)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func rectangular(_ available: [WidgetSnapshot.Money]) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            Text("Available")
                .font(.headline)
                .lineLimit(1)
                .shownWhileLocked(entry)
            ForEach(available.prefix(2)) { money in
                WidgetAmount(entry: entry, minor: money.amount, currency: money.currency, whole: true)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func inline(_ money: WidgetSnapshot.Money) -> some View {
        Text("Available \(entry.formats.money(money.amount, money.currency, whole: true))").privacySensitive()
    }
}
