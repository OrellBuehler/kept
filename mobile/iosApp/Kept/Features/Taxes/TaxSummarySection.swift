import SwiftUI

/// The answer of a year first: what is open, whether the tax office's figures agree, and the figures behind it.
struct TaxSummarySection: View {
    let reconciliation: TaxYearPage.Reconciliation
    let onEnterTotal: () -> Void

    @Environment(\.formats) private var formats

    private var currency: String { reconciliation.year.currency }
    private var balance: TaxBalance { reconciliation.balance }

    private var headline: String {
        TaxText.headline(reconciliation) { formats.money($0, currency) }
    }

    var body: some View {
        Section {
            answer
            figures
            if balance.assessedTotal == null {
                missingTotal
            }
        }
    }

    private var answer: some View {
        VStack(alignment: .leading, spacing: 6) {
            if let authority = reconciliation.year.authority, !authority.isEmpty {
                Text(authority).font(.caption).foregroundStyle(.secondary)
            }
            Text(headline).font(.title3.weight(.semibold)).accessibilityAddTraits(.isHeader)
            agreement
            if reconciliation.payments.isEmpty {
                hint("Set the tax year on your tax payments, or on their bills, to see them here.")
            }
            if let own = reconciliation.openByOwnPayments {
                ownPayments(own)
            }
            if let notes = reconciliation.year.notes, !notes.isEmpty {
                hint(notes)
            }
        }
    }

    @ViewBuilder
    private var agreement: some View {
        let stated = reconciliation.hasStatement
        if stated, reconciliation.differences > 0 {
            Label(
                TaxText.differencesText(reconciliation.differences) + " between your payments and the tax office's statement.",
                systemImage: "exclamationmark.triangle"
            )
            .font(.subheadline)
            .foregroundStyle(KeptColor.negative)
        } else if reconciliation.reconciled {
            Label("The tax office counted all your payments.", systemImage: "checkmark.circle")
                .font(.subheadline)
                .foregroundStyle(KeptColor.positive)
        } else if !stated, !reconciliation.payments.isEmpty || balance.outcome != "unknown" {
            hint("Not confirmed by the tax office yet. Add its statement to check.")
        }
    }

    private func ownPayments(_ open: Int64) -> some View {
        let amount = formats.money(abs(open), currency)
        let rest: String = open < 0 ? "would come back." : "would be open."
        return hint("Going by your own payments, \(amount) \(rest)")
    }

    private func hint(_ text: String) -> some View {
        Text(text).font(.footnote).foregroundStyle(.secondary)
    }

    @ViewBuilder
    private var figures: some View {
        if balance.outcome != "unknown" || reconciliation.payments.isEmpty {
            LabeledContent("You paid") { AmountText(balance.paidByMe, currency) }
        }
        LabeledContent("Tax office counted") {
            if reconciliation.hasStatement {
                AmountText(balance.creditedByOffice, currency)
            } else {
                Text("Not entered").foregroundStyle(.secondary)
            }
        }
        LabeledContent("Final tax amount") {
            if let assessed = balance.assessedTotal {
                AmountText(assessed, currency)
            } else {
                Text("Not known yet").foregroundStyle(.secondary)
            }
        }
    }

    private var missingTotal: some View {
        VStack(alignment: .leading, spacing: 8) {
            hint("The final tax amount is on the final tax bill (assessment). With it, Kept shows how much is left.")
            Button("Enter the final tax amount") { onEnterTotal() }
                .buttonStyle(.borderless)
        }
    }
}
