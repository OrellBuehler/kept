import BackgroundTasks
import Foundation
import UIKit
import UserNotifications

/// Reminders without a push service: when the app opens and on background refresh it asks the
/// server what is due, shows what is new, and schedules local notifications for upcoming due
/// dates so those fire even when the server cannot be reached at that moment.
enum ReminderScheduler {
    static let taskIdentifier = "ch.orellbuehler.kept.reminders"
    /// Posted (object: the bill id) when a reminder is tapped.
    static let openBill = Notification.Name("ch.orellbuehler.kept.openBill")
    /// Posted (object: the web path of the page) when a reminder about a page is tapped.
    static let openPage = Notification.Name("ch.orellbuehler.kept.openPage")
    private static let scheduledPrefix = "bill-due:"
    private static let snoozePrefix = "snooze:"
    private static let billCategory = "bill"
    private static let billIbanCategory = "bill-iban"
    static let copyIbanAction = "copy-iban"
    static let tomorrowAction = "remind-tomorrow"
    private static let refreshInterval: TimeInterval = 6 * 60 * 60

    /// The page a notice of this kind is about; nil when it opens a bill or just the app.
    static func webPath(kind: String) -> String? {
        switch kind {
        case "budget": return "/budgets"
        case "stale-import": return "/import"
        case "low-balance": return "/forecast"
        case "pillar3a": return "/pillar-3a"
        case "cancel-by": return "/recurring"
        default: return nil
        }
    }

    /// The buttons on a bill's notification.
    static func registerCategories() {
        let copy = UNNotificationAction(
            identifier: copyIbanAction,
            title: "Copy IBAN",
            // In the foreground: the pasteboard cannot be written reliably from the background.
            options: [.foreground, .authenticationRequired]
        )
        let tomorrow = UNNotificationAction(identifier: tomorrowAction, title: "Remind me tomorrow", options: [])
        UNUserNotificationCenter.current().setNotificationCategories([
            UNNotificationCategory(identifier: billIbanCategory, actions: [copy, tomorrow], intentIdentifiers: []),
            UNNotificationCategory(identifier: billCategory, actions: [tomorrow], intentIdentifiers: []),
        ])
    }

    nonisolated static func category(billId: String?, iban: String?) -> String? {
        guard billId != nil else { return nil }
        return iban == nil ? billCategory : billIbanCategory
    }

    nonisolated static func snoozeIdentifier(billId: String) -> String {
        snoozePrefix + billId
    }

    /// The pending snoozes of bills that are not open any more.
    nonisolated static func staleSnoozes(_ pending: [String], openBillIds: [String]) -> [String] {
        let open = Set(openBillIds.map { snoozeIdentifier(billId: $0) })
        return pending.filter { $0.hasPrefix(snoozePrefix) && !open.contains($0) }
    }

    nonisolated static func snoozeBody(billName: String?) -> String {
        "Remember to pay \(billName ?? "a bill")."
    }

    nonisolated static func badgeCount(overdue: Int, preferences: ReminderPreferences) -> Int {
        preferences.enabled && preferences.billOverdue ? max(overdue, 0) : 0
    }

    /// Shows the number of overdue bills on the app icon.
    static func updateBadge(overdue: Int) async {
        await setBadge(badgeCount(overdue: overdue, preferences: SDKClient.shared.reminderPreferences))
    }

    private static func setBadge(_ count: Int) async {
        do {
            try await UNUserNotificationCenter.current().setBadgeCount(count)
        } catch {
            // Not allowed to show a badge: nothing to do.
        }
    }

    /// Puts a bill's reminder off until tomorrow; doing it again replaces it.
    static func snooze(billId: String, billName: String?, iban: String?) async {
        await add(
            id: snoozeIdentifier(billId: billId),
            title: "Bill to pay",
            body: snoozeBody(billName: billName),
            billId: billId,
            billName: billName,
            iban: iban,
            path: nil,
            at: SDKClient.shared.tomorrowsReminderDate(),
            to: UNUserNotificationCenter.current()
        )
    }

    /// Whether the system lets the app notify. Asks the user the first time when `request` is set.
    static func authorized(request: Bool) async -> Bool {
        let center = UNUserNotificationCenter.current()
        let status = await center.notificationSettings().authorizationStatus
        switch status {
        case .authorized, .provisional, .ephemeral:
            return true
        case .notDetermined:
            guard request else { return false }
            return (try? await center.requestAuthorization(options: [.alert, .sound, .badge])) ?? false
        default:
            return false
        }
    }

    /// Checks the server once and brings the device's notifications up to date.
    static func sync() async {
        let client = SDKClient.shared
        let preferences = client.reminderPreferences
        guard preferences.enabled else {
            cancelAll()
            return
        }
        scheduleBackgroundRefresh()
        // At once: the check below may not get through.
        if !preferences.billOverdue { await setBadge(0) }
        guard await authorized(request: false) else {
            client.forgetPendingReminders()
            return
        }
        let plan: ReminderSchedule
        do {
            plan = try await client.planReminders()
        } catch {
            // Offline or signed out: what is scheduled stays, the next refresh tries again.
            return
        }
        let center = UNUserNotificationCenter.current()
        // Before posting: a notice without a trigger can still be listed as pending right after it is added.
        let pending = await center.pendingNotificationRequests().map(\.identifier)
        center.removePendingNotificationRequests(withIdentifiers: pending.filter { $0.hasPrefix(scheduledPrefix) })
        if let openBillIds = plan.openBillIds {
            center.removePendingNotificationRequests(withIdentifiers: staleSnoozes(pending, openBillIds: openBillIds))
            await updateBadge(overdue: plan.overdueBills)
        }
        for notice in plan.now {
            await add(
                id: notice.id,
                title: notice.title,
                body: notice.body,
                billId: notice.billId,
                billName: notice.billName,
                iban: notice.creditorIban,
                path: webPath(kind: notice.kind),
                at: nil,
                to: center
            )
        }
        client.markRemindersShown(plan.now.map(\.id))

        let formats = Formats(localeTag: Locale.current.identifier)
        for reminder in plan.scheduled {
            let who = reminder.creditorName ?? reminder.invoiceNumber ?? "A bill"
            let label = reminder.remaining.map { "\(who) (\(formats.money($0, reminder.currency)))" } ?? who
            let today = reminder.daysBefore == 0
            await add(
                id: reminder.id,
                title: today ? "Bill due today" : "Bill due soon",
                body: today ? "\(label) is due today." : "\(label) is due on \(formats.date(reminder.dueDate)).",
                billId: reminder.billId,
                billName: reminder.creditorName ?? reminder.invoiceNumber,
                iban: reminder.creditorIban,
                path: nil,
                at: reminder.fireAt,
                to: center
            )
        }
    }

    private static func add(
        id: String,
        title: String,
        body: String,
        billId: String?,
        billName: String?,
        iban: String?,
        path: String?,
        at date: Date?,
        to center: UNUserNotificationCenter
    ) async {
        let content = UNMutableNotificationContent()
        content.title = title
        content.body = body
        content.sound = .default
        var info: [String: String] = [:]
        if let billId { info["billId"] = billId }
        if let billName { info["billName"] = billName }
        if let iban { info["iban"] = iban }
        if let path { info["path"] = path }
        content.userInfo = info
        if let buttons = category(billId: billId, iban: iban) { content.categoryIdentifier = buttons }
        var trigger: UNNotificationTrigger?
        if let date {
            let interval = date.timeIntervalSinceNow
            guard interval > 1 else { return }
            trigger = UNTimeIntervalNotificationTrigger(timeInterval: interval, repeats: false)
        }
        do {
            try await center.add(UNNotificationRequest(identifier: id, content: content, trigger: trigger))
        } catch {
            // The system refused (not authorized any more, or too many pending): nothing to do.
        }
    }

    /// Removes what is scheduled and stops the background refresh.
    static func cancelAll() {
        SDKClient.shared.forgetPendingReminders()
        UNUserNotificationCenter.current().getPendingNotificationRequests { requests in
            let ids = requests.map(\.identifier).filter { $0.hasPrefix(scheduledPrefix) || $0.hasPrefix(snoozePrefix) }
            UNUserNotificationCenter.current().removePendingNotificationRequests(withIdentifiers: ids)
        }
        Task { await setBadge(0) }
        BGTaskScheduler.shared.cancel(taskRequestWithIdentifier: taskIdentifier)
    }

    static func scheduleBackgroundRefresh() {
        let request = BGAppRefreshTaskRequest(identifier: taskIdentifier)
        request.earliestBeginDate = Date(timeIntervalSinceNow: refreshInterval)
        do {
            try BGTaskScheduler.shared.submit(request)
        } catch {
            // Not available (simulator, background refresh switched off): reminders then update when the app opens.
        }
    }

    /// The body of the background refresh task.
    static func backgroundRefresh() async {
        await sync()
    }
}

/// The IBAN of "Copy IBAN", held until the app is active.
@MainActor
enum ReminderClipboard {
    private static var waiting: String?

    static func copy(_ iban: String) {
        waiting = iban
        copyWaiting()
    }

    static func copyWaiting() {
        guard let iban = waiting, UIApplication.shared.applicationState == .active else { return }
        UIPasteboard.general.string = iban
        waiting = nil
    }
}

/// Shows reminders while the app is open and opens what a tapped reminder is about.
final class AppDelegate: NSObject, UIApplicationDelegate, UNUserNotificationCenterDelegate {
    func application(
        _ application: UIApplication,
        didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]? = nil
    ) -> Bool {
        UNUserNotificationCenter.current().delegate = self
        ReminderScheduler.registerCategories()
        return true
    }

    nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter,
        willPresent notification: UNNotification
    ) async -> UNNotificationPresentationOptions {
        [.banner, .list, .sound]
    }

    nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter,
        didReceive response: UNNotificationResponse
    ) async {
        let info = response.notification.request.content.userInfo
        let billId = info["billId"] as? String
        let path = info["path"] as? String
        let billName = info["billName"] as? String
        let iban = info["iban"] as? String
        let action = response.actionIdentifier
        if action == ReminderScheduler.tomorrowAction {
            if let billId {
                await ReminderScheduler.snooze(billId: billId, billName: billName, iban: iban)
            }
            return
        }
        await MainActor.run {
            if action == ReminderScheduler.copyIbanAction, let iban {
                ReminderClipboard.copy(iban)
            }
            if let billId {
                NotificationCenter.default.post(name: ReminderScheduler.openBill, object: billId)
            } else if let path {
                NotificationCenter.default.post(name: ReminderScheduler.openPage, object: path)
            }
        }
    }
}
