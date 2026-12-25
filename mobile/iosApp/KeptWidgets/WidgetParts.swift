import SwiftUI
import WidgetKit

// While the phone is locked the system hides everything in these widgets, because the extension asks for complete
// data protection (KeptWidgets.entitlements). `shownWhileLocked` lets a view through. Amounts, and what gives them
// away such as a bar, never get it and are marked `privacySensitive()` as well.

extension View {
    /// For names, dates and labels. The made-up entry stays a placeholder where the system wants one.
    @ViewBuilder
    func shownWhileLocked(_ entry: SnapshotEntry) -> some View {
        if entry.sample { self } else { unredacted() }
    }
}

/// An amount: hidden while the phone is locked.
struct WidgetAmount: View {
    let entry: SnapshotEntry
    let minor: Int64?
    let currency: String
    var whole = false

    var body: some View {
        Text(text)
            .monospacedDigit()
            .lineLimit(1)
            .minimumScaleFactor(0.6)
            .privacySensitive()
    }

    private var text: String {
        guard let minor else { return "No amount" }
        return entry.formats.money(minor, currency, whole: whole)
    }
}

struct WidgetTitle: View {
    let entry: SnapshotEntry
    let title: String
    let symbol: String

    var body: some View {
        Label(title, systemImage: symbol)
            .font(.caption.weight(.semibold))
            .foregroundStyle(.secondary)
            .lineLimit(1)
            .shownWhileLocked(entry)
    }
}

/// "As of 14:05": how old the figures are.
struct WidgetAge: View {
    let entry: SnapshotEntry
    let loadedAt: Date

    var body: some View {
        Text("As of \(AsOf.short(loadedAt, now: entry.date, locale: entry.formats.locale))")
            .font(.caption2)
            .foregroundStyle(.secondary)
            .lineLimit(1)
            .shownWhileLocked(entry)
    }
}

/// A sentence in place of figures.
struct WidgetHint: View {
    let entry: SnapshotEntry
    let text: String

    @Environment(\.widgetFamily) private var family

    var body: some View {
        switch family {
        case .accessoryInline, .accessoryRectangular:
            Text(text).shownWhileLocked(entry)
        case .accessoryCircular:
            Image(systemName: "chart.pie").accessibilityLabel(text).shownWhileLocked(entry)
        default:
            Text(text)
                .font(.footnote)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .shownWhileLocked(entry)
        }
    }

    /// When the app has not left anything for this widget yet.
    static func missing(_ entry: SnapshotEntry) -> WidgetHint {
        WidgetHint(entry: entry, text: entry.snapshot == nil ? "Open Kept and sign in" : "Open Kept to update")
    }
}

/// A bar that fills up with what is spent and turns red over the limit.
struct WidgetBar: View {
    let spent: Int64
    let budget: Int64

    var body: some View {
        ProgressView(value: budgetFill(spent: spent, budget: budget))
            .progressViewStyle(.linear)
            .tint(spent > budget ? KeptColor.negative : KeptColor.charts[0])
            .privacySensitive()
    }
}

extension View {
    func widgetCard() -> some View {
        containerBackground(KeptColor.card, for: .widget)
    }
}
