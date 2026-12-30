import SwiftUI

/// Subscriptions, rent, salary and other payments that repeat, detected from the transactions.
struct RecurringView: View {
    @State private var store = PageStore<RecurringPage>(path: "recurring")
    @State private var editing: RecurringPage.Series?
    @State private var dismissedOpen = false
    @Environment(Router.self) private var router
    @Environment(\.formats) private var formats

    var body: some View {
        PageView("Recurring", store: store) { page in
            content(page)
        }
        .sheet(item: $editing) { series in
            RecurringEditSheet(store: store, series: series, cancelByDays: store.state.value?.cancelByDays)
        }
    }

    @ViewBuilder
    private func content(_ page: RecurringPage) -> some View {
        List {
            if page.series.isEmpty {
                emptyState
            } else {
                confirmedSections(page)
                suggestedSection(page)
                dismissedSection(page)
            }
        }
    }

    private var emptyState: some View {
        Section {
            ContentUnavailableView {
                Label("No recurring payments found", systemImage: "repeat")
            } description: {
                Text("Import a few months of statements. Anything you pay or receive regularly shows up here.")
            } actions: {
                Button("Import statement") { router.push(.importFiles) }
                    .buttonStyle(.borderedProminent)
            }
        }
    }

    @ViewBuilder
    private func confirmedSections(_ page: RecurringPage) -> some View {
        let out = RecurringLogic.confirmed(page.series, outgoing: true)
        let income = RecurringLogic.confirmed(page.series, outgoing: false)
        let both = !out.isEmpty && !income.isEmpty
        if !out.isEmpty || !income.isEmpty {
            totalsSection(page.totals)
        }
        group(both ? "Money out" : nil, out)
        group(both ? "Money in" : nil, income)
    }

    private func totalsSection(_ totals: [RecurringPage.Total]) -> some View {
        Section {
            ForEach(totals) { total in
                totalRow(total)
            }
        }
    }

    private func totalRow(_ total: RecurringPage.Total) -> some View {
        let annual: String = formats.money(total.outflowAnnual, total.currency)
        let income: String = formats.money(total.inflowAnnual, total.currency)
        return VStack(alignment: .leading, spacing: 2) {
            Text("Confirmed, per month").font(.caption).foregroundStyle(.secondary)
            AmountText(total.outflowMonthly, total.currency)
                .font(.title.weight(.semibold))
            Text("\(annual) a year").font(.caption).foregroundStyle(.secondary)
            if total.inflowAnnual > 0 {
                Text("Income \(income) a year").font(.caption).foregroundStyle(.secondary)
            }
        }
    }

    @ViewBuilder
    private func group(_ title: String?, _ items: [RecurringPage.Series]) -> some View {
        if !items.isEmpty {
            Section {
                ForEach(items) { series in
                    seriesRow(series)
                }
            } header: {
                if let title { Text(title) }
            }
        }
    }

    @ViewBuilder
    private func suggestedSection(_ page: RecurringPage) -> some View {
        let items = RecurringLogic.series(page.series, status: "suggested")
        group("\(items.count) new to check", items)
    }

    @ViewBuilder
    private func dismissedSection(_ page: RecurringPage) -> some View {
        let items = RecurringLogic.series(page.series, status: "dismissed")
        if !items.isEmpty {
            Section {
                DisclosureGroup("Dismissed (\(items.count))", isExpanded: $dismissedOpen) {
                    ForEach(items) { series in
                        seriesRow(series)
                    }
                }
            }
        }
    }

    private func seriesRow(_ series: RecurringPage.Series) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Button {
                editing = series
            } label: {
                RecurringRow(series: series, cancelByDays: store.state.value?.cancelByDays)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            rowButtons(series)
        }
        .swipeActions(edge: .trailing) {
            if series.status == "dismissed" {
                actionButton("Restore", "restore", "arrow.uturn.backward", series)
            } else {
                actionButton("Dismiss", "dismiss", "xmark", series)
            }
        }
        .swipeActions(edge: .leading) {
            if series.status == "suggested" {
                actionButton("Confirm", "confirm", "checkmark", series)
            }
        }
        .contextMenu {
            if series.status == "suggested" {
                actionButton("Confirm", "confirm", "checkmark", series)
            }
            if series.status == "dismissed" {
                actionButton("Restore", "restore", "arrow.uturn.backward", series)
            } else {
                actionButton("Dismiss", "dismiss", "xmark", series)
            }
            Button {
                editing = series
            } label: {
                Label("Edit", systemImage: "pencil")
            }
        }
    }

    @ViewBuilder
    private func rowButtons(_ series: RecurringPage.Series) -> some View {
        if series.status == "suggested" {
            HStack(spacing: 8) {
                actionButton("Confirm", "confirm", "checkmark", series)
                    .buttonStyle(.bordered)
                actionButton("Dismiss", "dismiss", "xmark", series)
                    .buttonStyle(.borderless)
            }
            .disabled(store.busy)
        } else if series.status == "dismissed" {
            actionButton("Restore", "restore", "arrow.uturn.backward", series)
                .buttonStyle(.bordered)
                .disabled(store.busy)
        }
    }

    private func actionButton(_ title: String, _ action: String, _ image: String, _ series: RecurringPage.Series) -> some View {
        Button {
            Task { await run(action, series) }
        } label: {
            Label(title, systemImage: image)
        }
    }

    private func run(_ action: String, _ series: RecurringPage.Series) async {
        var form = FormFields()
        form.set("id", series.id)
        await store.submit(action, form: form, showRefusal: true)
    }
}

/// One detected series: name, interval, next date and amount; what needs attention below.
struct RecurringRow: View {
    let series: RecurringPage.Series
    let cancelByDays: Int?
    @Environment(\.formats) private var formats

    var body: some View {
        HStack(alignment: .firstTextBaseline) {
            VStack(alignment: .leading, spacing: 3) {
                Text(series.name).lineLimit(2)
                Text(detail).font(.caption).foregroundStyle(.secondary)
                if series.status != "dismissed", let change = series.priceChange {
                    Text(priceText(change)).font(.caption).foregroundStyle(KeptColor.warning)
                }
                if let cancel = RecurringLogic.cancelText(series, date: { formats.date($0) }) {
                    let soon = RecurringLogic.cancelSoon(series, cancelByDays: cancelByDays)
                    Text(cancel).font(.caption).foregroundStyle(soon ? KeptColor.warning : Color.secondary)
                }
                if series.overdue && series.status == "confirmed" {
                    Text("Overdue, not seen yet").font(.caption).foregroundStyle(KeptColor.warning)
                }
            }
            Spacer(minLength: 8)
            AmountText(series.amount, series.currency, tone: .signed)
        }
        .padding(.vertical, 2)
    }

    private var detail: String {
        let cadence: String = RecurringLogic.cadenceLabel(series.cadence)
        if series.status == "dismissed" { return cadence }
        let next: String = series.accountClosed == true
            ? RecurringLogic.archivedText(series.status)
            : "next " + formats.date(series.nextExpected)
        return cadence + " \u{00B7} " + next
    }

    private func priceText(_ change: RecurringPage.PriceChange) -> String {
        let previous: String = formats.money(abs(change.previous), series.currency)
        let latest: String = formats.money(abs(change.latest), series.currency)
        return "Price changed from " + previous + " to " + latest
    }
}

/// Edits the name, interval and amount of a series.
struct RecurringEditSheet: View {
    let store: PageStore<RecurringPage>
    let series: RecurringPage.Series
    let cancelByDays: Int?

    @Environment(\.dismiss) private var dismiss
    @Environment(\.formats) private var formats
    @State private var name: String
    @State private var cadence: String
    @State private var amount: String
    @State private var cancelBy: String

    init(store: PageStore<RecurringPage>, series: RecurringPage.Series, cancelByDays: Int?) {
        self.store = store
        self.series = series
        self.cancelByDays = cancelByDays
        _cancelBy = State(initialValue: series.cancelBy ?? "")
        _name = State(initialValue: series.name)
        _cadence = State(initialValue: series.cadence)
        _amount = State(initialValue: RecurringLogic.amountText(series.amount, series.currency))
    }

    var body: some View {
        FormSheet(
            "Edit recurring payment",
            busy: store.busy,
            error: store.formErrors["form"],
            onSubmit: { await save() },
            content: { fields }
        )
    }

    @ViewBuilder
    private var fields: some View {
        Section {
            TextField("Name", text: $name)
            FieldError(store.formErrors["name"])
            Picker("Repeats", selection: $cadence) {
                ForEach(RecurringLogic.cadences, id: \.self) { value in
                    Text(RecurringLogic.cadenceLabel(value)).tag(value)
                }
            }
            FieldError(store.formErrors["cadence"])
            AmountField("Amount", text: $amount, currency: series.currency)
            FieldError(store.formErrors["amount"])
        } footer: {
            Text("Your changes are kept when the payments are scanned again.")
        }
        if asksCancelBy {
            Section {
                DateField("Cancel by", value: $cancelBy, optional: true)
                FieldError(store.formErrors["cancelBy"])
            } footer: {
                Text("The last day to cancel. Kept reminds you before it. Clear it once you have cancelled.")
            }
        }
        history
    }

    private var asksCancelBy: Bool {
        RecurringLogic.asksCancelBy(series, cancelByDays: cancelByDays)
    }

    private var history: some View {
        Section {
            LabeledContent("Last seen", value: formats.date(series.lastDate))
            LabeledContent("Payments", value: String(series.occurrences))
            LabeledContent("A year") { AmountText(series.annualCost, series.currency) }
            if series.status == "confirmed" {
                Button("Dismiss", role: .destructive) {
                    Task { await dismissSeries() }
                }
                .disabled(store.busy)
            }
        }
    }

    private func dismissSeries() async {
        var form = FormFields()
        form.set("id", series.id)
        if await store.submit("dismiss", form: form, showRefusal: true) != nil { dismiss() }
    }

    private func save() async -> Bool {
        var form = FormFields()
        form.set("id", series.id)
        form.set("name", name)
        form.set("cadence", cadence)
        form.set("amount", amount)
        // Left out rather than blank when it was not asked for: blank removes the date.
        if asksCancelBy { form.set("cancelBy", cancelBy) }
        let result = await store.submit("edit", form: form)
        return result != nil
    }
}
