import Foundation
@preconcurrency import shared

/// The one place that talks to the Kotlin `shared` framework. Everything it hands out is a plain
/// `Sendable` Swift value, so Kotlin objects never cross actors or reach a view.
final class SDKClient: @unchecked Sendable {
    static let shared = SDKClient()

    private let sdk: KeptSdk
    let appVersion: String

    private init() {
        let version = Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "dev"
        appVersion = version
        sdk = KeptSdk(
            secure: KeychainStore(),
            prefs: DefaultsStore(),
            files: EncryptedFiles(),
            waiting: EncryptedFiles.waiting(),
            userAgent: "Kept-iOS/\(version)"
        )
    }

    // MARK: Session

    var serverURL: String? { sdk.serverUrl }
    var insecure: Bool { sdk.insecure }
    /// "Blur amounts" as the server last said it, for what shows before the session answered.
    var hideAmounts: Bool { sdk.hideAmounts }
    /// False since a request found no server, until one gets an answer: a copy can then be shown right away.
    var reachable: Bool { sdk.reachable }

    /// The id of the user who is signed in right now.
    var userId: String? { sdk.userId }

    /// Takes the amounts out of a sentence the server wrote.
    func maskAmounts(_ text: String) -> String {
        sdk.maskAmounts(text: text)
    }

    func watchStatus(deliver: @MainActor @Sendable (SessionStatus) -> Void) async {
        for await state in sdk.state {
            let status = Self.status(state)
            await deliver(status)
        }
    }

    private static func status(_ state: SessionState) -> SessionStatus {
        switch onEnum(of: state) {
        case .noServer:
            return .noServer
        case let .signedOut(out):
            return .signedOut(serverURL: out.serverUrl, expired: out.expired)
        case let .signedIn(signedIn):
            let user = signedIn.user
            return .signedIn(
                serverURL: signedIn.serverUrl,
                user: SignedInUser(id: user.id, username: user.username, displayName: user.displayName, role: user.role)
            )
        }
    }

    func connect(_ address: String) async throws -> ServerDetails {
        try await call {
            let info = try await self.sdk.connect(address: address)
            return self.details(info)
        }
    }

    /// What the connected server says about itself, asked anew: it may have been updated.
    func serverDetails() async throws -> ServerDetails {
        try await call {
            let info = try await self.sdk.serverInfo()
            return self.details(info)
        }
    }

    private func details(_ info: ServerInfo) -> ServerDetails {
        let outdated: ServerDetails.Outdated?
        switch info.outdated(appVersion: appVersion) {
        case .app: outdated = .app
        case .server: outdated = .server
        default: outdated = nil
        }
        return ServerDetails(version: info.version, setupRequired: info.setupRequired, outdated: outdated)
    }

    func disconnect() {
        sdk.disconnect()
    }

    func login(username: String, password: String) async throws -> LoginOutcome {
        try await call {
            let step = try await self.sdk.login(username: username, password: password)
            switch onEnum(of: step) {
            case .done:
                return .done
            case let .codeRequired(required):
                return .codeRequired(totp: required.totp)
            }
        }
    }

    func verify(code: String) async throws {
        try await call {
            _ = try await self.sdk.verifyCode(code: code)
        }
    }

    func cancelSecondFactor() {
        sdk.cancelSecondFactor()
    }

    /// The scheme of the address the server's sign-in page sends the browser to when it is done.
    static let browserCallbackScheme = "ch.orellbuehler.kept"

    /// Starts a sign-in on the server's own login page; the address to open in a browser.
    func startBrowserSignIn() async throws -> URL {
        let address = try await call { try await self.sdk.startBrowserSignIn() }
        guard let url = URL(string: address) else { throw KeptError.unreadable }
        return url
    }

    /// After the browser came back to `callback`: fetches the session for what was approved there.
    func finishBrowserSignIn(callback: URL) async throws {
        let address = callback.absoluteString
        try await call {
            _ = try await self.sdk.finishBrowserSignIn(callbackUrl: address)
        }
    }

    func cancelBrowserSignIn() {
        sdk.cancelBrowserSignIn()
    }

    func logout() async {
        do {
            try await sdk.logout()
        } catch {
            // logout() only fails when cancelled; the device is signed out either way.
        }
    }

    func session() async throws -> SessionDetails {
        let owner = userId
        let json = try await call { try await self.sdk.sessionJson() }
        let session = try Self.decode(SessionDetails.self, from: Data(json.utf8))
        await WidgetFeed.shared.take(session.preferences, of: owner)
        return session
    }

    /// What `session()` last answered, for a start before the server did or without it. `today` is empty.
    func sessionCopy() async -> SessionDetails? {
        guard let json = try? await sdk.sessionCopyJson() else { return nil }
        return try? Self.decode(SessionDetails.self, from: Data(json.utf8))
    }

    // MARK: Pages

    /// A page's data, decoded: `path` as in the server's registry ("bills", "accounts/<id>"),
    /// `query` as the web page reads it. Throws `KeptError` with `.redirect` when the page moved.
    func page<T: Decodable & Sendable>(
        _ path: String,
        query: [String: String] = [:],
        as type: T.Type = T.self
    ) async throws -> T {
        let owner = userId
        let json: String = try await call {
            let response = try await self.sdk.page(path: path, query: query)
            if let json = response.json { return json }
            throw KeptError(kind: .redirect, message: "The page moved.", redirect: response.redirect ?? "/")
        }
        let data = Data(json.utf8)
        if WidgetFeed.reads(path) { await WidgetFeed.shared.take(path, json: data, of: owner) }
        return try Self.decode(T.self, from: data)
    }

    /// What this device kept of a page that was asked for the same way before; nil when there is nothing, or
    /// nothing this version of the app can read.
    func pageCopy<T: Decodable & Sendable>(
        _ path: String,
        query: [String: String] = [:],
        as type: T.Type = T.self
    ) async -> SavedPage<T>? {
        guard let copy = try? await sdk.copies.page(path: path, query: query),
              let value = try? Self.decode(T.self, from: Data(copy.json.utf8))
        else { return nil }
        let loadedAt = Date(timeIntervalSince1970: TimeInterval(copy.loadedAtEpochMillis) / 1000)
        return SavedPage(value: value, loadedAt: loadedAt)
    }

    /// Runs a page's form action. A refused form is a normal result with `ok == false`;
    /// everything else that goes wrong throws.
    func action(
        _ path: String,
        _ action: String,
        form: FormFields = FormFields(),
        query: [String: String] = [:]
    ) async throws -> ActionResult {
        let result: ActionResult = try await call {
            let response = try await self.sdk.action(
                path: path,
                action: action,
                form: Self.body(form),
                query: query
            )
            return Self.result(response)
        }
        if result.ok { await WidgetFeed.shared.saved() }
        return result
    }

    private static func result(_ response: ActionResponse) -> ActionResult {
        ActionResult(
            ok: response.ok,
            message: response.message,
            fieldErrors: response.fieldErrors,
            json: Data(response.json.utf8),
            redirect: response.redirect,
            waiting: response.waiting
        )
    }

    private static func body(_ form: FormFields) -> FormBody {
        let body = FormBody()
        for field in form.fields {
            _ = body.add(name: field.name, value: field.value)
        }
        for file in form.files {
            _ = body.file(
                name: file.field,
                fileName: file.name,
                contentType: file.contentType,
                base64: file.data.base64EncodedString()
            )
        }
        return body
    }

    /// Hides amounts on screen or shows them again: the preference the web's header button sets.
    func setBlurAmounts(_ blur: Bool) async throws {
        try await call { try await self.sdk.setBlurAmounts(blur: blur) }
        await WidgetFeed.shared.hideAmountsChanged()
    }

    /// A file the web serves: "bills/<id>/document", "reports/<kind>", "institutions/<id>/logo".
    func download(_ path: String, query: [String: String] = [:]) async throws -> DownloadedFile {
        try await call {
            let file = try await self.sdk.download(path: path, query: query)
            return DownloadedFile(data: file.toNSData() as Data, contentType: file.contentType, fileName: file.fileName)
        }
    }

    /// A file the server makes from a form: "bills/pay/file". A refusal throws, with the server's reason.
    func createFile(_ path: String, form: FormFields) async throws -> DownloadedFile {
        try await call {
            let file = try await self.sdk.createFile(path: path, form: Self.body(form))
            return DownloadedFile(data: file.toNSData() as Data, contentType: file.contentType, fileName: file.fileName)
        }
    }

    /// `download` for a file too large to hold in memory: written into `directory` while it arrives.
    func downloadToFile(_ path: String, query: [String: String] = [:], directory: URL) async throws -> SavedFile {
        let folder = directory.path
        return try await call {
            let file = try await self.sdk.downloadToFile(path: path, query: query, directory: folder)
            return SavedFile(url: URL(fileURLWithPath: file.path), contentType: file.contentType, fileName: file.fileName)
        }
    }

    /// One of the JSON endpoints behind `/endpoints/`; a body makes it a POST.
    func endpoint<T: Decodable & Sendable>(
        _ path: String,
        query: [String: String] = [:],
        jsonBody: Data? = nil,
        as type: T.Type = T.self
    ) async throws -> T {
        let body = jsonBody.flatMap { String(data: $0, encoding: .utf8) }
        let json = try await call { try await self.sdk.endpoint(path: path, query: query, jsonBody: body) }
        return try Self.decode(T.self, from: Data(json.utf8))
    }

    // MARK: Payments that wait for the server

    /// Adds a new payment, or `replaces` a waiting one that was edited. Out of reach of the server it waits on this
    /// device (`ActionResult.waiting`).
    func addPayment(
        _ form: FormFields,
        accountId: String,
        accountName: String,
        currency: String,
        replaces: String? = nil
    ) async throws -> ActionResult {
        let result: ActionResult = try await call {
            let response = try await self.sdk.paymentQueue.add(
                accountId: accountId,
                accountName: accountName,
                currency: currency,
                form: Self.body(form),
                replaces: replaces
            )
            return Self.result(response)
        }
        if result.ok, !result.waiting { await WidgetFeed.shared.saved() }
        return result
    }

    /// Keeps a payment by card on the device and sends it. Nil when the server has it, else what waits.
    /// `amount` is what the phone wrote, in the format of its region.
    func logCardPayment(amount: String, merchant: String, date: String, account: KeptAccountEntity) async throws -> WaitingPayment? {
        let region = Locale.current
        let waiting: WaitingPayment? = try await call {
            let payment = try await self.sdk.paymentQueue.logCard(
                accountId: account.id,
                accountName: account.name,
                currency: account.currency,
                amount: amount,
                merchant: merchant,
                date: date,
                localSymbol: region.currencySymbol,
                localCurrency: region.currency?.identifier
            )
            return payment.map(Self.waiting)
        }
        if waiting == nil { await WidgetFeed.shared.saved() }
        return waiting
    }

    /// What the server does not have yet, the oldest first, and how many got through later so far; again at every change.
    func watchPayments(deliver: @MainActor @Sendable ([WaitingPayment], Int) -> Void) async {
        var before = 0
        for await state in sdk.paymentQueue.state {
            let payments = state.payments.map(Self.waiting)
            let sent = Int(state.sent)
            if sent > before { await WidgetFeed.shared.saved() }
            before = sent
            await deliver(payments, sent)
        }
    }

    @discardableResult
    func waitingPayments() async -> [WaitingPayment] {
        let payments = try? await sdk.paymentQueue.list()
        return (payments ?? []).map(Self.waiting)
    }

    func sendPayments() async {
        // Only a cancelled task throws here; what was not sent keeps waiting.
        try? await sdk.paymentQueue.send()
    }

    func removePayment(_ id: String) async {
        try? await sdk.paymentQueue.remove(id: id)
    }

    /// Keeps what the form of a new payment offers, so that it opens without a connection.
    func preparePaymentForm() async {
        try? await sdk.paymentQueue.prepareForm()
    }

    private static func waiting(_ payment: QueuedPayment) -> WaitingPayment {
        WaitingPayment(
            id: payment.id,
            accountId: payment.accountId,
            accountName: payment.accountName,
            currency: payment.currency,
            fields: payment.fields,
            title: payment.title,
            date: payment.date,
            minor: payment.minor?.int64Value,
            paid: payment.paid,
            problem: payment.problem
        )
    }

    // MARK: Reminders

    var reminderPreferences: ReminderPreferences {
        get {
            let settings = sdk.reminders.settings
            return ReminderPreferences(
                enabled: settings.enabled,
                billDue: settings.billDue,
                billDueDays: Int(settings.billDueDays),
                billOverdue: settings.billOverdue,
                budget: settings.budget,
                budgetPercent: Int(settings.budgetPercent),
                staleImport: settings.staleImport,
                staleImportDays: Int(settings.staleImportDays),
                hour: Int(settings.hour),
                lowBalance: settings.lowBalance,
                pillar3a: settings.pillar3a,
                cancelBy: settings.cancelBy,
                cancelByDays: Int(settings.cancelByDays)
            )
        }
        set {
            sdk.reminders.settings = ReminderSettings(
                enabled: newValue.enabled,
                billDue: newValue.billDue,
                billDueDays: Int32(newValue.billDueDays),
                billOverdue: newValue.billOverdue,
                budget: newValue.budget,
                budgetPercent: Int32(newValue.budgetPercent),
                staleImport: newValue.staleImport,
                staleImportDays: Int32(newValue.staleImportDays),
                hour: Int32(newValue.hour),
                lowBalance: newValue.lowBalance,
                pillar3a: newValue.pillar3a,
                cancelBy: newValue.cancelBy,
                cancelByDays: Int32(newValue.cancelByDays)
            )
        }
    }

    /// Whether to offer reminders with an open bill: until they were switched on once or turned down.
    var reminderOfferDue: Bool { sdk.reminders.offerDue }

    func turnDownReminderOffer() {
        sdk.reminders.answerOffer()
    }

    /// Asks the server what is due and works out what to notify about; empty when reminders are off.
    func planReminders() async throws -> ReminderSchedule {
        try await call {
            let plan = try await self.sdk.reminders.plan(
                nowEpochSeconds: Int64(Date().timeIntervalSince1970),
                timeZoneId: TimeZone.current.identifier
            )
            let now = plan.now.map { notice in
                ReminderNotification(
                    id: notice.key,
                    kind: notice.kind,
                    title: notice.title,
                    body: notice.body,
                    billId: notice.billId,
                    billName: notice.billName,
                    creditorIban: notice.creditorIban,
                    fireAt: nil
                )
            }
            let scheduled = plan.scheduled.map { reminder in
                ScheduledBillReminder(
                    id: reminder.id,
                    billId: reminder.bill.id,
                    creditorName: reminder.bill.creditorName,
                    invoiceNumber: reminder.bill.invoiceNumber,
                    remaining: reminder.bill.remaining?.int64Value,
                    currency: reminder.bill.currency,
                    dueDate: reminder.bill.dueDate,
                    creditorIban: reminder.bill.creditorIban,
                    daysBefore: Int(reminder.daysBefore),
                    fireAt: Date(timeIntervalSince1970: TimeInterval(reminder.fireAtEpochSeconds))
                )
            }
            return ReminderSchedule(
                now: now,
                scheduled: scheduled,
                openBillIds: plan.openBillIds,
                overdueBills: Int(plan.overdueBills)
            )
        }
    }

    /// Tomorrow at the reminder hour of the settings.
    func tomorrowsReminderDate() -> Date {
        let seconds = sdk.reminders.tomorrowEpochSeconds(
            nowEpochSeconds: Int64(Date().timeIntervalSince1970),
            timeZoneId: TimeZone.current.identifier
        )
        return Date(timeIntervalSince1970: TimeInterval(seconds))
    }

    func markRemindersShown(_ keys: [String]) {
        sdk.reminders.markShown(keys: keys)
    }

    /// Nothing still pending will reach the user: cancelled, or notifications are not permitted.
    func forgetPendingReminders() {
        sdk.reminders.forgetPending(nowEpochSeconds: Int64(Date().timeIntervalSince1970))
    }

    // MARK: Helpers

    private func call<T>(_ body: () async throws -> T) async throws -> T {
        do {
            return try await body()
        } catch let error as KeptError {
            throw error
        } catch is CancellationError {
            throw CancellationError()
        } catch {
            throw Self.map(error)
        }
    }

    private static func map(_ error: Error) -> KeptError {
        guard let exception = (error as NSError).kotlinException as? KeptException else {
            return KeptError(kind: .server, message: error.localizedDescription)
        }
        let kind: KeptError.Kind
        switch exception.kind {
        case .network: kind = .network
        case .notKept: kind = .notKept
        case .unauthorized: kind = .unauthorized
        case .forbidden: kind = .forbidden
        case .notFound: kind = .notFound
        case .rateLimited: kind = .rateLimited
        case .rejected: kind = .rejected
        default: kind = .server
        }
        return KeptError(
            kind: kind,
            message: exception.message ?? "The request failed.",
            status: Int(exception.status),
            retryAfterSeconds: exception.retryAfterSeconds?.intValue
        )
    }

    private static func decode<T: Decodable>(_ type: T.Type, from data: Data) throws -> T {
        do {
            return try JSONDecoder().decode(T.self, from: data)
        } catch {
            #if DEBUG
                print("decoding \(T.self) failed: \(error)")
            #endif
            throw KeptError.unreadable
        }
    }
}
