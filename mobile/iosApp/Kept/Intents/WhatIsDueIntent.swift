import AppIntents
import SwiftUI

/// Says and shows the overdue and due-soon bills without opening the app.
struct WhatIsDueIntent: AppIntent {
    static let title: LocalizedStringResource = "What is due?"
    static let description = IntentDescription("Tells you which bills are overdue or due soon.")
    static let authenticationPolicy: IntentAuthenticationPolicy = .requiresAuthentication

    @MainActor
    func perform() async throws -> some IntentResult & ProvidesDialog & ShowsSnippetView {
        let client = SDKClient.shared
        // Without the session the stored "blur amounts" still applies.
        let session = try? await client.session()
        let page: BillsPage
        do {
            page = try await client.page("bills", as: BillsPage.self)
        } catch let error as KeptError {
            throw KeptIntentError.reading(error)
        }
        let focusHides = await HideAmountsFocusFilter.active()
        let formats = Formats(
            localeTag: session?.preferences.locale ?? "en-GB",
            hideAmounts: focusHides || client.hideAmounts || session?.preferences.blurAmounts == true
        )
        let overdue = page.groups.overdue.map { IntentDueBill.from($0, formats: formats) }
        let dueSoon = page.groups.dueSoon.map { IntentDueBill.from($0, formats: formats) }
        let text = IntentText.dueSummary(overdue: overdue, dueSoon: dueSoon)
        let rows = Array((overdue + dueSoon).prefix(5))
        return .result(dialog: "\(text)", view: IntentDueSnippet(bills: rows))
    }
}

private struct IntentDueSnippet: View {
    let bills: [IntentDueBill]

    var body: some View {
        VStack(spacing: 10) {
            ForEach(bills) { bill in
                row(bill)
            }
        }
        .padding()
    }

    private func row(_ bill: IntentDueBill) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 12) {
            VStack(alignment: .leading, spacing: 2) {
                Text(bill.creditor).lineLimit(1)
                if let due = bill.due {
                    Text(due)
                        .font(.caption)
                        .foregroundStyle(bill.overdue ? KeptColor.negative : Color.secondary)
                }
            }
            Spacer(minLength: 8)
            if let amount = bill.amount {
                Text(amount).monospacedDigit()
            }
        }
    }
}
