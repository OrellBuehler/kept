import SwiftUI

/// This month: what is left, what came in and went out, and the top categories.
struct DashboardMonthSection: View {
    let dashboard: Dashboard
    let share: Bool

    @State private var showAll = false
    @Environment(\.formats) private var formats

    private var month: Dashboard.MonthSummary {
        share ? (dashboard.shareMonth ?? dashboard.month) : dashboard.month
    }

    private var spending: Dashboard.Spending {
        share ? dashboard.spending : (dashboard.spendingTotal ?? dashboard.spending)
    }

    var body: some View {
        totalsSection
        spendingSection
    }

    private var totalsSection: some View {
        let month: Dashboard.MonthSummary = self.month
        return Section("This month, " + formats.month(month.month)) {
            if month.totals.isEmpty {
                Text("No payments this month or last month.").foregroundStyle(.secondary)
            }
            ForEach(month.totals) { total in
                figures(total, month: month)
            }
            NavigationLink("Budgets", value: Route.budgets)
        }
    }

    @ViewBuilder
    private func figures(_ total: Dashboard.MonthSummary.Total, month: Dashboard.MonthSummary) -> some View {
        let previous = month.previousTotals.first {
            $0.currency == total.currency && ($0.income != 0 || $0.expenses != 0)
        }
        let name: String = formats.month(month.previousMonth)
        let netLabel: String = month.totals.count > 1 ? "Net " + total.currency : "Net"
        figure(netLabel, before: previous.map { before("So far. ", name, $0.net, total.currency) }) {
            AmountText(total.net, total.currency, tone: .signed, showPlus: true).font(.title2.weight(.semibold))
        }
        let income: String? = previous.flatMap { $0.income == total.income ? nil : before("", name, $0.income, total.currency) }
        figure("Income", before: income) { AmountText(total.income, total.currency) }
        let expenses: String? = previous.flatMap { $0.expenses == total.expenses ? nil : before("", name, -$0.expenses, total.currency) }
        figure("Expenses", before: expenses) { AmountText(-total.expenses, total.currency, tone: .negative) }
    }

    private func figure<Value: View>(_ label: String, before: String?, @ViewBuilder value: () -> Value) -> some View {
        VStack(alignment: .trailing, spacing: 2) {
            LabeledContent(label) { value() }
            if let before {
                Text(before).font(.caption).foregroundStyle(.secondary)
            }
        }
    }

    private func before(_ lead: String, _ month: String, _ amount: Int64, _ currency: String) -> String {
        lead + month + " had " + formats.money(amount, currency)
    }

    @ViewBuilder
    private var spendingSection: some View {
        let spending: Dashboard.Spending = self.spending
        if !spending.currencies.isEmpty || (spending.uncategorizedCount ?? 0) > 0 {
            Section("Spending by category") {
                ForEach(spending.currencies) { currency in
                    categoryRows(currency, month: spending.month, named: spending.currencies.count > 1)
                }
                if spending.currencies.isEmpty {
                    Text("No spending has a category yet.").foregroundStyle(.secondary)
                    NavigationLink("Set up categories", value: Route.settingsCategories)
                }
                if spending.currencies.contains(where: { $0.items.count > DashboardLogic.topCategories }) {
                    Button(showAll ? "Show fewer" : "Show all categories") { showAll.toggle() }
                }
                uncategorizedRow(spending)
            }
        }
    }

    @ViewBuilder
    private func categoryRows(_ currency: Dashboard.Spending.Currency, month: String, named: Bool) -> some View {
        if named {
            Text(currency.currency).font(.caption).foregroundStyle(.secondary)
        }
        let items: [Dashboard.Spending.Item] = showAll
            ? currency.items
            : Array(currency.items.prefix(DashboardLogic.topCategories))
        ForEach(Array(items.enumerated()), id: \.offset) { index, item in
            let color = Color(hex: item.color) ?? KeptColor.charts[index % KeptColor.charts.count]
            let query = DashboardLogic.paymentsQuery(item, currency: currency.currency, month: month)
            NavigationLink(value: query.map { Route.paymentsFiltered($0) }) {
                row(item, currency: currency, color: color)
            }
        }
    }

    private func row(_ item: Dashboard.Spending.Item, currency: Dashboard.Spending.Currency, color: Color) -> some View {
        VStack(spacing: 6) {
            HStack {
                Circle().fill(color).frame(width: 10, height: 10)
                Text(item.name.isEmpty ? "Uncategorized" : item.name).lineLimit(1)
                Spacer()
                AmountText(item.spent, currency.currency)
            }
            .font(.subheadline)
            ProgressBar(fraction: DashboardLogic.barFraction(item.spent, of: currency.total), color: color)
        }
        .padding(.vertical, 2)
    }

    @ViewBuilder
    private func uncategorizedRow(_ spending: Dashboard.Spending) -> some View {
        let count: Int = spending.uncategorizedCount ?? 0
        if count > 0 {
            let item = Dashboard.Spending.Item(categoryId: nil, name: "", color: nil, spent: 0)
            let query = DashboardLogic.paymentsQuery(item, currency: "", month: spending.month)
            NavigationLink(value: query.map { Route.paymentsFiltered($0) }) {
                Text(DashboardLogic.plural(count, "payment") + " without a category").font(.subheadline)
            }
        }
    }
}
