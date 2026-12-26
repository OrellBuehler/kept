import AppIntents
import Foundation

/// iPhone Settings > Focus > (a Focus) > Focus Filters > Kept: hides amounts while that Focus is on.
/// The system calls `perform()` when the Focus turns on, and with the default (off) when it ends.
struct HideAmountsFocusFilter: SetFocusFilterIntent {
    static let title: LocalizedStringResource = "Hide amounts"
    static let description: IntentDescription? = IntentDescription("Hides the amounts in Kept while this Focus is on.")

    @Parameter(title: "Hide amounts", default: false)
    var hideAmounts: Bool

    var displayRepresentation: DisplayRepresentation {
        DisplayRepresentation(
            title: "Hide amounts",
            subtitle: hideAmounts ? "Amounts in Kept are hidden" : "Amounts follow your Kept preference"
        )
    }

    @MainActor
    func perform() async throws -> some IntentResult {
        Self.stored = hideAmounts
        NotificationCenter.default.post(name: Self.changed, object: nil)
        await WidgetFeed.shared.hideAmountsChanged()
        return .result()
    }

    static let changed = Notification.Name("ch.orellbuehler.kept.focusFilterChanged")
    private static let key = "kept.focusHidesAmounts"

    /// Kept on the device, so that the first frame after a launch knows it.
    static var stored: Bool {
        get { UserDefaults.standard.bool(forKey: key) }
        set { UserDefaults.standard.set(newValue, forKey: key) }
    }

    /// What the Focus that is on now asks for. `current` throws when no Focus filter is active.
    static func active() async -> Bool {
        do {
            return try await current.hideAmounts
        } catch {
            return false
        }
    }
}
