import SwiftUI

/// When a copy was loaded, in words.
enum AsOf {
    /// "14:05" today, otherwise "25 Dec 2026, 14:05".
    static func time(_ date: Date, now: Date = .now, locale: Locale, timeZone: TimeZone = .current) -> String {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = timeZone
        let formatter = DateFormatter()
        formatter.locale = locale
        formatter.timeZone = timeZone
        formatter.dateStyle = calendar.isDate(date, inSameDayAs: now) ? .none : .medium
        formatter.timeStyle = .short
        return formatter.string(from: date)
    }

    /// Where there is little room: "14:05" today, otherwise "25.12.26".
    static func short(_ date: Date, now: Date, locale: Locale, timeZone: TimeZone = .current) -> String {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = timeZone
        let formatter = DateFormatter()
        formatter.locale = locale
        formatter.timeZone = timeZone
        let today = calendar.isDate(date, inSameDayAs: now)
        formatter.dateStyle = today ? .none : .short
        formatter.timeStyle = today ? .short : .none
        return formatter.string(from: date)
    }
}

/// Above a page that comes from the copy on this device.
struct AsOfBanner: View {
    let date: Date
    /// The server is still being asked.
    let refreshing: Bool

    @Environment(\.formats) private var formats

    var body: some View {
        Label(text, systemImage: refreshing ? "arrow.triangle.2.circlepath" : "wifi.slash")
            .font(.footnote)
            .foregroundStyle(.secondary)
            .frame(maxWidth: .infinity)
            .padding(.horizontal, 16)
            .padding(.vertical, 6)
            .background(.bar)
            .accessibilityElement(children: .combine)
    }

    private var text: String {
        let time = AsOf.time(date, locale: formats.locale)
        return refreshing ? "As of \(time). Updating…" : "As of \(time). Could not update."
    }
}
