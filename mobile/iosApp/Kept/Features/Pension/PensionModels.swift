import Foundation

/// `GET pages/pension?age=&lump=&buyIn=`. Amounts are minor units of CHF; nil means not known. The server computes:
/// `projection` is the estimate for `scenario`.
struct PensionPage: Decodable, Sendable {
    let today: String
    let profile: Profile
    let accounts: [AccountRef]
    /// All certificates, newest first.
    let certificates: [Certificate]
    /// Ids of the newest certificate of each account that is not archived.
    let current: [String]
    /// The accounts left out of the estimate although they are not archived; nil from a server that does not say.
    let uncounted: [Uncounted]?
    let spending: Spending?
    let pillar3a: Pillar3a
    let ahv: Ahv?
    /// The retirement ages that can be tried.
    let ages: [Int]
    let scenario: Scenario
    let projection: Projection?
    /// "certificate", "birthMonth" and "ahv"; others are ignored.
    let missing: [String]

    struct Profile: Decodable, Sendable {
        let birthMonth: String?
        /// "amount", "estimate" or "none"; nil until answered.
        let ahvSource: String?
        let ahvMonthly: Int64?
        let ahvIncome: Int64?
        let ahvMissingYears: Int
        let monthlySpending: Int64?
    }

    struct AccountRef: Decodable, Sendable, Identifiable {
        let id: String
        let name: String
        let archived: Bool
    }

    struct Certificate: Decodable, Sendable, Identifiable {
        let id: String
        let accountId: String
        let accountName: String
        let asOf: String
        let savings: Int64
        let projected: Int64
        let interestBps: Int
        let yearlyPension: Int64?
        let maxBuyIn: Int64?
        let homeWithdrawal: Int64?
        let early: [Early]
        /// A code for what does not fit about the numbers.
        let problem: String?
    }

    struct Early: Decodable, Sendable {
        let age: Int
        let capital: Int64
        let yearlyPension: Int64?
    }

    struct Uncounted: Decodable, Sendable {
        let accountId: String
        let name: String
        /// "empty" or "no_certificate"; others are ignored.
        let reason: String
    }

    struct Pillar3a: Decodable, Sendable {
        /// What is paid in a year, on average.
        let yearly: Int64
    }

    struct Spending: Decodable, Sendable {
        let monthly: Int64
        /// Typed by the user; false: the average of their payments.
        let own: Bool
    }

    struct Ahv: Decodable, Sendable {
        let monthly: Int64
    }

    struct Scenario: Decodable, Sendable {
        let age: Int
        let lumpBps: Int
        let buyIn: Int64
        let maxBuyIn: Int64?
    }

    struct Projection: Decodable, Sendable {
        let phases: [Phase]
        let lumpSum: Int64
        let conversionBps: Int?
        let warnings: [String]
    }

    /// What a month brings from `fromAge` on.
    struct Phase: Decodable, Sendable {
        let fromAge: Int
        let from: String
        let ahv: Int64
        let pensionFund: Int64
        let lumpSum: Int64
        let pillar3a: Int64
        let total: Int64
        let low: Int64
        let high: Int64
    }
}

/// What `saveCertificate` answers.
struct PensionSaved: Decodable, Sendable {
    let balanceKept: Bool?
}
