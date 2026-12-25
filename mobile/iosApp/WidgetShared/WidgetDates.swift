import Foundation

/// The dates of a widget. It is drawn once and stays for hours, so everything is asked for a moment, not for "now".
enum WidgetDates {
    static var gregorian: Calendar { Calendar(identifier: .gregorian) }

    /// When the widget has to be drawn again without new data: now and at the next midnights.
    static func redraws(from now: Date, days: Int = 7, calendar: Calendar = WidgetDates.gregorian) -> [Date] {
        let today = calendar.startOfDay(for: now)
        let midnights = (1 ... days).compactMap { calendar.date(byAdding: .day, value: $0, to: today) }
        return [now] + midnights
    }

    /// Days until "2026-03-12", negative when it has passed; nil when it is not a date.
    static func days(until iso: String?, at moment: Date, calendar: Calendar = WidgetDates.gregorian) -> Int? {
        let parts = (iso ?? "").split(separator: "-").compactMap { Int($0) }
        guard parts.count == 3,
              let date = calendar.date(from: DateComponents(year: parts[0], month: parts[1], day: parts[2]))
        else { return nil }
        let today = calendar.startOfDay(for: moment)
        return calendar.dateComponents([.day], from: today, to: calendar.startOfDay(for: date)).day
    }

    /// "Overdue", "Today", "Tomorrow", "In 3 days", and the date from two weeks on.
    static func due(_ iso: String?, at moment: Date, formats: Formats, calendar: Calendar = WidgetDates.gregorian) -> String {
        guard let days = days(until: iso, at: moment, calendar: calendar) else { return "No due date" }
        if days < 0 { return "Overdue" }
        switch days {
        case 0: return "Today"
        case 1: return "Tomorrow"
        case 2 ..< 14: return "In \(days) days"
        default: return formats.shortDate(iso)
        }
    }

    /// The bills that are overdue by `moment`: the ones that were when the copy was made and those that became it.
    static func overdue(_ overview: WidgetSnapshot.Overview, at moment: Date, calendar: Calendar = WidgetDates.gregorian) -> Int {
        let since = overview.bills.filter { (days(until: $0.dueDate, at: moment, calendar: calendar) ?? 0) < 0 }
        return overview.overdue + since.count
    }

    /// Whether `month` (YYYY-MM) is the one `moment` is in.
    static func isCurrent(month: String, at moment: Date, calendar: Calendar = WidgetDates.gregorian) -> Bool {
        let parts = calendar.dateComponents([.year, .month], from: moment)
        return month == String(format: "%04d-%02d", parts.year ?? 0, parts.month ?? 0)
    }
}
