import Observation
import SwiftUI

/// App-wide state: which server, who is signed in, and their session details.
@MainActor
@Observable
final class AppModel {
    private(set) var status: SessionStatus?
    private(set) var session: SessionDetails?
    /// A PDF or picture shared into the app that the new-bill screen has not taken yet.
    private(set) var sharedBill: SharedBill?
    /// A bank statement shared into the app that the import screen has not taken yet.
    private(set) var sharedStatement: SharedStatement?
    /// Why something shared into the app was not taken.
    var shareProblem: String?
    /// False while the app switcher or Control Centre is in front.
    var sceneActive = true
    /// What the Focus filter says, read from the device at once: amounts must not flash up.
    private(set) var focusHidesAmounts = HideAmountsFocusFilter.stored
    /// The eye button showed the amounts that only the Focus filter hides.
    private(set) var showsDespiteFocus = false

    let router = Router()

    @ObservationIgnored private let client = SDKClient.shared
    @ObservationIgnored private var watcher: Task<Void, Never>?
    @ObservationIgnored private var savingBlur = false
    @ObservationIgnored private var opened: [URL] = []

    var formats: Formats {
        Formats(
            localeTag: session?.preferences.locale ?? "en-GB",
            hideAmounts: hidesAmounts(sceneActive: sceneActive)
        )
    }

    /// What the eye button shows: like `formats`, but without hiding for the app switcher.
    var amountsHidden: Bool { hidesAmounts(sceneActive: true) }

    // Until the session answered, what the server said last: amounts must not flash up.
    private var blurPreference: Bool { session?.preferences.blurAmounts ?? client.hideAmounts }

    private func hidesAmounts(sceneActive: Bool) -> Bool {
        AmountHiding.hidden(
            preference: blurPreference,
            focus: focusHidesAmounts,
            overridden: showsDespiteFocus,
            sceneActive: sceneActive
        )
    }

    /// A change of the Focus filter ends what the eye button showed despite it.
    func focusChanged(_ hides: Bool = HideAmountsFocusFilter.stored) {
        guard hides != focusHidesAmounts else { return }
        focusHidesAmounts = hides
        showsDespiteFocus = false
    }

    /// Notices a Focus filter that changed while the app was not running.
    func refreshFocusFilter() async {
        let hides = await HideAmountsFocusFilter.active()
        let changed = hides != HideAmountsFocusFilter.stored
        HideAmountsFocusFilter.stored = hides
        focusChanged(hides)
        if changed { await WidgetFeed.shared.hideAmountsChanged() }
    }

    func start() {
        guard watcher == nil else { return }
        Task { await refreshFocusFilter() }
        watcher = Task {
            await SDKClient.shared.watchStatus { [weak self] status in
                self?.apply(status)
            }
        }
        Task {
            await SDKClient.shared.watchPayments { payments, sent in
                WaitingPayments.shared.update(payments, sent: sent)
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
        updateSpotlight(status)
        if isSignedIn {
            if !wasSignedIn {
                Task {
                    await client.waitingPayments()
                    await startFromCopy()
                    await refreshSession()
                }
                showSharedBill()
                showSharedStatement()
            }
        } else {
            session = nil
            showsDespiteFocus = false
            router.paths = [:]
            router.payment = nil
            router.tab = .overview
        }
        Task { await WidgetFeed.shared.forgetOthers() }
    }

    // MARK: Spotlight

    private func updateSpotlight(_ status: SessionStatus) {
        switch status {
        case let .signedIn(serverURL, user): SpotlightIndex.shared.signedIn(owner: "\(serverURL)|\(user.id)")
        case .signedOut: SpotlightIndex.shared.sessionEnded()
        case .noServer: SpotlightIndex.shared.reset()
        }
    }

    /// A result of the phone's search was tapped. Before the session status arrived this works too:
    /// only a signed-out status resets the router.
    func openSpotlightResult(_ identifier: String) {
        guard let target = SpotlightTarget(identifier: identifier) else { return }
        switch target {
        case let .bill(id): router.openBill(id)
        case let .payee(name): router.openPayments(matching: name)
        }
    }

    // MARK: Sharing into the app

    /// "Share" or "Open with" handed the app a file, or a widget was tapped. Several files arrive one after the other.
    func open(_ url: URL) {
        if let link = WidgetLink(url: url) {
            open(link)
            return
        }
        guard url.isFileURL else { return }
        opened.append(url)
        guard opened.count == 1 else { return }
        Task {
            try? await Task.sleep(for: .milliseconds(300))
            let urls = opened
            opened = []
            await take(urls)
        }
    }

    private func open(_ link: WidgetLink) {
        if case let .bill(id) = link {
            router.openBill(id)
        } else {
            router.follow(webPath: link.webPath)
        }
    }

    private func take(_ urls: [URL]) async {
        defer { SharedBillFile.discard(urls) }
        guard urls.count == 1, let url = urls.first else {
            shareProblem = "Share one file at a time."
            return
        }
        do {
            // Off the main actor: a file from a cloud folder may have to be downloaded first.
            let data = try await Task.detached { try SharedBillFile.read(url) }.value
            let name = url.lastPathComponent
            if data.isEmpty { throw BillDocumentError(message: "The file is empty.") }
            switch SharedFileKind.of(data: data, name: name) {
            case .bill:
                let document = try await BillDocumentFile.prepare(data: data, name: name)
                sharedBill = SharedBill(document: document)
                showSharedBill()
            case .statement:
                sharedStatement = SharedStatement(file: ImportPickedFile(name: name, data: data))
                showSharedStatement()
            case .unsupported:
                shareProblem = SharedFileKind.unsupportedMessage
            }
        } catch let error as BillDocumentError {
            shareProblem = error.message
        } catch {
            shareProblem = "The file could not be read."
        }
    }

    /// Opens the new-bill screen for the waiting file; before sign-in it waits.
    private func showSharedBill() {
        guard isSignedIn, let sharedBill else { return }
        router.openSharedBill(sharedBill.id)
    }

    /// Hands the waiting file to the screen that sends it.
    func takeSharedBill(_ id: UUID) -> SharedBill? {
        guard let bill = sharedBill, bill.id == id else { return nil }
        sharedBill = nil
        return bill
    }

    /// Puts a file back that could not be sent without a session, unless a newer one arrived.
    func keepSharedBill(_ bill: SharedBill) {
        if sharedBill == nil { sharedBill = bill }
    }

    /// Opens the import screen for the waiting statement; before sign-in it waits.
    private func showSharedStatement() {
        guard isSignedIn, let sharedStatement else { return }
        router.openSharedStatement(sharedStatement.id)
    }

    /// Hands the waiting statement to the import screen.
    func takeSharedStatement(_ id: UUID) -> SharedStatement? {
        guard let statement = sharedStatement, statement.id == id else { return nil }
        sharedStatement = nil
        return statement
    }

    /// Puts a statement back that did not get through, unless a newer one arrived.
    func keepSharedStatement(_ statement: SharedStatement) {
        if sharedStatement == nil { sharedStatement = statement }
    }

    var isSignedIn: Bool {
        if case .signedIn = status { return true }
        return false
    }

    /// The user's formats and what they hide, before the server answered or without it.
    private func startFromCopy() async {
        let copy = await client.sessionCopy()
        if session == nil, isSignedIn { session = copy }
    }

    /// Fetches user, preferences and the overdue count again; a failure keeps what is there. A server that answers
    /// also gets the payments that wait for it.
    func refreshSession() async {
        guard isSignedIn else { return }
        do {
            let fetched = try await client.session()
            session = fetched
            // Signed out while it was on its way: the badge is cleared already.
            if isSignedIn { await ReminderScheduler.updateBadge(overdue: fetched.overdueBills) }
            await client.sendPayments()
            await client.preparePaymentForm()
        } catch {
            // Offline or signed out meanwhile: the screens say so themselves.
        }
    }

    /// Hides or shows amounts at once, like the web's header button; a failed save puts them back.
    /// Returns what to tell the user when it could not be saved. Amounts that only the Focus filter
    /// hides are shown on this device without changing the preference.
    func setBlurAmounts(_ blur: Bool) async -> String? {
        guard !savingBlur else { return nil }
        let previousOverride = showsDespiteFocus
        let tap = AmountHiding.tap(
            hide: blur,
            preference: blurPreference,
            focus: focusHidesAmounts,
            overridden: showsDespiteFocus
        )
        showsDespiteFocus = tap.overridden
        guard tap.savesPreference else { return nil }
        savingBlur = true
        defer { savingBlur = false }
        session?.preferences.blurAmounts = blur
        do {
            try await client.setBlurAmounts(blur)
        } catch {
            session?.preferences.blurAmounts = !blur
            showsDespiteFocus = previousOverride
            return (error as? KeptError)?.message
        }
        await refreshSession()
        // Scheduled notifications carry the amounts they were written with.
        Task { await ReminderScheduler.sync() }
        return nil
    }

    func logout() async {
        SpotlightIndex.shared.reset()
        forgetFiles()
        ReminderScheduler.cancelAll()
        await client.logout()
    }

    func disconnect() {
        SpotlightIndex.shared.reset()
        forgetFiles()
        ReminderScheduler.cancelAll()
        client.disconnect()
    }

    /// What belongs to the user who leaves: shared files still waiting and the exports in the cache.
    private func forgetFiles() {
        sharedBill = nil
        sharedStatement = nil
        Exports.clear()
    }
}
