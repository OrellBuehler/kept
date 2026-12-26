import Charts
import SwiftUI

/// Net worth per currency, what of it is available or invested, and the chart below.
struct DashboardNetWorthSection: View {
    let dashboard: Dashboard
    let share: Bool
    let store: PageStore<DashboardPage>

    @Environment(\.formats) private var formats

    private static let ranges: [(value: String, label: String)] = [
        ("3m", "3M"), ("6m", "6M"), ("12m", "12M"), ("all", "All"),
    ]

    var body: some View {
        Section("Net worth") {
            if dashboard.netWorth.totals.isEmpty {
                Text("No active accounts to total up.").foregroundStyle(.secondary)
            } else {
                ForEach(dashboard.netWorth.totals) { total in
                    currencyRows(total)
                }
                rangePicker
            }
        }
    }

    private var rangePicker: some View {
        let range = Binding<String>(
            get: { store.query["range"] ?? "12m" },
            set: { value in
                store.query["range"] = value
                Task { await store.load() }
            }
        )
        return Picker("Range", selection: range) {
            ForEach(Self.ranges, id: \.value) { item in
                Text(item.label).tag(item.value)
            }
        }
        .pickerStyle(.segmented)
    }

    @ViewBuilder
    private func currencyRows(_ total: Dashboard.NetWorth.Total) -> some View {
        let value: Int64 = share ? total.shareBalance : total.balance
        AmountText(value, total.currency, tone: .negative)
            .font(.title.weight(.semibold))
        availableRow(total.currency, value: value)
        investedRow(total.currency)
        chartRow(total.currency)
    }

    @ViewBuilder
    private func availableRow(_ currency: String, value: Int64) -> some View {
        let liquidity = (dashboard.liquidity ?? []).first { $0.currency == currency }
        if let liquidity, let now = DashboardLogic.availableNow(liquidity, value: value, share: share) {
            DashboardAvailableRow(
                liquidity: liquidity,
                share: share,
                now: now,
                notCounted: DashboardLogic.notCounted(dashboard)
            )
        }
    }

    @ViewBuilder
    private func investedRow(_ currency: String) -> some View {
        if let invested = (dashboard.invested ?? []).first(where: { $0.currency == currency }) {
            let worth: Int64 = share ? invested.shareValue : invested.value
            let gain: Int64 = share ? invested.shareGain : invested.gain
            NavigationLink(value: Route.investments) {
                LabeledContent(invested.estimated ? "Invested (estimated)" : "Invested") {
                    VStack(alignment: .trailing, spacing: 2) {
                        AmountText(worth, currency)
                        gainText(gain, value: worth)
                    }
                }
            }
        }
    }

    @ViewBuilder
    private func gainText(_ gain: Int64, value: Int64) -> some View {
        if let fraction = DashboardLogic.gainFraction(gain: gain, value: value) {
            let text: String = (gain > 0 ? "+" : "") + formats.percent(fraction)
            let color: Color = gain > 0 ? KeptColor.positive : gain < 0 ? KeptColor.negative : Color.secondary
            Text(text).font(.caption).foregroundStyle(color)
        }
    }

    @ViewBuilder
    private func chartRow(_ currency: String) -> some View {
        let netWorth = dashboard.netWorth
        let series: [Dashboard.CurrencySeries] = share ? (netWorth.shareSeries ?? netWorth.series) : netWorth.series
        let points = series.first { $0.currency == currency }?.points ?? []
        if points.count >= 2 {
            DashboardNetWorthChart(points: points)
        } else {
            Text("Not enough history yet for a chart.").font(.footnote).foregroundStyle(.secondary)
        }
    }
}

/// "Available now"; a tap explains it.
private struct DashboardAvailableRow: View {
    let liquidity: Dashboard.Liquidity
    let share: Bool
    let now: Int64
    let notCounted: [String]

    @State private var showing = false

    var body: some View {
        Button {
            showing = true
        } label: {
            LabeledContent("Available now") { AmountText(now, liquidity.currency) }
        }
        .tint(.primary)
        .sheet(isPresented: $showing) {
            DashboardAvailableSheet(liquidity: liquidity, share: share, notCounted: notCounted)
        }
    }
}

/// What "Available now" means: what comes free after a notice period, and what is left out.
private struct DashboardAvailableSheet: View {
    let liquidity: Dashboard.Liquidity
    let share: Bool
    let notCounted: [String]

    @Environment(Router.self) private var router
    @Environment(\.dismiss) private var dismiss
    @Environment(\.formats) private var formats

    var body: some View {
        NavigationStack {
            List {
                Section {
                    Text("Money you can spend right away.")
                }
                if !liquidity.ladder.isEmpty {
                    Section("More after a notice period") {
                        ForEach(Array(liquidity.ladder.enumerated()), id: \.offset) { _, step in
                            stepRow(step)
                        }
                    }
                }
                if !notCounted.isEmpty {
                    leftOut
                }
            }
            .navigationTitle("Available now")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }
                }
            }
        }
    }

    private var leftOut: some View {
        let names: String = notCounted.joined(separator: ", ")
        return Section {
            Text("Not counted: \(names).").font(.footnote).foregroundStyle(.secondary)
            Button("Change in preferences") {
                dismiss()
                router.push(.settingsPreferences)
            }
        }
    }

    private func stepRow(_ step: Dashboard.Liquidity.Step) -> some View {
        let months: String = step.months == 1 ? "1 month's notice" : "\(step.months) months' notice"
        let names: String = step.accounts.map(\.name).joined(separator: ", ")
        let amount: Int64 = share ? step.shareBalance : step.balance
        return ValueRow("from " + formats.date(step.availableFrom), subtitle: months + ": " + names) {
            AmountText(amount, liquidity.currency, tone: .signed, showPlus: true)
        }
    }
}

/// Net worth over time: a line with a soft fill.
private struct DashboardNetWorthChart: View {
    let points: [Dashboard.CurrencySeries.Point]

    private struct Sample: Identifiable {
        let date: Date
        let amount: Double
        var id: Date { date }
    }

    private var data: [Sample] {
        points.compactMap { point in
            Formats.parseDate(point.date).map { Sample(date: $0, amount: Double(point.amount) / 100) }
        }
    }

    var body: some View {
        let data = data
        let low = data.map(\.amount).min() ?? 0
        Chart(data) { item in
            AreaMark(x: .value("Date", item.date), yStart: .value("Low", low), yEnd: .value("Amount", item.amount))
                .foregroundStyle(
                    LinearGradient(
                        colors: [Color.accentColor.opacity(0.22), Color.accentColor.opacity(0)],
                        startPoint: .top,
                        endPoint: .bottom
                    )
                )
            LineMark(x: .value("Date", item.date), y: .value("Amount", item.amount))
                .foregroundStyle(Color.accentColor)
                .lineStyle(StrokeStyle(lineWidth: 2, lineCap: .round, lineJoin: .round))
        }
        .chartYAxis(.hidden)
        .chartYScale(domain: .automatic(includesZero: false))
        .frame(height: 140)
        .accessibilityHidden(true)
    }
}
