import SwiftUI

/// Which security the form sheet edits; `security == nil` adds one.
struct InvestmentsFormTarget: Identifiable {
    let id: String
    let security: InvestmentsPage.Security?
}

/// What the investments are worth, what is held, and each security in its own sheet.
struct InvestmentsView: View {
    @State private var store = PageStore<InvestmentsPage>(path: "investments")
    @State private var formTarget: InvestmentsFormTarget?
    @State private var showDetail = false
    @State private var notHeldOpen = false
    @Environment(Router.self) private var router
    @Environment(\.formats) private var formats
    @Environment(\.session) private var session

    private var defaultCurrency: String { session?.preferences.defaultCurrency ?? "CHF" }

    var body: some View {
        PageView("Investments", store: store) { page in
            content(page)
        }
        .toolbar {
            ToolbarItemGroup(placement: .primaryAction) {
                addTradeButton
                actionsMenu
            }
        }
        .sheet(item: $formTarget) { target in
            InvestmentsSecuritySheet(
                store: store,
                security: target.security,
                defaultCurrency: defaultCurrency,
                canLookup: store.state.value?.marketData.canLookup ?? false,
                lookupEnabled: store.state.value?.marketData.enabled ?? false
            )
        }
        .sheet(isPresented: $showDetail, onDismiss: { closeDetail() }) {
            InvestmentsDetailSheet(
                store: store,
                defaultCurrency: defaultCurrency,
                onDelete: { (security: InvestmentsPage.Security) in
                    Task { await deleteSecurity(security) }
                },
                onAccount: { (id: String) in router.push(.account(id)) }
            )
        }
    }

    /// The main action: trades are added on the page of their account.
    @ViewBuilder
    private var addTradeButton: some View {
        if let page = store.state.value, !page.securities.isEmpty {
            let accounts = page.tradeAccounts ?? []
            if accounts.count == 1 {
                Button("Add trade") { router.push(.account(accounts[0].id)) }
            } else if accounts.count > 1 {
                Menu("Add trade") {
                    Section("Which account?") {
                        ForEach(accounts) { account in
                            Button(account.name + " (" + account.currency + ")") {
                                router.push(.account(account.id))
                            }
                        }
                    }
                }
            }
        }
    }

    private var actionsMenu: some View {
        Menu {
            Button {
                openForm()
            } label: {
                Label("Add security", systemImage: "plus")
            }
            Button {
                router.push(.settingsMarketData)
            } label: {
                Label("Automatic prices", systemImage: "gearshape")
            }
        } label: {
            Image(systemName: "ellipsis.circle")
        }
        .accessibilityLabel("More actions")
    }

    @ViewBuilder
    private func content(_ page: InvestmentsPage) -> some View {
        if page.securities.isEmpty {
            emptyState(noAccount: (page.tradeAccounts ?? []).isEmpty)
        } else {
            List {
                totalsSections(page.overview.totals)
                holdingsSection(page)
            }
        }
    }

    private func emptyState(noAccount: Bool) -> some View {
        let text: String = noAccount
            ? "Add an investment account first. Then record what you buy and see what it is worth."
            : "Record what you bought to see what it is worth and whether you are up or down."
        return ContentUnavailableView {
            Label("Track your investments", systemImage: "chart.line.uptrend.xyaxis")
        } description: {
            Text(text)
        } actions: {
            Button(noAccount ? "Go to accounts" : "Add security") {
                if noAccount { router.tab = .accounts } else { openForm() }
            }
            .buttonStyle(.borderedProminent)
        }
    }

    // MARK: Totals

    private func totalsSections(_ totals: [InvestmentsPage.Total]) -> some View {
        ForEach(totals) { total in
            Section {
                totalView(total, several: totals.count > 1)
            }
        }
    }

    private func totalView(_ total: InvestmentsPage.Total, several: Bool) -> some View {
        let title: String = several ? "Value in " + total.currency : "Value"
        return VStack(alignment: .leading, spacing: 4) {
            Text(title).font(.caption).foregroundStyle(.secondary)
            AmountText(total.value, total.currency).font(.title.weight(.semibold))
            gainLine(total)
            HStack(spacing: 4) {
                Text("Cost")
                Text(formats.money(total.cost, total.currency)).monospacedDigit()
            }
            .font(.subheadline)
            .foregroundStyle(.secondary)
            if total.estimated {
                Text("Estimate: an exchange rate is missing, so some holdings count at cost.")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
        }
    }

    private func gainLine(_ total: InvestmentsPage.Total) -> some View {
        let basisPoints = InvestmentsText.gainBasisPoints(gain: total.gain, cost: total.cost)
        return HStack(spacing: 4) {
            Text("Gain")
            AmountText(total.gain, total.currency, tone: .signed, showPlus: true)
            if let basisPoints {
                Text("(" + formats.signedPercent(basisPoints: basisPoints) + ")").foregroundStyle(.secondary)
            }
        }
        .font(.subheadline)
    }

    // MARK: Holdings

    private func holdingsSection(_ page: InvestmentsPage) -> some View {
        let rest = page.notHeld
        return Section {
            if page.overview.securities.isEmpty {
                noHoldings(noAccount: (page.tradeAccounts ?? []).isEmpty)
            }
            ForEach(page.overview.securities) { group in
                holdingRow(group)
            }
            if !rest.isEmpty {
                DisclosureGroup("Not held right now (\(rest.count))", isExpanded: $notHeldOpen) {
                    ForEach(rest) { security in
                        notHeldRow(security)
                    }
                }
            }
        } header: {
            Text("Holdings")
        }
    }

    @ViewBuilder
    private func noHoldings(noAccount: Bool) -> some View {
        if noAccount {
            Text("Add an investment account, then record what you buy.").foregroundStyle(.secondary)
            Button("Go to accounts") { router.tab = .accounts }
        } else {
            Text("Nothing held yet. Add a trade to record what you bought.").foregroundStyle(.secondary)
        }
    }

    private func holdingSubtitle(_ group: InvestmentsPage.Group) -> String {
        let quantity = InvestmentsText.format(group.quantity, locale: formats.locale)
        let price = InvestmentsText.format(group.price, locale: formats.locale, minFraction: 2)
        return "\(quantity) × \(price) \(group.currency)"
    }

    private func holdingRow(_ group: InvestmentsPage.Group) -> some View {
        Button {
            Task { await openDetail(group.securityId) }
        } label: {
            ValueRow(group.name, subtitle: holdingSubtitle(group)) {
                ForEach(group.totals) { total in
                    AmountText(total.value, total.currency)
                    InvestmentsGainText(gain: total.gain, currency: total.currency, estimated: total.estimated)
                }
            }
        }
        .tint(.primary)
    }

    private func notHeldRow(_ security: InvestmentsPage.Security) -> some View {
        let subtitle: String = InvestmentsText.kindLabel(security.kind) + " · " + security.currency
        return Button {
            Task { await openDetail(security.id) }
        } label: {
            ValueRow(security.name, subtitle: subtitle)
        }
        .tint(.primary)
    }

    // MARK: Actions

    private func openForm() {
        store.formErrors = [:]
        formTarget = InvestmentsFormTarget(id: "new", security: nil)
    }

    private func openDetail(_ securityId: String) async {
        store.formErrors = [:]
        store.query["prices"] = securityId
        store.query["all"] = nil
        await store.load()
        if store.state.value?.priceHistory != nil {
            showDetail = true
        } else {
            store.query["prices"] = nil
        }
    }

    private func closeDetail() {
        store.query["prices"] = nil
        store.query["all"] = nil
        Task { await store.load() }
    }

    private func deleteSecurity(_ security: InvestmentsPage.Security) async {
        store.query["prices"] = nil
        store.query["all"] = nil
        var form = FormFields()
        form.set("securityId", security.id)
        await store.submit("deleteSecurity", form: form, showRefusal: true)
    }
}

/// The gain under a value; unknown while the value is only an estimate.
struct InvestmentsGainText: View {
    let gain: Int64
    let currency: String
    let estimated: Bool

    var body: some View {
        if estimated {
            Text("gain unknown").font(.caption).foregroundStyle(.secondary)
        } else {
            AmountText(gain, currency, tone: .signed, showPlus: true).font(.caption)
        }
    }
}
