import AppIntents
import Foundation

enum KeptPaymentDirection: String, AppEnum {
    case paid
    case received

    static let typeDisplayRepresentation: TypeDisplayRepresentation = "Direction"
    static let caseDisplayRepresentations: [KeptPaymentDirection: DisplayRepresentation] = [
        .paid: "Paid",
        .received: "Received",
    ]
}

/// Adds a manual payment without opening the app: the form action `addTransaction` of an account.
struct AddPaymentIntent: AppIntent {
    static let title: LocalizedStringResource = "Add a payment"
    static let description = IntentDescription("Records a payment on one of your accounts in Kept.")
    static let authenticationPolicy: IntentAuthenticationPolicy = .requiresAuthentication

    private static let lastAccountKey = "kept.intents.lastAccount"

    @Parameter(title: "Amount", requestValueDialog: "How much was it?")
    var amount: IntentCurrencyAmount

    @Parameter(title: "Payee", requestValueDialog: "Who was it?")
    var payee: String

    @Parameter(title: "Account")
    var account: KeptAccountEntity?

    @Parameter(title: "Direction", default: KeptPaymentDirection.paid)
    var direction: KeptPaymentDirection

    @Parameter(title: "Date", kind: .date)
    var date: Date?

    @Parameter(title: "Note")
    var note: String?

    static var parameterSummary: some ParameterSummary {
        Summary("Add \(\.$amount) at \(\.$payee)") {
            \.$account
            \.$direction
            \.$date
            \.$note
        }
    }

    func perform() async throws -> some IntentResult & ProvidesDialog {
        let target = try await resolveAccount()
        let spoken = amount.currencyCode.uppercased()
        if !spoken.isEmpty, spoken != target.currency.uppercased() {
            throw KeptIntentError.currency(account: target.name, currency: target.currency)
        }
        guard let minor = IntentText.minorUnits(amount.amount, currency: target.currency) else {
            throw KeptIntentError.amount(currency: target.currency)
        }
        let name = payee.trimmingCharacters(in: .whitespacesAndNewlines)
        if name.isEmpty { throw $payee.needsValueError("Who was it?") }

        let received = direction == .received
        let input = Formats.amountInput(minor, target.currency)
        let form = FormFields([
            "bookingDate": Formats.isoDate(date ?? Date()),
            "valueDate": "",
            "amount": received ? input : "-" + input,
            "counterpartyName": name,
            "counterpartyIban": "",
            "description": "",
            "reference": "",
            "note": note ?? "",
        ])
        let session = try? await SDKClient.shared.session()
        do {
            let result = try await SDKClient.shared.action("accounts/\(target.id)", "addTransaction", form: form)
            guard result.ok else {
                throw KeptIntentError.message(result.message ?? "The payment was not saved.")
            }
        } catch let error as KeptError {
            throw KeptIntentError.writing(error)
        }
        UserDefaults.standard.set(target.id, forKey: Self.lastAccountKey)

        let formats = Formats(localeTag: session?.preferences.locale ?? "en-GB")
        let text = IntentText.added(
            amount: formats.money(minor, target.currency),
            payee: name,
            account: target.name,
            received: received
        )
        return .result(dialog: "\(text)")
    }

    /// The one asked for, else the one used last, else the only one; otherwise asks.
    private func resolveAccount() async throws -> KeptAccountEntity {
        let accounts = try await KeptAccountEntity.payable()
        if let account {
            guard let found = accounts.first(where: { $0.id == account.id }) else {
                throw KeptIntentError.accountUnavailable
            }
            return found
        }
        let last = UserDefaults.standard.string(forKey: Self.lastAccountKey)
        if let remembered = accounts.first(where: { $0.id == last }) { return remembered }
        guard let first = accounts.first else { throw KeptIntentError.noAccount }
        if accounts.count == 1 { return first }
        return try await $account.requestDisambiguation(among: accounts, dialog: "Which account?")
    }
}
