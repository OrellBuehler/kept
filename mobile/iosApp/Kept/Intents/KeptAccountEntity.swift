import AppIntents
import Foundation

/// An account a payment can be added to, as Siri and Shortcuts offer it.
struct KeptAccountEntity: AppEntity {
    static let typeDisplayRepresentation: TypeDisplayRepresentation = "Account"
    static let defaultQuery = KeptAccountQuery()

    let id: String
    let name: String
    let currency: String

    var displayRepresentation: DisplayRepresentation {
        DisplayRepresentation(title: "\(name)", subtitle: "\(currency)")
    }

    static func payable() async throws -> [KeptAccountEntity] {
        do {
            return try await payable(in: SDKClient.shared.page("accounts", as: AccountsPage.self))
        } catch let error as KeptError {
            throw KeptIntentError.reading(error)
        }
    }

    /// The accounts as this device last saw them, without asking the server.
    static func known() async -> [KeptAccountEntity] {
        guard let copy = await SDKClient.shared.pageCopy("accounts", as: AccountsPage.self) else { return [] }
        return payable(in: copy.value)
    }

    private static func payable(in page: AccountsPage) -> [KeptAccountEntity] {
        page.accounts
            .filter { IntentText.takesPayments(type: $0.type, archived: $0.archived) }
            .map { KeptAccountEntity(id: $0.id, name: $0.name, currency: $0.currency) }
    }
}

struct KeptAccountQuery: EntityStringQuery {
    func entities(for identifiers: [String]) async throws -> [KeptAccountEntity] {
        // The device's copy first: a Wallet automation runs where the server is often out of reach.
        let known = await KeptAccountEntity.known().filter { identifiers.contains($0.id) }
        if known.count == Set(identifiers).count { return known }
        return try await KeptAccountEntity.payable().filter { identifiers.contains($0.id) }
    }

    func entities(matching string: String) async throws -> [KeptAccountEntity] {
        try await KeptAccountEntity.payable().filter { $0.name.localizedStandardContains(string) }
    }

    func suggestedEntities() async throws -> [KeptAccountEntity] {
        try await KeptAccountEntity.payable()
    }
}
