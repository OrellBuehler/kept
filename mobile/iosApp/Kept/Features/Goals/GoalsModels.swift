import Foundation

/// `GET pages/goals`. Amounts are minor units of the goal's or account's currency.
struct GoalsPage: Decodable, Sendable {
    let today: String
    let goals: [Goal]
    /// The accounts that can take a new goal.
    let accounts: [Account]

    struct Goal: Decodable, Sendable, Identifiable {
        let id: String
        let name: String
        let accountId: String
        let accountName: String
        var accountArchived: Bool?
        let currency: String
        let target: Int64
        var targetDate: String?
        let saved: Int64
        let remaining: Int64
        let percent: Int
        /// "open", "reached" or "overdue".
        let status: String
        var monthsLeft: Int?
        var monthly: Int64?
    }

    struct Account: Decodable, Sendable, Identifiable {
        let id: String
        let name: String
        let currency: String
        /// The part of the balance no goal uses yet.
        var free: Int64?
        var joint: Bool?
    }
}
