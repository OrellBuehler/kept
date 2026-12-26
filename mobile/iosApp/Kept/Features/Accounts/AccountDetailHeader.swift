import SwiftUI
import UIKit

/// Name, institution and type, the balance with what belongs to it, and the one main action.
struct AccountDetailHeader: View {
    let page: AccountPage
    let onImport: () -> Void
    let onAdd: () -> Void

    @Environment(\.formats) private var formats
    @Environment(\.session) private var session
    @State private var copied = false
    @State private var topUpCopied = false

    private var account: AccountPage.Account { page.account }

    var body: some View {
        Section {
            identity
            balanceRows
            pensionRow
            mainButton
        }
    }

    private var identity: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(account.name).font(.title2.weight(.semibold))
            if !subtitle.isEmpty {
                Text(subtitle).font(.subheadline).foregroundStyle(.secondary)
            }
            if let months = account.noticeMonths {
                Text(noticeText(months)).font(.caption).foregroundStyle(.secondary)
            }
            ibanLine
            topUpLine
            if !page.showPortfolios, let contract = account.contractNumber, !contract.isEmpty {
                Text("Contract \(contract)").font(.caption).foregroundStyle(.secondary)
            }
        }
        .padding(.vertical, 2)
    }

    private var subtitle: String {
        var parts: [String] = []
        if let institution = account.institution { parts.append(institution.name) }
        if account.type != "other" { parts.append(AccountsLogic.typeLabel(account.type)) }
        if account.archived { parts.append("Archived") }
        return parts.joined(separator: " \u{00B7} ")
    }

    private func noticeText(_ months: Int) -> String {
        var text: String = AccountsLogic.noticeText(months)
        if let free = account.freeWithdrawal, let period = account.freeWithdrawalPeriod {
            let amount: String = formats.money(free, account.currency)
            text += " \u{00B7} \(amount)/\(period) free"
        }
        return text
    }

    @ViewBuilder
    private var ibanLine: some View {
        let mode = session?.preferences.ibanDisplay ?? "full"
        if let iban = account.iban, let text = AccountsLogic.displayIban(iban, mode: mode) {
            HStack(spacing: 6) {
                Text(text).font(.system(.footnote, design: .monospaced)).foregroundStyle(.secondary)
                Button {
                    UIPasteboard.general.string = AccountsLogic.formatIban(iban)
                    copied = true
                } label: {
                    Image(systemName: copied ? "checkmark" : "doc.on.doc").font(.footnote)
                }
                .buttonStyle(.borderless)
                .accessibilityLabel("Copy IBAN")
            }
        }
    }

    @ViewBuilder
    private var topUpLine: some View {
        let mode = session?.preferences.ibanDisplay ?? "full"
        if account.type != "pillar_3a", let iban = account.depositIban, let text = AccountsLogic.displayIban(iban, mode: mode) {
            HStack(spacing: 6) {
                Text("Top up via").font(.footnote).foregroundStyle(.secondary)
                Text(text).font(.system(.footnote, design: .monospaced)).foregroundStyle(.secondary)
                Button {
                    UIPasteboard.general.string = AccountsLogic.formatIban(iban)
                    topUpCopied = true
                } label: {
                    Image(systemName: topUpCopied ? "checkmark" : "doc.on.doc").font(.footnote)
                }
                .buttonStyle(.borderless)
                .accessibilityLabel(topUpCopied ? "Top-up IBAN copied" : "Copy top-up IBAN")
            }
        }
    }

    @ViewBuilder
    private var pensionRow: some View {
        if PensionLogic.plansPension(type: account.type, currency: account.currency) {
            NavigationLink(value: Route.pension) {
                Label("Pension plan", systemImage: "chair.lounge")
            }
        }
    }

    @ViewBuilder
    private var balanceRows: some View {
        let currency = account.currency
        AmountText(page.balance, currency, tone: .negative)
            .font(.largeTitle.weight(.semibold))
            .accessibilityLabel(page.value == nil ? "Balance" : "Total")
        if let valuation = page.value {
            LabeledContent("Cash") { AmountText(valuation.cash, currency) }
            if page.hasHoldings {
                LabeledContent("Holdings") { AmountText(valuation.holdings, currency) }
            }
            if page.showPortfolios {
                LabeledContent("Portfolios") { AmountText(valuation.portfolios, currency) }
            }
            if page.hasHoldings && valuation.estimated {
                Text("Estimated: no exchange rate for some holdings.").font(.caption).foregroundStyle(.secondary)
            }
        }
        if account.shareBps < AccountsLogic.fullShareBps {
            shareRow
        }
    }

    private var shareRow: some View {
        let label: String = "My share (" + AccountsLogic.shareText(account.shareBps) + ")"
        return VStack(alignment: .leading, spacing: 2) {
            LabeledContent(label) {
                AmountText(AccountsLogic.shareOf(page.balance, account.shareBps), account.currency)
            }
            if let others = account.sharedWith, !others.isEmpty {
                Text("Shared with \(others)").font(.caption).foregroundStyle(.secondary)
            }
        }
    }

    @ViewBuilder
    private var mainButton: some View {
        if let action = AccountsLogic.mainAction(page) {
            Button {
                if action == .importStatement {
                    onImport()
                } else {
                    onAdd()
                }
            } label: {
                Label(
                    action == .importStatement ? "Import statement" : "Add payment",
                    systemImage: action == .importStatement ? "square.and.arrow.down" : "plus"
                )
                .frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent)
        }
    }
}
