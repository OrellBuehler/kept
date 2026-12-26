import AppIntents
import Foundation

/// The action of a Wallet automation in the Shortcuts app: adds what was just paid with Apple Pay. It runs while the
/// phone is locked and where the server is out of reach; the payment then waits on the device.
struct LogApplePayIntent: AppIntent {
    static let title: LocalizedStringResource = "Log an Apple Pay payment"
    static let description = IntentDescription(
        "For a Wallet automation: adds the payment you just made with Apple Pay to an account in Kept."
    )
    static let authenticationPolicy: IntentAuthenticationPolicy = .alwaysAllowed

    // Text: Wallet writes the currency into it, and a number would lose that.
    @Parameter(title: "Amount", requestValueDialog: "How much was it?")
    var amount: String

    @Parameter(title: "Merchant")
    var merchant: String?

    @Parameter(title: "Account")
    var account: KeptAccountEntity

    static var parameterSummary: some ParameterSummary {
        Summary("Log \(\.$amount) at \(\.$merchant) on \(\.$account)")
    }

    func perform() async throws -> some IntentResult {
        let waiting: WaitingCardPayment?
        do {
            waiting = try await SDKClient.shared.logCardPayment(
                amount: amount,
                merchant: merchant ?? "",
                date: Formats.isoDate(Date()),
                account: account
            )
        } catch let error as KeptError {
            throw KeptIntentError.logging(error)
        }
        if let problem = waiting?.problem { throw KeptIntentError.notLogged(problem) }
        if waiting != nil { ReminderScheduler.scheduleBackgroundRefresh() }
        return .result()
    }

    /// While something waits for the server, also when neither reminders nor widgets need the background refresh.
    static func askForBackgroundTime() async {
        let waiting = await SDKClient.shared.waitingCardPayments()
        if waiting.contains(where: { $0.problem == nil }) { ReminderScheduler.scheduleBackgroundRefresh() }
    }
}
