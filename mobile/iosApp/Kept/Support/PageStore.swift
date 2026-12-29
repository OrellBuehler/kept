import Foundation
import Observation

/// What a screen shows for the data it loads.
enum LoadState<T: Sendable>: Sendable {
    case loading
    /// `offline`: the server could not be reached.
    case failed(message: String, offline: Bool)
    case ready(T)

    var value: T? {
        if case let .ready(value) = self { return value }
        return nil
    }
}

/// Page data with a long list that the server answers in parts (its `page` query). The app shows the
/// parts below each other and fetches the next one while the user scrolls: end the list with a
/// `LoadMoreRow`.
protocol PagedPage: Sendable {
    /// The last part in this data, from 1.
    var part: Int { get }
    var partCount: Int { get }
    /// This data with the rows of `next` below its own.
    func appending(_ next: Self) -> Self
}

/// The model of a screen: loads one page of `/api/app/v1/pages/`, keeps the last data while it
/// reloads, and runs the page's form actions. While the server is slow or out of reach it shows the
/// copy this device kept, if there is one, and `asOf` says from when.
///
///     @State private var store = PageStore<BillsPage>(path: "bills")
///
/// A refused form fills `formErrors` ("form" holds the errors that belong to no field); anything
/// else that fails lands in `message`, which `PageView` shows as an alert.
@MainActor
@Observable
final class PageStore<T: Decodable & Sendable> {
    private(set) var state: LoadState<T> = .loading
    /// When the page on screen was loaded, for a copy; nil when it came straight from the server.
    private(set) var asOf: Date?
    private(set) var loading = false
    /// True while an action runs: disable the buttons that would start another.
    private(set) var busy = false
    var formErrors: [String: String] = [:]
    /// Something to tell the user once (an error of an action or a failed refresh).
    var message: String?
    /// A web path the page or an action navigates to; `PageView` follows it and clears it.
    var redirect: String?
    /// Counts the data shown so far, so that a `LoadMoreRow` still on screen asks again.
    private(set) var revision = 0
    /// Why the next part of the list could not be fetched.
    private(set) var moreFailed: String?

    let path: String
    /// The query the page is loaded with. Change it and call `load()` (e.g. another month).
    var query: [String: String]

    @ObservationIgnored private let client = SDKClient.shared
    @ObservationIgnored private var loaded = false
    /// Counts the loads, so that a late answer of an older one is dropped.
    @ObservationIgnored private var latest = 0
    /// The query of the data on screen.
    @ObservationIgnored private var shownQuery: [String: String] = [:]

    init(path: String, query: [String: String] = [:]) {
        self.path = path
        self.query = query
    }

    /// Loads once; later calls do nothing. Use it from `.task`.
    func loadIfNeeded() async {
        if !loaded { await load() }
    }

    /// Loads again; data already on screen stays visible meanwhile. A list keeps the parts it has,
    /// unless the query changed.
    func load() async {
        loaded = true
        latest += 1
        let request = latest
        let query = self.query
        loading = true
        let early = Task { await showCopyEarly(request, query: query) }
        defer {
            early.cancel()
            if request == latest { loading = false }
        }
        do {
            var value = try await client.page(path, query: query, as: T.self)
            let parts = query == shownQuery ? paging(state.value).part : 1
            while paging(value).part < parts, let longer = try await adding(to: value, query: query) {
                value = longer
            }
            if request == latest || state.value == nil {
                show(value, query: query)
                asOf = nil
            }
        } catch let error as KeptError {
            if request != latest, state.value != nil { return }
            if error.kind == .redirect {
                redirect = error.redirect
                return
            }
            if error.isOffline, await showCopy(request, query: query) { return }
            guard request == latest else { return }
            // A copy of something that is gone by now, or closed to the user, does not stay on screen.
            let gone = error.kind == .notFound || error.kind == .forbidden
            if state.value != nil, asOf == nil || !gone {
                message = error.message
            } else {
                asOf = nil
                state = .failed(message: error.message, offline: error.isOffline)
            }
        } catch {
            // Cancelled (the view went away, or a newer refresh replaced this one): keep what is there.
        }
    }

    /// With nothing on screen yet the copy steps in after a second; without a server there is no point in waiting.
    private func showCopyEarly(_ request: Int, query: [String: String]) async {
        if client.reachable {
            guard state.value == nil else { return }
            try? await Task.sleep(for: .seconds(1))
            guard state.value == nil else { return }
        }
        await showCopy(request, query: query)
    }

    /// Shows what this device kept of the page as `request` asks for it; false when that is nothing.
    @discardableResult
    private func showCopy(_ request: Int, query: [String: String]) async -> Bool {
        let copy = await client.pageCopy(path, query: query, as: T.self)
        guard let copy, request == latest, !Task.isCancelled else { return false }
        show(copy.value, query: query)
        asOf = copy.loadedAt
        return true
    }

    /// Whether the list has a part that is not on screen yet.
    var hasMore: Bool {
        let shown = paging(state.value)
        return shown.part < shown.count
    }

    /// Fetches the next part of the list. An answer that comes after other data was shown is dropped.
    func loadMore() async {
        guard let value = state.value else { return }
        let started = revision
        moreFailed = nil
        do {
            guard let longer = try await adding(to: value, query: shownQuery) else { return }
            if started == revision { show(longer, query: shownQuery) }
        } catch let error as KeptError {
            if started == revision { moreFailed = error.message }
        } catch {
            // Cancelled (the row scrolled away): it asks again when it is back.
        }
    }

    private func show(_ value: T, query: [String: String]) {
        state = .ready(value)
        shownQuery = query
        moreFailed = nil
        revision += 1
    }

    /// `value` with its next part, or nil when it has none.
    private func adding(to value: T, query: [String: String]) async throws -> T? {
        let shown = paging(value)
        guard shown.part < shown.count, let paged = value as? any PagedPage else { return nil }
        var next = query
        next["page"] = String(shown.part + 1)
        let answer = try await client.page(path, query: next, as: T.self)
        return joined(paged, answer)
    }

    private func joined<Page: PagedPage>(_ page: Page, _ next: T) -> T? {
        guard let next = next as? Page else { return nil }
        return page.appending(next) as? T
    }

    private func paging(_ value: T?) -> (part: Int, count: Int) {
        guard let paged = value as? any PagedPage else { return (1, 1) }
        return (paged.part, paged.partCount)
    }

    /// Runs a form action of this page (or of `path`, for an action that lives on another page).
    ///
    /// Returns the result when the action succeeded, after reloading the page (unless `reload` is
    /// false); `nil` when the form was refused or the request failed. `showRefusal` also shows the
    /// first error of a refused form as a message, for actions without a form on screen.
    @discardableResult
    func submit(
        _ action: String,
        form: FormFields = FormFields(),
        path: String? = nil,
        query: [String: String] = [:],
        showRefusal: Bool = false,
        reload: Bool = true
    ) async -> ActionResult? {
        let page = path ?? self.path
        return await submit(showRefusal: showRefusal, reload: reload) {
            try await client.action(page, action, form: form, query: query)
        }
    }

    /// The same for what `send` sends. What only waits on this device changes no page yet, so nothing is loaded again.
    @discardableResult
    func submit(
        showRefusal: Bool = false,
        reload: Bool = true,
        send: @MainActor () async throws -> ActionResult
    ) async -> ActionResult? {
        guard !busy else { return nil }
        busy = true
        formErrors = [:]
        defer { busy = false }
        do {
            let result = try await send()
            guard result.ok else {
                formErrors = result.fieldErrors
                if showRefusal || result.fieldErrors.isEmpty { message = result.message }
                return nil
            }
            if result.waiting { return result }
            DataChanges.shared.record(by: self)
            if let target = result.redirect { redirect = target }
            if reload { await load() }
            return result
        } catch let error as KeptError {
            message = error.message
            return nil
        } catch {
            return nil
        }
    }
}
