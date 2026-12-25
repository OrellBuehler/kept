import SwiftUI
import WidgetKit

struct BudgetWidget: Widget {
    var body: some WidgetConfiguration {
        StaticConfiguration(kind: "ch.orellbuehler.kept.budget", provider: SnapshotProvider()) { entry in
            BudgetWidgetView(entry: entry)
                .widgetURL(WidgetLink.budgets.url)
                .widgetCard()
        }
        .configurationDisplayName("Budget left")
        .description("What is left of this month's budgets. Amounts are hidden while the phone is locked.")
        .supportedFamilies([.systemSmall, .systemMedium, .accessoryRectangular, .accessoryCircular])
    }
}

private struct BudgetWidgetView: View {
    let entry: SnapshotEntry

    @Environment(\.widgetFamily) private var family

    var body: some View {
        if let budgets = entry.snapshot?.budgets, WidgetDates.isCurrent(month: budgets.month, at: entry.date) {
            if let budget = entry.snapshot?.mainBudget {
                content(budget, budgets)
            } else {
                WidgetHint(entry: entry, text: "No budgets")
            }
        } else {
            // Nothing yet, or last month's figures.
            WidgetHint.missing(entry)
        }
    }

    @ViewBuilder
    private func content(_ budget: WidgetSnapshot.Budget, _ budgets: WidgetSnapshot.Budgets) -> some View {
        switch family {
        case .accessoryCircular: circular(budget)
        case .accessoryRectangular: rectangular(budget)
        case .systemMedium: medium(budget, budgets)
        default: total(budget, budgets)
        }
    }

    /// Negative once the budget is spent.
    private func left(_ budget: WidgetSnapshot.Budget) -> some View {
        let rest = budget.budget - budget.spent
        return WidgetAmount(entry: entry, minor: rest, currency: budget.currency, whole: true)
            .foregroundStyle(rest < 0 ? AnyShapeStyle(KeptColor.negative) : AnyShapeStyle(.primary))
    }

    // MARK: Home Screen

    private func total(_ budget: WidgetSnapshot.Budget, _ budgets: WidgetSnapshot.Budgets) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            WidgetTitle(entry: entry, title: "Budget left", symbol: "chart.pie")
            left(budget).font(.title2.weight(.semibold))
            WidgetBar(spent: budget.spent, budget: budget.budget)
            Text(spentText(budget))
                .font(.caption)
                .foregroundStyle(.secondary)
                .lineLimit(2)
                .minimumScaleFactor(0.8)
                .privacySensitive()
            Spacer(minLength: 0)
            WidgetAge(entry: entry, loadedAt: budgets.loadedAt)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func spentText(_ budget: WidgetSnapshot.Budget) -> String {
        let spent = entry.formats.money(budget.spent, budget.currency, whole: true)
        let limit = entry.formats.money(budget.budget, budget.currency, whole: true)
        return "\(spent) of \(limit) spent"
    }

    private func medium(_ budget: WidgetSnapshot.Budget, _ budgets: WidgetSnapshot.Budgets) -> some View {
        HStack(alignment: .top, spacing: 16) {
            total(budget, budgets)
            VStack(alignment: .leading, spacing: 6) {
                ForEach(budget.categories.prefix(3)) { category in
                    row(category, budget.currency)
                }
                Spacer(minLength: 0)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private func row(_ category: WidgetSnapshot.Category, _ currency: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 4) {
                Text(category.name)
                    .lineLimit(1)
                    .shownWhileLocked(entry)
                    .frame(maxWidth: .infinity, alignment: .leading)
                WidgetAmount(entry: entry, minor: category.budget - category.spent, currency: currency, whole: true)
                    .foregroundStyle(.secondary)
                    .layoutPriority(1)
            }
            .font(.caption)
            WidgetBar(spent: category.spent, budget: category.budget)
        }
    }

    // MARK: Lock Screen

    private func rectangular(_ budget: WidgetSnapshot.Budget) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text("Budget left")
                .font(.headline)
                .lineLimit(1)
                .shownWhileLocked(entry)
            left(budget)
            WidgetBar(spent: budget.spent, budget: budget.budget)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func circular(_ budget: WidgetSnapshot.Budget) -> some View {
        Gauge(value: budgetFill(spent: budget.spent, budget: budget.budget)) {
            Image(systemName: "chart.pie")
        } currentValueLabel: {
            Text(entry.formats.percent(budgetFill(spent: budget.spent, budget: budget.budget), decimals: 0))
        }
        .gaugeStyle(.accessoryCircularCapacity)
        .privacySensitive()
    }
}
