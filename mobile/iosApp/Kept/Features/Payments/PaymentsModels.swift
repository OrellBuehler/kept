import Foundation

/// `GET pages/payments?…`: every transaction of every account in one list, plus what is still
/// expected. The state is the query (`account`, `category`, `direct`, `uncategorized`, `from`, `to`, `q`, `min`, `max`,
/// `direction`, `currency`, `transfers`, `sort`, `order`, `page`). Amounts are minor units of the currency next to them.
struct PaymentsPage: Decodable, Sendable {
    let transactions: TxList
    let totals: [Total]
    let upcoming: [Upcoming]
    let upcomingDays: Int
    let accounts: [Account]
    let categories: [Category]
    let filters: Filters
    let filterErrors: [String: [String]]
    let sort: Sort

    struct TxList: Decodable, Sendable {
        let items: [Tx]
        let total: Int
        let page: Int
        let pageSize: Int
        let pageCount: Int
    }

    struct Tx: Decodable, Sendable, Identifiable {
        let id: String
        let accountId: String
        let accountName: String
        let bookingDate: String
        let amount: Int64
        let currency: String
        let counterpartyName: String?
        let description: String?
        let note: String?
        let categoryId: String?
        let categoryName: String?
        let transfer: Transfer?

        struct Transfer: Decodable, Sendable {
            let direction: String
            let peerAccountName: String
        }
    }

    /// Money in (`inflow`) and out (`outflow`, zero or negative) of everything the filters match, in one currency.
    struct Total: Decodable, Sendable, Identifiable {
        let currency: String
        let count: Int
        let inflow: Int64
        let outflow: Int64
        var id: String { currency }
    }

    /// An open bill with a due date (`source` "bill", `ref` is the bill id), a planned item of the forecast ("planned")
    /// or the next payment of a recurring one ("recurring").
    struct Upcoming: Decodable, Sendable {
        let date: String
        let amount: Int64
        let currency: String
        let accountId: String?
        let accountName: String?
        let source: String
        let label: String
        let ref: String?
    }

    struct Account: Decodable, Sendable, Identifiable {
        let id: String
        let name: String
        let currency: String
        let archived: Bool
    }

    struct Category: Decodable, Sendable, Identifiable {
        let id: String
        let name: String
        let parentId: String?
    }

    /// What the server read from the query, to put back into the filter form.
    struct Filters: Decodable, Sendable {
        let account: [String]
        let category: String
        let uncategorized: Bool
        let from: String
        let to: String
        let q: String
        let min: String
        let max: String
        let direction: String
        /// The next three are set by links from a figure; nil from older servers.
        let currency: String?
        let direct: Bool?
        let transfers: Bool?

        var isActive: Bool {
            let linked = !(currency ?? "").isEmpty || transfers == false
            return linked || !account.isEmpty || !category.isEmpty || uncategorized || !from.isEmpty || !to.isEmpty
                || !q.isEmpty || !min.isEmpty || !max.isEmpty || direction != "all"
        }
    }

    struct Sort: Decodable, Sendable {
        let key: String
        let order: String
    }
}

/// What the action `categorize` answers.
struct PaymentsCategorized: Decodable, Sendable {
    let categorized: Int
}
