import SwiftUI

private struct AccountsNewTarget: Identifiable {
    let id = "new"
    let institutionId: String
}

private struct AccountsInstitutionTarget: Identifiable {
    let institution: AccountsPage.Institution?
    var id: String { institution?.id ?? "new" }
}

/// The accounts tab: totals per currency, then the accounts by institution, archived ones folded.
struct AccountsView: View {
    @State private var store = PageStore<AccountsPage>(path: "accounts")
    @State private var showArchived = false
    @State private var newAccount: AccountsNewTarget?
    @State private var institutionTarget: AccountsInstitutionTarget?
    @State private var deleting: AccountsPage.Institution?
    @State private var confirmDelete = false
    @Environment(\.session) private var session
    @Environment(\.openURL) private var openURL

    var body: some View {
        PageView("Accounts", store: store) { page in
            content(page)
        }
        .reloadsBesideDetails(store)
        .toolbar { toolbar }
        .sheet(item: $newAccount) { target in
            AccountFormSheet(
                store: store,
                action: "createAccount",
                institutions: formInstitutions(),
                account: nil,
                defaultInstitutionId: target.institutionId,
                defaultCurrency: session?.preferences.defaultCurrency ?? "CHF"
            )
        }
        .sheet(item: $institutionTarget) { target in
            AccountsInstitutionSheet(store: store, institution: target.institution)
        }
        .confirmationDialog(
            "Delete \(deleting?.name ?? "bank or provider")?",
            isPresented: $confirmDelete,
            titleVisibility: .visible
        ) {
            Button("Delete", role: .destructive) {
                if let deleting {
                    var form = FormFields()
                    form.set("id", deleting.id)
                    Task { await store.submit("deleteInstitution", form: form, showRefusal: true) }
                }
            }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("Only a bank or provider without accounts can be deleted. Move or delete its accounts first.")
        }
    }

    @ToolbarContentBuilder
    private var toolbar: some ToolbarContent {
        ToolbarItem(placement: .primaryAction) {
            Button {
                newAccount = AccountsNewTarget(institutionId: "")
            } label: {
                Image(systemName: "plus")
            }
            .accessibilityLabel("Add account")
        }
        ToolbarItem(placement: .primaryAction) {
            Menu {
                Button {
                    institutionTarget = AccountsInstitutionTarget(institution: nil)
                } label: {
                    Label("Add bank or provider", systemImage: "building.columns")
                }
            } label: {
                Image(systemName: "ellipsis.circle")
            }
            .accessibilityLabel("More")
        }
    }

    private func formInstitutions() -> [AccountFormInstitution] {
        guard let page = store.state.value else { return [] }
        return page.institutions.map { AccountFormInstitution(id: $0.id, name: $0.name) }
    }

    @ViewBuilder
    private func content(_ page: AccountsPage) -> some View {
        if page.accounts.isEmpty && page.institutions.isEmpty {
            welcome
        } else {
            list(page)
        }
    }

    private var welcome: some View {
        ContentUnavailableView {
            Label("Welcome to Kept", systemImage: "building.columns")
        } description: {
            Text("Add an account, then import a statement to see your payments and balance.")
        } actions: {
            Button("Add account") { newAccount = AccountsNewTarget(institutionId: "") }
                .buttonStyle(.borderedProminent)
            Button("Add bank or provider") { institutionTarget = AccountsInstitutionTarget(institution: nil) }
        }
    }

    private func list(_ page: AccountsPage) -> some View {
        let archived = AccountsLogic.archivedAccounts(page).count
        return List {
            AccountsTotalsSection(totals: AccountsLogic.totals(page))
            if !showArchived && archived > 0 && archived == page.accounts.count {
                Text("All accounts are archived.").foregroundStyle(.secondary)
            }
            ForEach(AccountsLogic.groups(page, showArchived: showArchived)) { group in
                groupSection(group)
            }
            if archived > 0 {
                Section {
                    Button(showArchived ? "Hide archived (\(archived))" : "Show archived (\(archived))") {
                        showArchived.toggle()
                    }
                }
            }
        }
    }

    private func groupSection(_ group: AccountsGroup) -> some View {
        Section {
            if group.accounts.isEmpty {
                Text("No accounts yet.").foregroundStyle(.secondary)
            }
            ForEach(group.accounts) { account in
                AccountsRow(account: account)
            }
        } header: {
            groupHeader(group)
        }
    }

    @ViewBuilder
    private func groupHeader(_ group: AccountsGroup) -> some View {
        HStack {
            Text(group.institution?.name ?? "Other")
            Spacer()
            if let institution = group.institution {
                institutionMenu(institution)
            }
        }
    }

    private func institutionMenu(_ institution: AccountsPage.Institution) -> some View {
        Menu {
            Button {
                newAccount = AccountsNewTarget(institutionId: institution.id)
            } label: {
                Label("Add account", systemImage: "plus")
            }
            if let url = AccountsLogic.webURL(institution.websiteUrl) {
                Button {
                    openURL(url)
                } label: {
                    Label("Open website", systemImage: "arrow.up.right.square")
                }
            }
            Button {
                institutionTarget = AccountsInstitutionTarget(institution: institution)
            } label: {
                Label("Edit bank or provider", systemImage: "pencil")
            }
            Button(role: .destructive) {
                deleting = institution
                confirmDelete = true
            } label: {
                Label("Delete", systemImage: "trash")
            }
        } label: {
            Image(systemName: "ellipsis.circle")
        }
    }
}

private struct AccountsTotalsSection: View {
    let totals: [AccountsTotal]

    var body: some View {
        if !totals.isEmpty {
            Section {
                ForEach(totals) { total in
                    row(total)
                }
            }
        }
    }

    private func row(_ total: AccountsTotal) -> some View {
        let label: String = totals.count > 1 ? "Total " + total.currency : "Total"
        return VStack(alignment: .leading, spacing: 2) {
            Text(label).font(.caption).foregroundStyle(.secondary)
            AmountText(total.sum, total.currency, tone: .negative)
                .font(.title.weight(.semibold))
            if total.shared {
                HStack(spacing: 4) {
                    Text("My share")
                    AmountText(total.share, total.currency)
                }
                .font(.caption)
                .foregroundStyle(.secondary)
            }
        }
    }
}

/// One account in a list: name, what is special about it, balance, and a hint when the last import or check is old.
struct AccountsRow: View {
    let account: AccountsPage.Account

    @Environment(\.openURL) private var openURL

    var body: some View {
        NavigationLink(value: Route.account(account.id)) {
            HStack(alignment: .top, spacing: 12) {
                IconBadge(AccountsLogic.typeIcon(account.type), tint: Color(hex: account.institution?.color) ?? .accentColor)
                details
                Spacer(minLength: 8)
                balance.layoutPriority(1)
            }
        }
        .marksOpen(.account(account.id))
        .swipeActions(edge: .leading, allowsFullSwipe: false) { websiteAction }
        .contextMenu { websiteAction }
    }

    @ViewBuilder
    private var websiteAction: some View {
        if let url = AccountsLogic.portalURL(own: account.websiteUrl, institution: account.institution?.websiteUrl) {
            Button {
                openURL(url)
            } label: {
                Label("Website", systemImage: "arrow.up.right.square")
            }
        }
    }

    private var details: some View {
        let text = AccountsLogic.rowDetails(
            type: account.type,
            shareBps: account.shareBps,
            noticeMonths: account.noticeMonths,
            lastBookingDate: account.lastBookingDate,
            balance: account.balance,
            archived: account.archived
        )
        return VStack(alignment: .leading, spacing: 3) {
            Text(account.name).lineLimit(2)
            if !text.isEmpty {
                Text(text).font(.caption).foregroundStyle(.secondary)
            }
            staleLine
        }
    }

    @ViewBuilder
    private var staleLine: some View {
        let now = Int64(Date().timeIntervalSince1970 * 1000)
        if !account.archived && AccountsLogic.isSpending(account.type),
           let label = AccountsLogic.staleLabel(lastImportAt: account.lastImportAt, lastCheckedAt: account.lastCheckedAt, now: now)
        {
            Label(label, systemImage: "exclamationmark.triangle")
                .font(.caption)
                .foregroundStyle(KeptColor.warning)
        }
    }

    private var balance: some View {
        VStack(alignment: .trailing, spacing: 2) {
            AmountText(account.balance, account.currency, tone: .negative)
                .font(.headline)
            if account.shareBps < AccountsLogic.fullShareBps {
                HStack(spacing: 3) {
                    Text("My share").font(.caption2)
                    AmountText(account.shareBalance, account.currency).font(.caption2)
                }
                .foregroundStyle(.secondary)
            }
        }
    }
}
