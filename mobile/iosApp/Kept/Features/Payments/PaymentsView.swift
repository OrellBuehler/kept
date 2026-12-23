import SwiftUI

/// Every payment of every account in one list, newest first: sortable, filterable, with what is still expected on top.
struct PaymentsView: View {
    @State private var store: PageStore<PaymentsPage>

    /// `query` filters the list from the start, for the figures that link into it.
    init(query: [String: String] = [:]) {
        _store = State(initialValue: PageStore<PaymentsPage>(path: "payments", query: query))
    }

    var body: some View {
        PageView("Payments", store: store) { page in
            PaymentsBody(store: store, page: page)
        }
    }
}

/// The list of the payments screen: search, filters and sort all change the store's query and reload.
struct PaymentsBody: View {
    let store: PageStore<PaymentsPage>
    let page: PaymentsPage

    @Environment(\.formats) private var formats
    @State private var showFilters = false
    @State private var showAllUpcoming = false
    @State private var search = ""
    @State private var opened: PaymentsPage.Tx?
    /// "Select": taps mark rows instead of opening them.
    @State private var selecting = false
    @State private var selected: Set<String> = []
    @State private var exporting = false
    @State private var exported: ExportedFile?

    private let upcomingPreview = 5

    var body: some View {
        List {
            upcomingSection
            totalsSection
            paymentsSection
        }
        .searchable(text: $search, prompt: "Search payments")
        .onSubmit(of: .search) { applyQuery(["q": search]) }
        .onChange(of: search) { _, value in
            let current = store.query["q"] ?? ""
            if value.isEmpty && !current.isEmpty { applyQuery(["q": ""]) }
        }
        .toolbar { toolbar }
        .safeAreaInset(edge: .bottom) {
            if selecting { selectionBar }
        }
        .sheet(item: $exported) { file in
            ShareSheet(url: file.url)
        }
        .sheet(isPresented: $showFilters) {
            PaymentsFiltersSheet(page: page, onApply: { changes in applyQuery(changes) })
        }
        .sheet(item: $opened, onDismiss: { Task { await store.load() } }) { transaction in
            PaymentSheet(accountId: transaction.accountId, transactionId: transaction.id)
        }
    }

    // MARK: Toolbar

    @ToolbarContentBuilder
    private var toolbar: some ToolbarContent {
        ToolbarItem(placement: .primaryAction) {
            Button {
                showFilters = true
            } label: {
                Image(systemName: page.filters.isActive
                    ? "line.3.horizontal.decrease.circle.fill"
                    : "line.3.horizontal.decrease.circle")
            }
            .accessibilityLabel("Filters")
        }
        ToolbarItem(placement: .primaryAction) {
            sortMenu
        }
        ToolbarItem(placement: .primaryAction) {
            if selecting {
                Button("Cancel") { stopSelecting() }
            } else {
                moreMenu
            }
        }
    }

    private var moreMenu: some View {
        Menu {
            if !page.categories.isEmpty {
                Button("Select", systemImage: "checkmark.circle") { selecting = true }
            }
            Button("Export CSV", systemImage: "square.and.arrow.up") {
                Task { await export() }
            }
        } label: {
            if exporting {
                ProgressView()
            } else {
                Image(systemName: "ellipsis.circle")
            }
        }
        .disabled(exporting)
        .accessibilityLabel(exporting ? "Exporting" : "More")
    }

    private var sortMenu: some View {
        Menu {
            Picker("Sort by", selection: sortKey) {
                ForEach(PaymentsLogic.sorts) { option in
                    Text(option.label).tag(option.value)
                }
            }
            Picker("Order", selection: sortOrder) {
                Text("Ascending").tag("asc")
                Text("Descending").tag("desc")
            }
        } label: {
            Image(systemName: "arrow.up.arrow.down")
        }
        .accessibilityLabel("Sort")
    }

    /// A new sort key goes back to that key's natural order (newest and largest first, names A to Z).
    private var sortKey: Binding<String> {
        Binding(
            get: { page.sort.key },
            set: { value in
                store.query["sort"] = value
                store.query["order"] = nil
                reload()
            }
        )
    }

    private var sortOrder: Binding<String> {
        Binding(
            get: { page.sort.order },
            set: { value in
                store.query["order"] = value
                reload()
            }
        )
    }

    // MARK: Upcoming

    @ViewBuilder
    private var upcomingSection: some View {
        if !page.upcoming.isEmpty {
            let items = Array(page.upcoming.enumerated())
            let limit = showAllUpcoming ? items.count : Swift.min(items.count, upcomingPreview)
            let toggleLabel: String = showAllUpcoming ? "Show fewer" : "Show all \(items.count)"
            Section {
                ForEach(Array(items.prefix(limit)), id: \.offset) { _, item in
                    upcomingRow(item)
                }
                if items.count > upcomingPreview {
                    Button(toggleLabel) {
                        showAllUpcoming.toggle()
                    }
                }
            } header: {
                Text("Upcoming")
            } footer: {
                Text("Open bills, planned and recurring payments in the next \(page.upcomingDays) days.")
            }
        }
    }

    @ViewBuilder
    private func upcomingRow(_ item: PaymentsPage.Upcoming) -> some View {
        if item.source == "bill", let ref = item.ref {
            NavigationLink(value: Route.bill(ref)) {
                upcomingContent(item)
            }
        } else if item.source == "recurring" {
            NavigationLink(value: Route.recurring) {
                upcomingContent(item)
            }
        } else {
            upcomingContent(item)
        }
    }

    private func upcomingContent(_ item: PaymentsPage.Upcoming) -> some View {
        var subtitle = formats.date(item.date)
        if let name = item.accountName, !name.isEmpty { subtitle += " · " + name }
        return ValueRow(item.label, subtitle: subtitle) {
            AmountText(item.amount, item.currency, tone: .signed)
            Pill(PaymentsLogic.sourceLabel(item.source))
        }
    }

    // MARK: Totals

    @ViewBuilder
    private var totalsSection: some View {
        if !page.totals.isEmpty {
            Section {
                ForEach(page.totals) { total in
                    totalRow(total)
                }
            } header: {
                Text("Money in and out")
            } footer: {
                Text(totalsNote)
            }
        }
    }

    private var totalsNote: String {
        let lead = page.filters.isActive ? "Of the payments that match the filters." : "Of all payments."
        return lead + " " + PaymentsLogic.transfersNote(page.filters)
    }

    private func totalRow(_ total: PaymentsPage.Total) -> some View {
        ValueRow(total.currency, subtitle: PaymentsLogic.countText(total.count)) {
            HStack(spacing: 6) {
                Text("In").font(.caption).foregroundStyle(.secondary)
                AmountText(total.inflow, total.currency, tone: .signed, showPlus: true)
            }
            HStack(spacing: 6) {
                Text("Out").font(.caption).foregroundStyle(.secondary)
                AmountText(total.outflow, total.currency, tone: .signed)
            }
        }
    }

    // MARK: Payments

    private var paymentsSection: some View {
        Section {
            summary
            if page.transactions.items.isEmpty {
                emptyState
            } else {
                ForEach(page.transactions.items) { transaction in
                    paymentRow(transaction)
                }
                if page.transactions.pageCount > 1 { pager }
            }
        } header: {
            Text("Payments")
        }
    }

    private func paymentRow(_ transaction: PaymentsPage.Tx) -> some View {
        let marked = selected.contains(transaction.id)
        return Button {
            if selecting {
                toggle(transaction.id)
            } else {
                opened = transaction
            }
        } label: {
            HStack(alignment: .top, spacing: 10) {
                if selecting {
                    Image(systemName: marked ? "checkmark.circle.fill" : "circle")
                        .foregroundStyle(marked ? Color.accentColor : Color.secondary)
                        .accessibilityHidden(true)
                }
                PaymentsRow(transaction: transaction)
            }
        }
        .tint(.primary)
        .accessibilityAddTraits(selecting && marked ? .isSelected : [])
    }

    private var summary: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack {
                Text(summaryText).font(.footnote).foregroundStyle(.secondary)
                Spacer()
                if page.filters.isActive {
                    Button("Clear") { applyQuery(PaymentsLogic.clearChanges) }
                        .font(.footnote)
                        .buttonStyle(.borderless)
                }
            }
            if !activeText.isEmpty {
                Text(activeText).font(.caption).foregroundStyle(.secondary)
            }
            linkChips
        }
    }

    @ViewBuilder
    private var linkChips: some View {
        let chips = PaymentsLogic.linkChips(page.filters)
        if !chips.isEmpty {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    ForEach(chips) { chip in
                        Button {
                            applyQuery(chip.changes)
                        } label: {
                            HStack(spacing: 4) {
                                Text(chip.label)
                                Image(systemName: "xmark")
                            }
                            .font(.caption)
                        }
                        .accessibilityLabel("Remove filter \(chip.label)")
                    }
                }
                // Bordered: each chip takes its own taps inside the list row.
                .buttonStyle(.bordered)
                .buttonBorderShape(.capsule)
                .controlSize(.small)
            }
        }
    }

    private var summaryText: String {
        let count = PaymentsLogic.countText(page.transactions.total)
        return page.filters.isActive ? count + " match the filters" : count
    }

    private var activeText: String {
        return PaymentsLogic.activeFilters(page, formats: formats).joined(separator: " · ")
    }

    @ViewBuilder
    private var emptyState: some View {
        if page.filters.isActive {
            Text("Nothing matches these filters. Try a wider range or clear them.").foregroundStyle(.secondary)
        } else {
            Text("No payments yet. Import a statement, or add a transaction to an account.").foregroundStyle(.secondary)
        }
    }

    private var pager: some View {
        HStack {
            Button("Previous") { goToPage(page.transactions.page - 1) }
                .disabled(page.transactions.page <= 1)
            Spacer()
            Text("Page \(page.transactions.page) of \(page.transactions.pageCount)")
                .font(.footnote)
                .foregroundStyle(.secondary)
            Spacer()
            Button("Next") { goToPage(page.transactions.page + 1) }
                .disabled(page.transactions.page >= page.transactions.pageCount)
        }
        .buttonStyle(.borderless)
    }

    // MARK: Selection

    private var selectionBar: some View {
        HStack(spacing: 16) {
            Text("\(selected.count) selected").font(.subheadline).monospacedDigit()
            Spacer()
            Button("Select all") { selected = Set(page.transactions.items.map(\.id)) }
            Menu("Category") {
                ForEach(PaymentsLogic.sortedCategories(page.categories)) { category in
                    Button(PaymentsLogic.categoryLabel(category, page.categories)) {
                        Task { await categorize(category.id) }
                    }
                }
                Button("No category") {
                    Task { await categorize(nil) }
                }
            }
            .disabled(selected.isEmpty || store.busy)
        }
        .padding(.horizontal)
        .padding(.vertical, 12)
        .background(.bar)
    }

    private func toggle(_ id: String) {
        if selected.contains(id) {
            selected.remove(id)
        } else {
            selected.insert(id)
        }
    }

    private func stopSelecting() {
        selecting = false
        selected = []
    }

    private func categorize(_ categoryId: String?) async {
        // Only what this page shows can be selected.
        let ids = page.transactions.items.map(\.id).filter { selected.contains($0) }
        if ids.isEmpty { return }
        let form = PaymentsLogic.categorizeForm(ids: ids, categoryId: categoryId)
        guard let result = await store.submit("categorize", form: form, showRefusal: true) else { return }
        stopSelecting()
        if let answer = try? result.decode(PaymentsCategorized.self) {
            store.message = PaymentsLogic.categorizedText(answer.categorized, cleared: categoryId == nil)
        }
    }

    // MARK: Export

    /// The payments the filters match, on all pages, as CSV.
    private func export() async {
        if exporting { return }
        exporting = true
        defer { exporting = false }
        var query = store.query
        query["page"] = nil
        do {
            exported = try await Exports.download("payments/export", query: query)
        } catch let error as KeptError {
            store.message = error.message
        } catch is CancellationError {
            // The screen went away; nothing to show.
        } catch {
            store.message = "The export could not be saved on this device."
        }
    }

    // MARK: Query

    private func goToPage(_ number: Int) {
        selected = []
        store.query["page"] = number <= 1 ? nil : String(number)
        Task { await store.load() }
    }

    private func reload() {
        selected = []
        store.query["page"] = nil
        Task { await store.load() }
    }

    private func applyQuery(_ changes: [String: String]) {
        for (key, value) in changes {
            store.query[key] = value.isEmpty ? nil : value
        }
        if changes["q"] == "" { search = "" }
        reload()
    }
}

/// One payment: counterparty or description, date and account, category, signed amount.
struct PaymentsRow: View {
    let transaction: PaymentsPage.Tx

    @Environment(\.formats) private var formats

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            VStack(alignment: .leading, spacing: 3) {
                Text(PaymentsLogic.title(transaction)).lineLimit(2)
                if let subtitle = PaymentsLogic.subtitle(transaction) {
                    Text(subtitle).font(.caption).foregroundStyle(.secondary).lineLimit(1)
                }
                Text(detail).font(.caption).foregroundStyle(.secondary).lineLimit(1)
                if let category = transaction.categoryName, !category.isEmpty {
                    HStack(spacing: 4) {
                        Image(systemName: "tag").font(.caption2)
                        Text(category).font(.caption).lineLimit(1)
                    }
                    .foregroundStyle(.secondary)
                }
                if let transfer = transaction.transfer {
                    Pill(transferLabel(transfer))
                }
            }
            Spacer(minLength: 8)
            AmountText(transaction.amount, transaction.currency, tone: .signed, showPlus: true)
                .fontWeight(.medium)
        }
    }

    private var detail: String {
        return formats.date(transaction.bookingDate) + " · " + transaction.accountName
    }

    private func transferLabel(_ transfer: PaymentsPage.Tx.Transfer) -> String {
        let prefix = transfer.direction == "out" ? "To " : "From "
        return prefix + transfer.peerAccountName
    }
}
