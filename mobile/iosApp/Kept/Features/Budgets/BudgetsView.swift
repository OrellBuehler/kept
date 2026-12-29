import SwiftUI

/// What the budget form edits: a new budget (`row` nil) or an existing one.
struct BudgetsEditor: Identifiable {
    let id = UUID()
    let row: BudgetsPage.Row?
    let currency: String
    var categoryId: String?
    var period = BudgetsPage.Period.month
}

/// Monthly and yearly budgets per category: what is left first, then each budget, month by month.
struct BudgetsView: View {
    @State private var store = PageStore<BudgetsPage>(path: "budgets")
    @State private var editor: BudgetsEditor?
    @State private var deleting: BudgetsPage.Row?
    /// Spending without a budget, open or folded per currency once tapped.
    @State private var unbudgetedOpen: [String: Bool] = [:]
    @Environment(Router.self) private var router
    @Environment(\.formats) private var formats
    @Environment(\.session) private var session

    var body: some View {
        PageView("Budgets", store: store) { page in
            content(page)
        }
        .toolbar { toolbar }
        .sheet(item: $editor) { item in
            sheet(item)
        }
        .confirmationDialog(
            "Delete this budget?",
            isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }),
            titleVisibility: .visible,
            presenting: deleting
        ) { row in
            Button("Delete", role: .destructive) { Task { await delete(row) } }
        } message: { row in
            Text("The budget for \(row.categoryName) is removed. Your payments are not affected.")
        }
    }

    private var expenseCategories: [BudgetsPage.Category] {
        let all = store.state.value?.categories ?? []
        return all.filter { $0.kind == "expense" }
    }

    @ToolbarContentBuilder
    private var toolbar: some ToolbarContent {
        ToolbarItem(placement: .primaryAction) {
            Button {
                editor = BudgetsEditor(row: nil, currency: "")
            } label: {
                Image(systemName: "plus")
            }
            .accessibilityLabel("Add budget")
            .disabled(store.state.value == nil || expenseCategories.isEmpty)
        }
    }

    @ViewBuilder
    private func content(_ page: BudgetsPage) -> some View {
        let expense = page.categories.filter { $0.kind == "expense" }
        List {
            monthSection(page)
            if page.hasShared { basisSection(page) }
            if expense.isEmpty {
                emptyCategories
            } else if page.report.currencies.isEmpty {
                emptyBudgets(page)
            } else {
                ForEach(page.report.currencies) { report in
                    currencySections(report, page: page)
                }
            }
        }
    }

    private func monthSection(_ page: BudgetsPage) -> some View {
        Section {
            HStack {
                Button {
                    go(to: page.previousMonth)
                } label: {
                    Image(systemName: "chevron.left")
                }
                .buttonStyle(.borderless)
                .accessibilityLabel("Previous month")
                Spacer()
                VStack(spacing: 2) {
                    Text(formats.month(page.month)).font(.headline)
                    if page.month != page.currentMonth {
                        Button("This month") { go(to: page.currentMonth) }
                            .buttonStyle(.borderless)
                            .font(.caption)
                    }
                }
                Spacer()
                Button {
                    go(to: page.nextMonth)
                } label: {
                    Image(systemName: "chevron.right")
                }
                .buttonStyle(.borderless)
                .accessibilityLabel("Next month")
            }
        }
    }

    private func basisSection(_ page: BudgetsPage) -> some View {
        let selection = Binding<String>(
            get: { page.basis },
            set: { value in
                store.query["basis"] = value
                Task { await store.load() }
            }
        )
        return Section {
            Picker("Count shared accounts", selection: selection) {
                Text("My share").tag("share")
                Text("Total").tag("total")
            }
            .pickerStyle(.segmented)
        }
    }

    private var emptyCategories: some View {
        Section {
            ContentUnavailableView {
                Label("Create a category first", systemImage: "tag")
            } description: {
                Text("Budgets are set per expense category. Add categories in the settings, then give each payment a category.")
            } actions: {
                Button("Manage categories") { router.push(.settingsCategories) }
                    .buttonStyle(.borderedProminent)
            }
        }
    }

    private func emptyBudgets(_ page: BudgetsPage) -> some View {
        Section {
            ContentUnavailableView {
                Label("No budgets yet", systemImage: "chart.pie")
            } description: {
                Text("A budget is a monthly or yearly spending limit for a category. You then see what is left of it.")
            } actions: {
                Button("Add budget") { editor = BudgetsEditor(row: nil, currency: "") }
                    .buttonStyle(.borderedProminent)
            }
        }
    }

    @ViewBuilder
    private func currencySections(_ report: BudgetsPage.CurrencyReport, page: BudgetsPage) -> some View {
        let yearly: [BudgetsPage.Row] = report.yearly?.rows ?? []
        if yearly.isEmpty || !report.rows.isEmpty || !report.unbudgeted.isEmpty {
            monthlySection(report, yearly: yearly, page: page)
        }
        if let budgets = report.yearly, !yearly.isEmpty {
            yearlySection(budgets, currency: report.currency, page: page)
        }
    }

    private func yearlySection(_ budgets: BudgetsPage.Budgets, currency: String, page: BudgetsPage) -> some View {
        Section {
            leftSummary(budgets, currency: currency, period: .year, month: page.month)
            ForEach(BudgetsLogic.closestToLimit(budgets.rows)) { row in
                budgetRow(row, currency: currency, month: page.month, period: .year)
            }
        }
    }

    private func monthlySection(
        _ report: BudgetsPage.CurrencyReport,
        yearly: [BudgetsPage.Row],
        page: BudgetsPage
    ) -> some View {
        Section {
            summary(report, month: page.month)
            ForEach(BudgetsLogic.closestToLimit(report.rows)) { row in
                let without = BudgetsLogic.leftOut(row, yearly: yearly)
                budgetRow(row, currency: report.currency, month: page.month, without: without)
            }
            if !report.unbudgeted.isEmpty {
                unbudgetedGroup(report, month: page.month)
            }
        } header: {
            if page.report.currencies.count > 1 { Text(report.currency) }
        }
    }

    @ViewBuilder
    private func summary(_ report: BudgetsPage.CurrencyReport, month: String) -> some View {
        if report.rows.isEmpty {
            let onlyYearly: Bool = !(report.yearly?.rows ?? []).isEmpty
            Text(onlyYearly ? "No monthly \(report.currency) budget yet" : "No \(report.currency) budget yet")
                .font(.headline)
            Button("Add budget") { editor = BudgetsEditor(row: nil, currency: report.currency) }
        } else {
            leftSummary(report.monthly, currency: report.currency, period: .month, month: month)
        }
    }

    private func leftSummary(
        _ budgets: BudgetsPage.Budgets,
        currency: String,
        period: BudgetsPage.Period,
        month: String
    ) -> some View {
        let left: Int64 = budgets.totalBudget - budgets.totalSpent
        let which: String = period == .year ? "your yearly budgets" : "your monthly budgets"
        let title: String = (left < 0 ? "Spent more than " : "Left in ") + which
        let figure: String = left < 0
            ? formats.money(-left, currency) + " over"
            : formats.money(left, currency)
        let spent: String = formats.money(budgets.totalSpent, currency)
        let budget: String = formats.money(budgets.totalBudget, currency)
        let until: String = period == .year ? ", up to the end of " + formats.month(month) : ""
        let over: [String] = budgets.rows.filter { $0.over }.map { BudgetsLogic.rowName(category: $0.categoryName, parent: $0.parentName) }
        let color: Color = left < 0 ? KeptColor.negative : Color.accentColor
        return VStack(alignment: .leading, spacing: 6) {
            Text(title).font(.caption).foregroundStyle(.secondary)
            Text(figure)
                .font(.title.weight(.semibold))
                .monospacedDigit()
                .foregroundStyle(left < 0 ? KeptColor.negative : Color.primary)
            ProgressBar(fraction: BudgetsLogic.fraction(spent: budgets.totalSpent, budget: budgets.totalBudget), color: color)
            Text("\(spent) spent of \(budget) budgeted\(until)").font(.caption).foregroundStyle(.secondary)
            if !over.isEmpty {
                Text("Over budget: " + over.joined(separator: ", "))
                    .font(.subheadline)
                    .foregroundStyle(KeptColor.negative)
            }
        }
        .padding(.vertical, 2)
    }

    private func unbudgetedGroup(_ report: BudgetsPage.CurrencyReport, month: String) -> some View {
        var total: Int64 = 0
        for item in report.unbudgeted { total += item.spent }
        let amount: String = formats.money(total, report.currency)
        let expanded = Binding<Bool>(
            get: { unbudgetedOpen[report.currency] ?? report.rows.isEmpty },
            set: { unbudgetedOpen[report.currency] = $0 }
        )
        return DisclosureGroup("Spent without a budget: \(amount)", isExpanded: expanded) {
            ForEach(report.unbudgeted) { item in
                unbudgetedRow(item, currency: report.currency, month: month)
            }
        }
    }

    /// `without` names the subcategories a monthly budget leaves out.
    private func budgetRow(
        _ row: BudgetsPage.Row,
        currency: String,
        month: String,
        period: BudgetsPage.Period = .month,
        without: String = ""
    ) -> some View {
        let color = Color(hex: row.color) ?? Color.accentColor
        let name = BudgetsLogic.rowName(category: row.categoryName, parent: row.parentName)
        let fraction = BudgetsLogic.fraction(spent: row.spent, budget: row.budget)
        let ofText: String = formats.money(row.spent, currency) + " of " + formats.money(row.budget, currency)
        let spentText: String = without.isEmpty ? ofText : ofText + " · without " + without + " (yearly budget)"
        let remainingText: String = row.over
            ? formats.money(-row.remaining, currency) + " over"
            : formats.money(row.remaining, currency) + " left"
        let barColor: Color = row.over ? KeptColor.negative : Color.accentColor
        let query = BudgetsLogic.paymentsQuery(row, currency: currency, month: month, period: period)
        return NavigationLink(value: query.map { Route.paymentsFiltered($0) }) {
            VStack(alignment: .leading, spacing: 6) {
                HStack {
                    Circle().fill(color).frame(width: 10, height: 10)
                    Text(name).lineLimit(1)
                    Spacer(minLength: 8)
                    Text(remainingText)
                        .font(.subheadline)
                        .monospacedDigit()
                        .lineLimit(1)
                        .foregroundStyle(row.over ? KeptColor.negative : Color.primary)
                }
                ProgressBar(fraction: fraction, color: barColor)
                HStack {
                    Text(spentText)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                    Spacer(minLength: 8)
                    Menu {
                        budgetActions(row, currency: currency, period: period)
                    } label: {
                        Image(systemName: "ellipsis")
                            .frame(width: 32, height: 24)
                            .contentShape(Rectangle())
                    }
                    // Borderless: otherwise a tap on it counts as a tap on the row.
                    .menuStyle(.button)
                    .buttonStyle(.borderless)
                    .accessibilityLabel("Actions for \(name)")
                }
            }
            .padding(.vertical, 2)
        }
        .swipeActions {
            Button(role: .destructive) {
                deleting = row
            } label: {
                Label("Delete", systemImage: "trash")
            }
        }
        .contextMenu {
            budgetActions(row, currency: currency, period: period)
        }
    }

    @ViewBuilder
    private func budgetActions(_ row: BudgetsPage.Row, currency: String, period: BudgetsPage.Period) -> some View {
        Button {
            editor = BudgetsEditor(row: row, currency: currency, period: period)
        } label: {
            Label("Edit", systemImage: "pencil")
        }
        Button(role: .destructive) {
            deleting = row
        } label: {
            Label("Delete", systemImage: "trash")
        }
    }

    private func unbudgetedRow(_ item: BudgetsPage.Unbudgeted, currency: String, month: String) -> some View {
        let color = Color(hex: item.color) ?? Color.secondary
        let name = BudgetsLogic.rowName(category: item.categoryName, parent: item.parentName)
        let query = BudgetsLogic.paymentsQuery(item, currency: currency, month: month)
        return NavigationLink(value: query.map { Route.paymentsFiltered($0) }) {
            HStack {
                Circle().fill(color).frame(width: 10, height: 10)
                Text(name).lineLimit(1)
                Spacer(minLength: 8)
                AmountText(item.spent, currency)
                Button {
                    editor = BudgetsEditor(row: nil, currency: currency, categoryId: item.categoryId)
                } label: {
                    Image(systemName: "plus.circle")
                }
                .buttonStyle(.borderless)
                .accessibilityLabel("Set a budget for \(name)")
            }
        }
    }

    private func sheet(_ item: BudgetsEditor) -> some View {
        let defaultCurrency = session?.preferences.defaultCurrency ?? "CHF"
        var preset: String? = item.categoryId
        if preset == nil, let report = store.state.value?.report {
            preset = BudgetsLogic.unusedCategory(report, categories: expenseCategories, currency: item.currency)
        }
        return BudgetsFormSheet(
            store: store,
            row: item.row,
            rowCurrency: item.currency,
            period: item.period,
            hasPeriods: store.state.value.map { BudgetsLogic.hasPeriods($0.report) } ?? false,
            categories: expenseCategories,
            presetCategoryId: preset,
            currencies: store.state.value?.currencies ?? [],
            defaultCurrency: defaultCurrency
        )
    }

    private func go(to month: String) {
        store.query["month"] = month
        Task { await store.load() }
    }

    private func delete(_ row: BudgetsPage.Row) async {
        var form = FormFields()
        form.set("id", row.budgetId)
        await store.submit("deleteBudget", form: form, showRefusal: true)
    }
}
