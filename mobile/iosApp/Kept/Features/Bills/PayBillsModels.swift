import Foundation

/// `GET pages/bills/pay`. Amounts are minor units of the bill's currency, instants milliseconds.
struct PayBillsPage: Decodable, Sendable {
    let today: String
    let bills: [Bill]
    var paidCheckFailed: Bool?
    var preselected: [String]?
    let accounts: [Account]
    var defaultAccountId: String?
    var debtorName: String?
    var recentFiles: [RecentFile]?

    struct Bill: Decodable, Sendable, Identifiable {
        let id: String
        var creditorName: String?
        var creditorIban: String?
        var creditorStreet: String?
        var creditorHouseNumber: String?
        var creditorPostalCode: String?
        var creditorTown: String?
        var creditorCountry: String?
        var documentId: String?
        let currency: String
        var remaining: Int64?
        var dueDate: String?
        let overdue: Bool
        /// Why the bill cannot go into a file yet; empty when it can.
        let problems: [Problem]
        var lastFile: LastFile?
        let maybePaid: Bool
    }

    struct Problem: Decodable, Sendable {
        let code: String
        let message: String
    }

    struct LastFile: Decodable, Sendable {
        let createdAt: Int64
    }

    struct Account: Decodable, Sendable, Identifiable {
        let id: String
        let name: String
        let currency: String
    }

    struct RecentFile: Decodable, Sendable, Identifiable {
        let id: String
        let createdAt: Int64
        let accountName: String
        let count: Int
    }
}

/// What `fillAddresses` answers.
struct PayBillsFilled: Decodable, Sendable {
    var filled: Int?
    var notFound: Int?
}
