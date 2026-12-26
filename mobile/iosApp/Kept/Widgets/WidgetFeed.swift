import Foundation
import os
import UIKit
import WidgetKit

/// Keeps the widgets' snapshot up to date. It is fed by what the app loads anyway (`SDKClient.page`), and asks the
/// server itself when the app leaves the screen and on background refresh, if there are widgets to fill.
actor WidgetFeed {
    static let shared = WidgetFeed()

    private static let log = Logger(subsystem: "ch.orellbuehler.kept", category: "widgets")
    private static let maxAge: TimeInterval = 60 * 60

    private struct Ignored: Decodable, Sendable {}

    /// Something was saved since the server was last asked for the widgets.
    private var outdated = false

    nonisolated static func reads(_ path: String) -> Bool {
        path == "dashboard" || path == "budgets"
    }

    // MARK: What the app loaded

    /// The answer the server just gave for a page that `reads` names. `owner` is who was signed in when it was asked.
    func take(_ path: String, json: Data, of owner: String?) {
        change(of: owner) { snapshot in
            if path == "dashboard" {
                snapshot.overview = try WidgetPages.overview(from: json, loadedAt: .now)
            } else if let budgets = try WidgetPages.budgets(from: json, loadedAt: .now) {
                snapshot.budgets = budgets
            }
        }
    }

    func take(_ preferences: UserPreferences, of owner: String?) {
        change(of: owner) { snapshot in
            snapshot.localeTag = preferences.locale
            snapshot.defaultCurrency = preferences.defaultCurrency
        }
    }

    /// "Blur amounts" was switched, or a Focus filter.
    func hideAmountsChanged() {
        change(of: SDKClient.shared.userId) { _ in }
    }

    func saved() {
        outdated = true
    }

    /// Removes the figures of a user who is not signed in any more.
    func forgetOthers() {
        if let owner = SDKClient.shared.userId, WidgetStore.read()?.owner == owner { return }
        if WidgetStore.remove() { WidgetCenter.shared.reloadAllTimelines() }
    }

    private func change(of owner: String?, _ edit: (inout WidgetSnapshot) throws -> Void) {
        // An answer can arrive after the sign-out, or even for the next user.
        guard let owner, owner == SDKClient.shared.userId else { return }
        let stored = WidgetStore.read()
        var snapshot = WidgetSnapshot(owner: owner)
        if let stored, stored.owner == owner { snapshot = stored }
        do {
            try edit(&snapshot)
        } catch {
            Self.log.error("A page has nothing the widgets can read.")
            return
        }
        snapshot.hideAmounts = SDKClient.shared.hideAmounts || HideAmountsFocusFilter.stored
        guard snapshot != stored, WidgetStore.write(snapshot) else { return }
        WidgetCenter.shared.reloadAllTimelines()
    }

    // MARK: Asking the server

    /// The app leaves the screen: brings the widgets up to date in the time the system still gives it.
    @MainActor
    static func appLeft() {
        let time = BackgroundTime()
        Task {
            await shared.refreshAfterUse()
            time.end()
        }
    }

    private func refreshAfterUse() async {
        guard SDKClient.shared.userId != nil, await hasWidgets() else { return }
        ReminderScheduler.scheduleBackgroundRefresh()
        if outdated || isOld(WidgetStore.read()) { await refresh() }
    }

    /// The part of the background refresh task that is about the widgets.
    func backgroundRefresh() async {
        forgetOthers()
        guard SDKClient.shared.userId != nil, await hasWidgets() else { return }
        ReminderScheduler.scheduleBackgroundRefresh()
        await refresh()
    }

    private func refresh() async {
        outdated = false
        do {
            // `take` gets both answers. The queries are the ones of the screens, so that their copies are renewed too.
            let _: Ignored = try await SDKClient.shared.page("dashboard", query: ["range": "12m"])
            let _: Ignored = try await SDKClient.shared.page("budgets")
        } catch {
            // Out of reach: the widgets say how old their figures are, and the next refresh tries again.
            outdated = true
            // Or the server ended the session.
            forgetOthers()
        }
    }

    private func isOld(_ snapshot: WidgetSnapshot?) -> Bool {
        guard let overview = snapshot?.overview, let budgets = snapshot?.budgets else { return true }
        return min(overview.loadedAt, budgets.loadedAt).timeIntervalSinceNow < -Self.maxAge
    }

    private func hasWidgets() async -> Bool {
        await withCheckedContinuation { continuation in
            WidgetCenter.shared.getCurrentConfigurations { result in
                let widgets = (try? result.get()) ?? []
                continuation.resume(returning: !widgets.isEmpty)
            }
        }
    }
}

/// Keeps the app running for a moment after it left the screen.
@MainActor
private final class BackgroundTime {
    private var id = UIBackgroundTaskIdentifier.invalid

    init() {
        id = UIApplication.shared.beginBackgroundTask { self.end() }
    }

    func end() {
        guard id != .invalid else { return }
        UIApplication.shared.endBackgroundTask(id)
        id = .invalid
    }
}
