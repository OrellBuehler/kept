import CoreSpotlight
import Foundation
import Observation
import UniformTypeIdentifiers

/// `GET /api/app/v1/endpoints/search-index`: what the phone's search may find. No amounts.
struct SpotlightData: Decodable, Sendable {
    struct Payee: Decodable, Sendable {
        let name: String
        let count: Int
        let lastDate: String
    }

    struct Bill: Decodable, Sendable {
        let id: String
        var creditorName: String?
        var invoiceNumber: String?
        var dueDate: String?
        let settled: Bool
    }

    let payees: [Payee]
    let bills: [Bill]
}

/// What a result in the phone's search stands for.
enum SpotlightTarget: Equatable, Sendable {
    case payee(String)
    case bill(String)

    var domain: String {
        switch self {
        case .payee: "payee"
        case .bill: "bill"
        }
    }

    var identifier: String {
        switch self {
        case let .payee(value), let .bill(value): "\(domain):\(value)"
        }
    }

    init?(identifier: String) {
        // Only the first colon separates: a name may hold more.
        guard let colon = identifier.firstIndex(of: ":") else { return nil }
        let value = String(identifier[identifier.index(after: colon)...])
        guard !value.isEmpty else { return nil }
        switch identifier[..<colon] {
        case "payee": self = .payee(value)
        case "bill": self = .bill(value)
        default: return nil
        }
    }
}

struct SpotlightEntry: Equatable, Sendable {
    let target: SpotlightTarget
    let title: String
    let text: String

    static func list(_ data: SpotlightData, formats: Formats) -> [SpotlightEntry] {
        let payees = data.payees.map { payee in
            let payments = payee.count == 1 ? "1 payment" : "\(payee.count) payments"
            return SpotlightEntry(
                target: .payee(payee.name),
                title: payee.name,
                text: "\(payments), last on \(formats.date(payee.lastDate))"
            )
        }
        let bills = data.bills.map { bill in
            SpotlightEntry(
                target: .bill(bill.id),
                title: bill.creditorName ?? "Bill",
                text: billText(bill, formats: formats)
            )
        }
        return payees + bills
    }

    private static func billText(_ bill: SpotlightData.Bill, formats: Formats) -> String {
        if bill.settled { return "Paid" }
        var parts: [String] = []
        if let number = bill.invoiceNumber, !number.isEmpty { parts.append("Bill no. \(number)") }
        if let due = bill.dueDate { parts.append("due \(formats.date(due))") }
        if parts.isEmpty { return "Open bill" }
        let text = parts.joined(separator: ", ")
        return text.prefix(1).uppercased() + text.dropFirst()
    }
}

/// The setting and what goes with it, kept on the device.
struct SpotlightSettings {
    var defaults = UserDefaults.standard

    var enabled: Bool {
        get { defaults.bool(forKey: "spotlight.enabled") }
        nonmutating set { defaults.set(newValue, forKey: "spotlight.enabled") }
    }

    /// Server and user the index was switched on for.
    var owner: String? {
        get { defaults.string(forKey: "spotlight.owner") }
        nonmutating set { defaults.set(newValue, forKey: "spotlight.owner") }
    }

    var lastRefresh: Date? {
        get { defaults.object(forKey: "spotlight.lastRefresh") as? Date }
        nonmutating set { defaults.set(newValue, forKey: "spotlight.lastRefresh") }
    }

    /// The index may hold something: a removal that failed is tried again.
    var hasItems: Bool {
        get { defaults.bool(forKey: "spotlight.hasItems") }
        nonmutating set { defaults.set(newValue, forKey: "spotlight.hasItems") }
    }

    static func isRefreshDue(last: Date?, now: Date) -> Bool {
        guard let last else { return true }
        return last > now || now.timeIntervalSince(last) >= 24 * 60 * 60
    }
}

/// The calls into Core Spotlight, off the main actor.
private enum SpotlightStore {
    static let lifetime: TimeInterval = 90 * 24 * 60 * 60

    private static func index() -> CSSearchableIndex {
        CSSearchableIndex(name: "kept-search", protectionClass: .complete)
    }

    static func deleteAll() async throws {
        try await index().deleteSearchableItems(withDomainIdentifiers: ["payee", "bill"])
    }

    static func add(_ entries: [SpotlightEntry]) async throws {
        let expires = Date().addingTimeInterval(lifetime)
        let items = entries.map { entry in
            let attributes = CSSearchableItemAttributeSet(contentType: .text)
            attributes.title = entry.title
            attributes.displayName = entry.title
            attributes.contentDescription = entry.text
            let item = CSSearchableItem(
                uniqueIdentifier: entry.target.identifier,
                domainIdentifier: entry.target.domain,
                attributeSet: attributes
            )
            item.expirationDate = expires
            return item
        }
        try await index().indexSearchableItems(items)
    }
}

/// Keeps the phone's search index in step with the setting and with who is signed in.
/// Its jobs run one after the other, so a removal is never overtaken by an older indexing.
@MainActor
@Observable
final class SpotlightIndex {
    static let shared = SpotlightIndex()

    private(set) var enabled = SpotlightSettings().enabled
    /// True while switching on; `progress` follows once the names arrived.
    private(set) var indexing = false
    private(set) var progress: Double?
    /// Why it could not be switched on.
    private(set) var problem: String?

    @ObservationIgnored private let settings = SpotlightSettings()
    @ObservationIgnored private var owner: String?
    @ObservationIgnored private var work: Task<Void, Never>?
    /// Counts what makes earlier indexing obsolete.
    @ObservationIgnored private var generation = 0

    private static let batchSize = 200

    func switchOn() {
        guard let owner, !enabled else { return }
        guard CSSearchableIndex.isIndexingAvailable() else {
            problem = "Search is not available on this iPhone."
            return
        }
        settings.enabled = true
        settings.owner = owner
        enabled = true
        indexing = true
        problem = nil
        build(visibly: true)
    }

    /// Switches off and removes everything.
    func reset() {
        generation += 1
        settings.enabled = false
        settings.owner = nil
        settings.lastRefresh = nil
        enabled = false
        indexing = false
        progress = nil
        problem = nil
        enqueue { await self.remove() }
    }

    func signedIn(owner: String) {
        self.owner = owner
        if enabled, settings.owner != owner {
            reset()
        } else {
            refreshIfDue()
        }
    }

    /// The session ended without a sign-out: the names go, the setting waits for the same user.
    func sessionEnded() {
        generation += 1
        owner = nil
        settings.lastRefresh = nil
        indexing = false
        progress = nil
        enqueue { await self.remove() }
    }

    func refreshIfDue() {
        if !enabled {
            enqueue { await self.remove() }
        } else if owner != nil {
            build(visibly: false)
        }
    }

    private func enqueue(_ job: @escaping @MainActor () async -> Void) {
        let previous = work
        work = Task {
            await previous?.value
            await job()
        }
    }

    private func build(visibly: Bool) {
        let started = generation
        enqueue { await self.replaceAll(started: started, visibly: visibly) }
    }

    private func replaceAll(started: Int, visibly: Bool) async {
        guard started == generation, enabled,
              visibly || SpotlightSettings.isRefreshDue(last: settings.lastRefresh, now: Date())
        else { return }
        do {
            let data = try await SDKClient.shared.endpoint("search-index", as: SpotlightData.self)
            // Only for the date format; the default does when this fails.
            let session = try? await SDKClient.shared.session()
            let formats = Formats(localeTag: session?.preferences.locale ?? "en-GB")
            let entries = SpotlightEntry.list(data, formats: formats)
            guard started == generation else { return }
            settings.hasItems = true
            try await SpotlightStore.deleteAll()
            for start in stride(from: 0, to: entries.count, by: Self.batchSize) {
                guard started == generation else { return }
                let end = min(start + Self.batchSize, entries.count)
                try await SpotlightStore.add(Array(entries[start ..< end]))
                if visibly, started == generation { progress = Double(end) / Double(entries.count) }
            }
            guard started == generation else { return }
            settings.lastRefresh = Date()
            indexing = false
            progress = nil
        } catch {
            // In the background the next activation tries again.
            guard visibly, started == generation else { return }
            reset()
            problem = Self.message(for: error)
        }
    }

    nonisolated static func message(for error: Error) -> String {
        guard let error = error as? KeptError else { return "The search index could not be written." }
        return error.kind == .notFound ? "Update your Kept server to use this." : error.message
    }

    private func remove() async {
        guard settings.hasItems else { return }
        do {
            try await SpotlightStore.deleteAll()
            settings.hasItems = false
        } catch {
            // Stays marked: the next activation tries again.
        }
    }
}
