import Charts
import SwiftUI

/// The accounts as a short list; a row opens the chart and settings of one.
struct ForecastAccountsSection: View {
    let forecast: ForecastPage.Forecast
    let onOpen: (String) -> Void

    @State private var showQuiet = false
    @Environment(\.formats) private var formats

    var body: some View {
        let groups = ForecastLogic.accountGroups(forecast)
        Section("Accounts") {
            ForEach(groups.changing) { account in
                row(account)
            }
            if !groups.quiet.isEmpty {
                DisclosureGroup(quietTitle(groups.quiet.count, others: !groups.changing.isEmpty), isExpanded: $showQuiet) {
                    ForEach(groups.quiet) { account in
                        row(account)
                    }
                }
            }
        }
    }

    private func quietTitle(_ count: Int, others: Bool) -> String {
        let noun: String = others ? "other account" : "account"
        let verb: String = count == 1 ? "has" : "have"
        return DashboardLogic.plural(count, noun) + " " + verb + " nothing expected"
    }

    private func subtitle(_ account: ForecastPage.Account) -> String {
        var parts: [String] = []
        if let badge = ForecastLogic.badge(account) { parts.append(badge) }
        if account.hasBalance {
            let lowest: String = formats.money(account.lowest.balance, account.currency)
            parts.append("Lowest " + lowest + " on " + formats.date(account.lowest.date))
        } else {
            parts.append("No balance yet")
        }
        return parts.joined(separator: " · ")
    }

    private func row(_ account: ForecastPage.Account) -> some View {
        Button {
            onOpen(account.accountId)
        } label: {
            ValueRow(account.name, subtitle: subtitle(account)) {
                if account.hasBalance {
                    AmountText(account.startBalance, account.currency, tone: .negative)
                }
            }
        }
        .tint(.primary)
    }
}

/// One account: its balances, the projected line, and its settings.
struct ForecastAccountSheet: View {
    let store: PageStore<ForecastPage>
    let accountId: String

    @State private var settingsTarget: ForecastSettingsTarget?
    @Environment(Router.self) private var router
    @Environment(\.dismiss) private var dismiss
    @Environment(\.formats) private var formats

    var body: some View {
        NavigationStack {
            List {
                if let page = store.state.value,
                   let account = page.forecast.accounts.first(where: { $0.accountId == accountId })
                {
                    balances(account, to: page.forecast.to)
                    actions(account, settings: page.settings)
                }
            }
            .navigationTitle(store.state.value?.forecast.accounts.first { $0.accountId == accountId }?.name ?? "")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }
                }
            }
        }
        .sheet(item: $settingsTarget) { target in
            ForecastSettingsSheet(store: store, target: target)
        }
    }

    private func balances(_ account: ForecastPage.Account, to: String) -> some View {
        Section {
            if let badge = ForecastLogic.badge(account) {
                Label(badge, systemImage: "exclamationmark.triangle").foregroundStyle(KeptColor.negative)
            }
            if account.hasBalance {
                LabeledContent("Now") { AmountText(account.startBalance, account.currency, tone: .negative) }
                LabeledContent("Lowest, \(formats.date(account.lowest.date))") {
                    AmountText(account.lowest.balance, account.currency, tone: .negative)
                }
                LabeledContent("On \(formats.date(to))") {
                    AmountText(account.endBalance, account.currency, tone: .negative)
                }
            } else {
                LabeledContent("No balance yet. Expected change") {
                    AmountText(account.endBalance, account.currency, tone: .signed, showPlus: true)
                }
            }
            if account.points.count >= 2 {
                ForecastChart(points: account.points)
            }
        }
    }

    private func actions(_ account: ForecastPage.Account, settings: [ForecastPage.Setting]) -> some View {
        Section {
            Button("Warning limit and settings") {
                settingsTarget = ForecastSettingsTarget.make(account, settings: settings)
            }
            Button("Open account") {
                dismiss()
                router.push(.account(account.accountId))
            }
        }
    }
}

/// The projected balance of one account as a line.
private struct ForecastChart: View {
    let points: [ForecastPage.Point]

    private struct Sample: Identifiable {
        let date: Date
        let amount: Double
        var id: Date { date }
    }

    private var data: [Sample] {
        points.compactMap { point in
            Formats.parseDate(point.date).map { Sample(date: $0, amount: Double(point.balance) / 100) }
        }
    }

    var body: some View {
        let data = data
        Chart(data) { item in
            LineMark(x: .value("Date", item.date), y: .value("Balance", item.amount))
                .foregroundStyle(Color.accentColor)
                .lineStyle(StrokeStyle(lineWidth: 2, lineCap: .round, lineJoin: .round))
        }
        .chartYAxis(.hidden)
        .chartYScale(domain: .automatic(includesZero: false))
        .frame(height: 140)
        .accessibilityHidden(true)
    }
}
