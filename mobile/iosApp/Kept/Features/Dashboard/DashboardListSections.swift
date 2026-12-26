import SwiftUI

/// The next bills and the refunds still expected; nothing when there are neither.
struct DashboardBillsSection: View {
    let bills: Dashboard.Bills

    @Environment(Router.self) private var router
    @Environment(\.formats) private var formats

    var body: some View {
        let refunds: Int = bills.awaitingRefund.count
        if !bills.upcoming.isEmpty || refunds > 0 {
            Section(bills.upcoming.isEmpty ? "Bills" : "Upcoming bills") {
                ForEach(bills.upcoming) { bill in
                    billRow(bill)
                }
                if refunds > 0 {
                    refundRow(refunds)
                }
                Button("All bills") { router.tab = .bills }
            }
        }
    }

    private func billRow(_ bill: Dashboard.Bills.Upcoming) -> some View {
        let due: String = DashboardLogic.dueText(bill) { formats.date($0) }
        return NavigationLink(value: Route.bill(bill.id)) {
            ValueRow(bill.creditorName ?? bill.invoiceNumber ?? "Unnamed bill", subtitle: due) {
                if let amount = bill.remaining ?? bill.amount {
                    AmountText(amount, bill.currency)
                } else {
                    Text("No amount").foregroundStyle(.secondary)
                }
            }
        }
    }

    private func refundRow(_ count: Int) -> some View {
        Button {
            router.tab = .bills
        } label: {
            ValueRow(DashboardLogic.plural(count, "bill") + " waiting for refund") {
                ForEach(bills.awaitingRefund.totals ?? []) { money in
                    AmountText(money.amount, money.currency)
                }
            }
        }
        .tint(.primary)
    }
}

struct DashboardAccountsSection: View {
    let accounts: [Dashboard.Account]
    let share: Bool

    @Environment(Router.self) private var router

    var body: some View {
        if !accounts.isEmpty {
            Section("Accounts") {
                ForEach(DashboardLogic.sorted(accounts)) { account in
                    NavigationLink(value: Route.account(account.id)) {
                        row(account)
                    }
                }
                Button("All accounts") { router.tab = .accounts }
            }
        }
    }

    private func detail(_ account: Dashboard.Account) -> String {
        var parts: [String] = []
        if let name = account.institution?.name { parts.append(name) }
        if let shareBps = account.shareBps, shareBps < AccountsLogic.fullShareBps {
            parts.append("Shared " + AccountsLogic.shareText(shareBps))
        }
        return parts.joined(separator: " · ")
    }

    private func row(_ account: Dashboard.Account) -> some View {
        ValueRow(
            account.name,
            subtitle: detail(account),
            systemImage: AccountsLogic.typeIcon(account.type),
            tint: Color(hex: account.institution?.color) ?? .accentColor
        ) {
            if account.noData == true && account.balance == 0 {
                Text("No data yet").foregroundStyle(.secondary)
            } else {
                AmountText(share ? account.shareBalance : account.balance, account.currency, tone: .negative)
            }
        }
    }
}

/// The first steps of an empty account, as on the web.
struct DashboardStartSection: View {
    let dashboard: Dashboard

    @Environment(Router.self) private var router

    var body: some View {
        let steps = DashboardLogic.startSteps(dashboard)
        let next: DashboardStartStep.Kind? = steps.first { !$0.done }?.kind
        Section {
            ForEach(steps) { step in
                row(step, next: step.kind == next)
            }
        } header: {
            Text("Get started")
        } footer: {
            Text("Three steps, then this page shows where your money stands.")
        }
    }

    private func title(_ kind: DashboardStartStep.Kind) -> String {
        switch kind {
        case .account: return "Add an account"
        case .data: return "Import a statement or enter a balance"
        case .bill: return "Add a bill"
        }
    }

    private func explanation(_ kind: DashboardStartStep.Kind) -> String {
        switch kind {
        case .account: return "A bank account, savings, cash or pension."
        case .data: return "A file from your e-banking, or just today's balance."
        case .bill: return "Upload a QR-bill and Kept notices when it is paid."
        }
    }

    private func actionTitle(_ kind: DashboardStartStep.Kind) -> String {
        switch kind {
        case .account: return "Add account"
        case .data: return "Import statement"
        case .bill: return "Add bill"
        }
    }

    private func row(_ step: DashboardStartStep, next: Bool) -> some View {
        HStack(alignment: .top, spacing: 12) {
            Image(systemName: step.done ? "checkmark.circle.fill" : "circle")
                .foregroundStyle(step.done || next ? Color.accentColor : Color.secondary)
                .accessibilityLabel(step.done ? "Done" : "To do")
            VStack(alignment: .leading, spacing: 4) {
                Text(title(step.kind)).strikethrough(step.done)
                if !step.done {
                    Text(explanation(step.kind)).font(.caption).foregroundStyle(.secondary)
                    buttons(step.kind, next: next)
                }
            }
        }
    }

    private func buttons(_ kind: DashboardStartStep.Kind, next: Bool) -> some View {
        HStack(spacing: 16) {
            Button(actionTitle(kind)) { run(kind) }
                .fontWeight(next ? .semibold : .regular)
            if kind == .data && !dashboard.accounts.isEmpty {
                Button("Enter a balance") { enterBalance() }
            }
        }
        .buttonStyle(.borderless)
        .font(.subheadline)
    }

    private func run(_ kind: DashboardStartStep.Kind) {
        switch kind {
        case .account: router.tab = .accounts
        case .data: router.push(.importFiles)
        case .bill: router.push(.billNew)
        }
    }

    private func enterBalance() {
        if dashboard.accounts.count == 1, let single = dashboard.accounts.first {
            router.push(.account(single.id))
        } else {
            router.tab = .accounts
        }
    }
}
