import Observation
import SwiftUI

/// App-wide state: which server, who is signed in, and their session details.
@MainActor
@Observable
final class AppModel {
    private(set) var status: SessionStatus?
    private(set) var session: SessionDetails?

    let router = Router()

    @ObservationIgnored private let client = SDKClient.shared
    @ObservationIgnored private var watcher: Task<Void, Never>?
    @ObservationIgnored private var savingBlur = false

    var formats: Formats {
        Formats(
            localeTag: session?.preferences.locale ?? "en-GB",
            // Until the session answered, what the server said last: amounts must not flash up.
            hideAmounts: session?.preferences.blurAmounts ?? client.hideAmounts
        )
    }

    func start() {
        guard watcher == nil else { return }
        watcher = Task {
            await SDKClient.shared.watchStatus { [weak self] status in
                self?.apply(status)
            }
        }
        #if DEBUG
            Task { await screenshotLaunch() }
        #endif
    }

    #if DEBUG
        /// Store screenshots (mobile/scripts/screenshots/ios.sh), debug builds only: the script
        /// names the server, the user and the page as launch arguments. Signs in unless the app
        /// already is signed in, then opens the page.
        private func screenshotLaunch() async {
            let arguments = UserDefaults.standard
            guard let server = arguments.string(forKey: "screenshot_server"),
                  let username = arguments.string(forKey: "screenshot_username"),
                  let password = arguments.string(forKey: "screenshot_password")
            else { return }
            while status == nil {
                try? await Task.sleep(for: .milliseconds(50))
            }
            if !isSignedIn {
                do {
                    _ = try await client.connect(server)
                    guard case .done = try await client.login(username: username, password: password) else {
                        print("screenshots: the account asks for a second factor")
                        return
                    }
                } catch {
                    print("screenshots: sign-in failed")
                    return
                }
                // The statuses of the sign-in arrive one after the other and the earlier ones reset the router.
                while !isSignedIn {
                    try? await Task.sleep(for: .milliseconds(50))
                }
            }
            if let path = arguments.string(forKey: "screenshot_path") {
                router.open(webPath: path)
            }
        }
    #endif

    private func apply(_ status: SessionStatus) {
        let wasSignedIn = isSignedIn
        self.status = status
        if isSignedIn {
            if !wasSignedIn { Task { await refreshSession() } }
        } else {
            session = nil
            router.paths = [:]
            router.tab = .overview
        }
    }

    var isSignedIn: Bool {
        if case .signedIn = status { return true }
        return false
    }

    /// Fetches user, preferences and the overdue count again; a failure keeps what is there.
    func refreshSession() async {
        guard isSignedIn else { return }
        do {
            session = try await client.session()
        } catch {
            // Offline or signed out meanwhile: the screens say so themselves.
        }
    }

    /// Hides or shows amounts at once, like the web's header button; a failed save puts them back.
    /// Returns what to tell the user when it could not be saved.
    func setBlurAmounts(_ blur: Bool) async -> String? {
        guard !savingBlur else { return nil }
        savingBlur = true
        defer { savingBlur = false }
        session?.preferences.blurAmounts = blur
        do {
            try await client.setBlurAmounts(blur)
        } catch {
            session?.preferences.blurAmounts = !blur
            return (error as? KeptError)?.message
        }
        await refreshSession()
        // Scheduled notifications carry the amounts they were written with.
        Task { await ReminderScheduler.sync() }
        return nil
    }

    func logout() async {
        ReminderScheduler.cancelAll()
        await client.logout()
    }

    func disconnect() {
        ReminderScheduler.cancelAll()
        client.disconnect()
    }
}
