import AppIntents
import CoreSpotlight
import SwiftUI
import UIKit

@main
struct KeptApp: App {
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var delegate
    @State private var model: AppModel
    @Environment(\.scenePhase) private var scenePhase

    init() {
        let model = AppModel()
        _model = State(initialValue: model)
        // Before any intent runs, also when it launched the app.
        let router = model.router
        AppDependencyManager.shared.add(dependency: router)
    }

    var body: some Scene {
        WindowGroup {
            RootView()
                .environment(model)
                .environment(model.router)
                .environment(\.formats, model.formats)
                .environment(\.session, model.session)
                .task { model.start() }
                .onReceive(NotificationCenter.default.publisher(for: ReminderScheduler.openBill)) { note in
                    if let id = note.object as? String { model.router.openBill(id) }
                }
                .onReceive(NotificationCenter.default.publisher(for: ReminderScheduler.openPage)) { note in
                    if let path = note.object as? String { model.router.openFromReminder(webPath: path) }
                }
                .onReceive(NotificationCenter.default.publisher(for: UIApplication.didBecomeActiveNotification)) { _ in
                    ReminderClipboard.copyWaiting()
                }
                .onOpenURL { url in model.open(url) }
                .onReceive(NotificationCenter.default.publisher(for: HideAmountsFocusFilter.changed)) { _ in
                    model.focusChanged()
                }
                .onContinueUserActivity(CSSearchableItemActionType) { activity in
                    if let id = activity.userInfo?[CSSearchableItemActivityIdentifier] as? String {
                        model.openSpotlightResult(id)
                    }
                }
        }
        .onChange(of: scenePhase) { _, phase in
            // On a Mac a window behind another one is not active either, and there is no app switcher picture.
            model.sceneActive = phase == .active || ProcessInfo.processInfo.isiOSAppOnMac
            if phase == .active {
                Task { await model.refreshFocusFilter() }
                Task { await SDKClient.shared.sendCardPayments() }
                Task {
                    await model.refreshSession()
                    SpotlightIndex.shared.refreshIfDue()
                    await ReminderScheduler.sync()
                }
            }
            if phase == .background {
                WidgetFeed.appLeft()
                Task { await LogApplePayIntent.askForBackgroundTime() }
            }
        }
        .backgroundTask(.appRefresh(ReminderScheduler.taskIdentifier)) {
            await ReminderScheduler.backgroundRefresh()
            await SDKClient.shared.sendCardPayments()
            await WidgetFeed.shared.backgroundRefresh()
            await LogApplePayIntent.askForBackgroundTime()
        }
    }
}
