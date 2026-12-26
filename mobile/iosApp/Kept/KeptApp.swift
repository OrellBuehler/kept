import AppIntents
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
        }
        .onChange(of: scenePhase) { _, phase in
            if phase == .active {
                Task {
                    await model.refreshSession()
                    await ReminderScheduler.sync()
                }
            }
            if phase == .background { WidgetFeed.appLeft() }
        }
        .backgroundTask(.appRefresh(ReminderScheduler.taskIdentifier)) {
            await ReminderScheduler.backgroundRefresh()
            await WidgetFeed.shared.backgroundRefresh()
        }
    }
}
