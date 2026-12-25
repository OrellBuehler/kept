import SwiftUI
import WidgetKit

@main
struct KeptWidgetBundle: WidgetBundle {
    var body: some Widget {
        BillsWidget()
        BudgetWidget()
        AvailableWidget()
    }
}

struct SnapshotEntry: TimelineEntry {
    let date: Date
    let snapshot: WidgetSnapshot?
    /// Made-up figures for the widget gallery.
    var sample = false

    var formats: Formats { snapshot?.formats ?? Formats() }
}

/// Reads what the app left in the keychain. The app reloads the timelines whenever it writes something new, so a
/// timeline only has to keep the wording of the dates right.
struct SnapshotProvider: TimelineProvider {
    func placeholder(in context: Context) -> SnapshotEntry {
        SnapshotEntry(date: .now, snapshot: WidgetSnapshot.sample(at: .now), sample: true)
    }

    func getSnapshot(in context: Context, completion: @escaping (SnapshotEntry) -> Void) {
        let snapshot = WidgetStore.read()
        if snapshot == nil, context.isPreview {
            completion(SnapshotEntry(date: .now, snapshot: WidgetSnapshot.sample(at: .now), sample: true))
        } else {
            completion(SnapshotEntry(date: .now, snapshot: snapshot))
        }
    }

    func getTimeline(in context: Context, completion: @escaping (Timeline<SnapshotEntry>) -> Void) {
        let now = Date.now
        guard let snapshot = WidgetStore.read() else {
            // Nobody is signed in, or the phone was not unlocked since it started: then it is worth another look soon.
            let entry = SnapshotEntry(date: now, snapshot: nil)
            completion(Timeline(entries: [entry], policy: .after(now.addingTimeInterval(30 * 60))))
            return
        }
        let entries = WidgetDates.redraws(from: now).map { SnapshotEntry(date: $0, snapshot: snapshot) }
        completion(Timeline(entries: entries, policy: .atEnd))
    }
}

extension WidgetSnapshot {
    static func sample(at now: Date) -> WidgetSnapshot {
        func bill(_ id: String, _ name: String, _ remaining: Int64, inDays days: Double) -> Bill {
            let due = Formats.isoDate(now.addingTimeInterval(days * 86_400))
            return Bill(id: id, name: name, remaining: remaining, currency: "CHF", dueDate: due)
        }
        let overview = Overview(
            loadedAt: now,
            bills: [
                bill("1", "Example Energy", 12_840, inDays: 3),
                bill("2", "Example Insurance", 31_500, inDays: 9),
                bill("3", "Example Telecom", 5_900, inDays: 12),
            ],
            overdue: 0,
            available: [Money(currency: "CHF", amount: 845_000), Money(currency: "EUR", amount: 62_000)]
        )
        let budget = Budget(
            currency: "CHF",
            budget: 240_000,
            spent: 151_000,
            categories: [
                Category(id: "1", name: "Restaurants", budget: 20_000, spent: 17_500),
                Category(id: "2", name: "Groceries", budget: 60_000, spent: 41_000),
                Category(id: "3", name: "Transport", budget: 15_000, spent: 6_000),
            ]
        )
        let month = String(Formats.isoDate(now).prefix(7))
        return WidgetSnapshot(
            owner: "",
            localeTag: "de-CH",
            defaultCurrency: "CHF",
            overview: overview,
            budgets: Budgets(loadedAt: now, month: month, currencies: [budget])
        )
    }
}
