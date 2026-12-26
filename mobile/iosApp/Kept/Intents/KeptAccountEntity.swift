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
            let page = try await SDKClient.shared.page("accounts", as: AccountsPage.self)
            return page.accounts
                .filter { IntentText.takesPayments(type: $0.type, archived: $0.archived) }
                .map { KeptAccountEntity(id: $0.id, name: $0.name, currency: $0.currency) }
        } catch let error as KeptError {
            throw KeptIntentError.reading(error)
        }
    }
}

struct KeptAccountQuery: EntityStringQuery {
    func entities(for identifiers: [String]) async throws -> [KeptAccountEntity] {
        try await KeptAccountEntity.payable().filter { identifiers.contains($0.id) }
    }

    func entities(matching string: String) async throws -> [KeptAccountEntity] {
        try await KeptAccountEntity.payable().filter { $0.name.localizedStandardContains(string) }
    }

    func suggestedEntities() async throws -> [KeptAccountEntity] {
        try await KeptAccountEntity.payable()
    }
}
