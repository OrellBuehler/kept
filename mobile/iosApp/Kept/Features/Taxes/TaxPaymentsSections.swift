import SwiftUI

/// Your payments and the tax office's statement lines; the lines that match are folded away.
struct TaxPaymentsSections: View {
    let store: PageStore<TaxYearPage>
    let reconciliation: TaxYearPage.Reconciliation
    let onAddCredit: () -> Void
    let onEditCredit: (TaxYearPage.Credit) -> Void
    let onDeleteCredit: (TaxYearPage.Credit) -> Void

    @State private var showMatched = false

    private var currency: String { reconciliation.year.currency }

    var body: some View {
        Group {
            noticeSection
            if reconciliation.hasStatement {
                rowsSection
            } else {
                paymentsSection
                statementSection
            }
        }
    }

    @ViewBuilder
    private var noticeSection: some View {
        if reconciliation.otherCurrencyLines > 0 {
            Section {
                Label(otherCurrencyText, systemImage: "exclamationmark.triangle")
                    .font(.footnote)
                    .foregroundStyle(KeptColor.warning)
            }
        }
    }

    private var otherCurrencyText: String {
        let count = reconciliation.otherCurrencyLines
        let noun = count == 1 ? "payment is" : "payments are"
        return "\(count) \(noun) in another currency than \(currency) and not counted here."
    }

    // MARK: With a statement

    private var rowsSection: some View {
        let different = reconciliation.rows.filter { $0.kind != "matched" }
        let matched = reconciliation.rows.filter { $0.kind == "matched" }
        return Section {
            ForEach(different) { row in
                rowView(row)
            }
            if !matched.isEmpty {
                matchedGroup(matched)
            }
            addButton
        } header: {
            Text("Your payments and the tax office's statement")
        }
    }

    private func matchedGroup(_ rows: [TaxYearPage.Row]) -> some View {
        let title = rows.count == 1 ? "1 line matches" : "\(rows.count) lines match"
        return DisclosureGroup(title, isExpanded: $showMatched) {
            ForEach(rows) { row in
                rowView(row)
            }
        }
    }

    private func rowView(_ row: TaxYearPage.Row) -> some View {
        TaxReconciliationRow(
            row: row,
            currency: currency,
            suggestions: suggestions(for: row),
            onTag: { (suggestion: TaxYearPage.Suggestion) in
                Task { await tag(suggestion) }
            }
        )
        .swipeActions { rowActions(row) }
        .contextMenu { rowActions(row) }
    }

    @ViewBuilder
    private func rowActions(_ row: TaxYearPage.Row) -> some View {
        if let office = row.office {
            Button(role: .destructive) {
                onDeleteCredit(office)
            } label: {
                Label("Delete statement line", systemImage: "trash")
            }
            Button {
                onEditCredit(office)
            } label: {
                Label("Edit statement line", systemImage: "pencil")
            }
            .tint(.accentColor)
        }
        if let mine = row.mine, mine.via == "tagged" {
            untagButton(mine)
        }
    }

    private func untagButton(_ payment: TaxYearPage.Payment) -> some View {
        Button {
            Task { await untag(payment) }
        } label: {
            Label("Do not count for this year", systemImage: "xmark")
        }
        .tint(.orange)
    }

    // MARK: Without a statement

    private var paymentsSection: some View {
        let payments = reconciliation.payments
        return Section {
            if payments.isEmpty {
                Text("No tax payments for \(String(reconciliation.year.year)) yet.")
                    .foregroundStyle(.secondary)
            }
            ForEach(payments, id: \.id) { payment in
                TaxPaymentLine(payment: payment, currency: currency, showReference: false)
                    .swipeActions {
                        if payment.via == "tagged" { untagButton(payment) }
                    }
                    .contextMenu {
                        if payment.via == "tagged" { untagButton(payment) }
                    }
            }
        } header: {
            Text("Your payments")
        }
    }

    private var statementSection: some View {
        Section {
            addButton
        } header: {
            Text("Tax office's statement")
        } footer: {
            Text("The tax office's account statement lists the payments it received. Add its lines here to check that none is missing.")
        }
    }

    private var addButton: some View {
        Button {
            onAddCredit()
        } label: {
            Label("Add statement line", systemImage: "plus")
        }
    }

    private func suggestions(for row: TaxYearPage.Row) -> [TaxYearPage.Suggestion] {
        guard row.kind == "missing_mine", let office = row.office else { return [] }
        return reconciliation.suggestions.filter { $0.creditId == office.id }
    }

    private func tag(_ suggestion: TaxYearPage.Suggestion) async {
        await store.submit("tag", form: TaxText.transactionForm(suggestion.transactionId), showRefusal: true)
    }

    private func untag(_ payment: TaxYearPage.Payment) async {
        await store.submit("untag", form: TaxText.transactionForm(payment.transactionId), showRefusal: true)
    }
}

private struct TaxReference: View {
    let reference: String?

    var body: some View {
        if let reference, !reference.isEmpty {
            Text(reference).font(.caption.monospaced()).foregroundStyle(.secondary).lineLimit(1)
        }
    }
}

private struct TaxPaymentLine: View {
    let payment: TaxYearPage.Payment
    let currency: String
    let showReference: Bool

    @Environment(\.formats) private var formats
    @Environment(Router.self) private var router

    var body: some View {
        HStack(alignment: .top) {
            VStack(alignment: .leading, spacing: 2) {
                Text(payment.label ?? "Payment").font(.subheadline).lineLimit(2)
                Text(formats.date(payment.date)).font(.caption).foregroundStyle(.secondary)
                if showReference { TaxReference(reference: payment.reference) }
                Button(payment.via == "bill" ? "From its bill" : "Tax year set on the payment") { openOrigin() }
                    .buttonStyle(.borderless)
                    .font(.caption)
            }
            Spacer(minLength: 8)
            AmountText(payment.amount, currency).fontWeight(.medium)
        }
    }

    private func openOrigin() {
        if payment.via == "bill", let bill = payment.billIds?.first {
            router.push(.bill(bill))
        } else {
            router.push(.account(payment.accountId))
        }
    }
}

/// Your payment next to the tax office's line, and what differs.
private struct TaxReconciliationRow: View {
    let row: TaxYearPage.Row
    let currency: String
    let suggestions: [TaxYearPage.Suggestion]
    let onTag: (TaxYearPage.Suggestion) -> Void

    @Environment(\.formats) private var formats

    private var matched: Bool { row.kind == "matched" }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            if row.kind == "amount_mismatch" {
                problem("Amounts differ by " + formats.money(row.difference, currency))
            }
            paymentBlock
            creditBlock
            ForEach(suggestions) { suggestion in
                suggestionView(suggestion)
            }
        }
        .padding(.vertical, 2)
    }

    private var paymentBlock: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text("You").font(.caption).foregroundStyle(.secondary)
            if let mine = row.mine {
                TaxPaymentLine(payment: mine, currency: currency, showReference: !matched)
            } else {
                problem("No payment of yours")
            }
        }
    }

    private var creditBlock: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text("Tax office").font(.caption).foregroundStyle(.secondary)
            if let office = row.office {
                creditLine(office)
            } else {
                problem("Not on the statement")
            }
        }
    }

    private func creditLine(_ office: TaxYearPage.Credit) -> some View {
        HStack(alignment: .top) {
            VStack(alignment: .leading, spacing: 2) {
                Text(office.description ?? "Payment received").font(.subheadline).lineLimit(2)
                Text(formats.date(office.date)).font(.caption).foregroundStyle(.secondary)
                if !matched { TaxReference(reference: office.reference) }
            }
            Spacer(minLength: 8)
            AmountText(office.amount, currency).fontWeight(.medium)
        }
    }

    private func problem(_ text: String) -> some View {
        Text(text).font(.subheadline.weight(.medium)).foregroundStyle(KeptColor.negative)
    }

    private func suggestionText(_ suggestion: TaxYearPage.Suggestion) -> String {
        var text = "Is it this one? " + formats.date(suggestion.bookingDate)
        if let label = suggestion.label, !label.isEmpty { text += " · " + label }
        return text
    }

    private func suggestionView(_ suggestion: TaxYearPage.Suggestion) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .top) {
                Text(suggestionText(suggestion)).font(.footnote)
                Spacer(minLength: 8)
                AmountText(suggestion.amount, currency).font(.footnote)
            }
            Button("Yes, count it") { onTag(suggestion) }
                .buttonStyle(.borderless)
                .font(.footnote.weight(.semibold))
        }
        .padding(8)
        .background(KeptColor.muted, in: RoundedRectangle(cornerRadius: 8))
    }
}
