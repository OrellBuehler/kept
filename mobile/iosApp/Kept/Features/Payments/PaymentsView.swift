import SwiftUI

/// Every payment of every account in one list, newest first: sortable, filterable, with what is still expected on top.
struct PaymentsView: View {
    @State private var store: PageStore<PaymentsPage>
    private let isTab: Bool

    @Environment(Router.self) private var router

    /// `query` filters the list from the start, for the figures that link into it. The tab itself keeps
    /// the open payment in the router, so that an iPad can show it beside the list.
    init(query: [String: String] = [:], isTab: Bool = false) {
        self.isTab = isTab
        _store = State(initialValue: PageStore<PaymentsPage>(path: "payments", query: query))
    }

    var body: some View {
        PageView("Payments", store: store) { page in
            PaymentsBody(store: store, page: page, isTab: isTab)
        }
        .reloadsBesideDetails(store)
        .followsWaitingPayments(store)
        .toolbar {
            // Adding works without the server too; the list brings its own button once it is there.
            if case .failed = store.state {
                ToolbarItem(placement: .primaryAction) {
                    Button("Add payment", systemImage: "plus") { router.addingPayment = true }
                }
            }
        }
    }
}

/// The list of the payments screen: search, filters and sort all change the store's query and reload.
struct PaymentsBody: View {
    let store: PageStore<PaymentsPage>
    let page: PaymentsPage
    let isTab: Bool

    @Environment(\.formats) private var formats
    @Environment(\.wide) private var wide
    @Environment(Router.self) private var router
    @State private var showFilters = false
    @State private var upcomingOpen = false
    @State private var showAllUpcoming = false
    @State private var search = ""
    @State private var opened: OpenPayment?
    /// "Select": taps mark rows instead of opening them.
    @State private var selecting = false
    @State private var selected: Set<String> = []
    @State private var exporting = false
    @State private var exported: ExportedFile?

    private let upcomingPreview = 5

    var body: some View {
        List {
            if !page.filters.isActive { WaitingPaymentsSection() }
            upcomingSection
            overviewSection
            paymentGroups
            LoadMoreRow(store: store)
        }
        .searchable(text: $search, prompt: "Search payments")
        .onSubmit(of: .search) { applyQuery(["q": search]) }
        .onChange(of: search) { _, value in
            let current = store.query["q"] ?? ""
            if value.isEmpty && !current.isEmpty { applyQuery(["q": ""]) }
        }
        .toolbar { toolbar }
        .onChange(of: router.paymentsAdded) { _, _ in
            Task { await store.load() }
        }
        .safeAreaInset(edge: .bottom) {
            if selecting { selectionBar }
        }
        .sheet(item: $exported) { file in
            ShareSheet(url: file.url)
        }
        .sheet(isPresented: $showFilters) {
            PaymentsFiltersSheet(page: page, onApply: { changes in applyQuery(changes) })
        }
        .sheet(item: sheetPayment, onDismiss: { Task { await store.load() } }) { payment in
            PaymentSheet(accountId: payment.accountId, transactionId: payment.id)
        }
    }

    // MARK: The open payment

    private var besideList: Bool { isTab && wide }

    private var sheetPayment: Binding<OpenPayment?> {
        Binding(
            get: {
                if besideList { return nil }
                return isTab ? router.payment : opened
            },
            set: { value in
                if besideList { return }
                if isTab { router.payment = value } else { opened = value }
            }
        )
    }

    private func open(_ transaction: PaymentsPage.Tx) {
        let payment = OpenPayment(accountId: transaction.accountId, id: transaction.id)
        if isTab { router.openPayment(payment) } else { opened = payment }
    }

    private func isOpenBeside(_ transaction: PaymentsPage.Tx) -> Bool {
        besideList && router.payment?.id == transaction.id && router.paths[.payments, default: []].isEmpty
    }

    /// Leads to a page. Beside the list there may be a payment, which has no stack to put the page on.
    @ViewBuilder
    private func link<Content: View>(_ route: Route, @ViewBuilder label: () -> Content) -> some View {
        if besideList {
            Button { router.paths[.payments] = [route] } label: { label() }
                .tint(.primary)
        } else {
            NavigationLink(value: route) { label() }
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
            if !selecting {
                Button {
                    router.addingPayment = true
                } label: {
                    Image(systemName: "plus")
                }
                .accessibilityLabel("Add payment")
            }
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

    // MARK: Upcoming

    @ViewBuilder
    private var upcomingSection: some View {
        if let next = page.upcoming.first {
            Section {
                DisclosureGroup(isExpanded: $upcomingOpen) {
                    upcomingList
                } label: {
                    upcomingSummary(next)
                }
            }
        }
    }

    private func upcomingSummary(_ next: PaymentsPage.Upcoming) -> some View {
        let days: String = page.upcomingDays == 1 ? "1 day" : "\(page.upcomingDays) days"
        let title: String = "\(page.upcoming.count) upcoming in " + days
        let subtitle: String = "Next: " + formats.date(next.date) + ", " + next.label
        return ValueRow(title, subtitle: subtitle) {
            AmountText(next.amount, next.currency, tone: .signed)
        }
    }

    @ViewBuilder
    private var upcomingList: some View {
        let items = Array(page.upcoming.enumerated())
        let limit = showAllUpcoming ? items.count : Swift.min(items.count, upcomingPreview)
        ForEach(Array(items.prefix(limit)), id: \.offset) { _, item in
            upcomingRow(item)
        }
        if items.count > upcomingPreview {
            let toggleLabel: String = showAllUpcoming ? "Show fewer" : "Show all \(items.count)"
            Button(toggleLabel) {
                showAllUpcoming.toggle()
            }
        }
    }

    @ViewBuilder
    private func upcomingRow(_ item: PaymentsPage.Upcoming) -> some View {
        if item.source == "bill", let ref = item.ref {
            link(.bill(ref)) {
                upcomingContent(item)
            }
        } else if item.source == "recurring" {
            link(.recurring) {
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

    // MARK: Chips and totals

    @ViewBuilder
    private var overviewSection: some View {
        let chips = PaymentsLogic.chips(page, formats: formats)
        if !chips.isEmpty || !page.totals.isEmpty || page.transactions.items.isEmpty {
            Section {
                if !chips.isEmpty { chipRow(chips) }
                if !page.totals.isEmpty { totals }
                if page.transactions.items.isEmpty { emptyState }
            }
        }
    }

    private func chipRow(_ chips: [PaymentsFilterChip]) -> some View {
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
                if page.filters.isActive {
                    Button("Clear") { applyQuery(PaymentsLogic.clearChanges) }
                        .font(.caption)
                }
            }
            // Bordered: each chip takes its own taps inside the list row.
            .buttonStyle(.bordered)
            .buttonBorderShape(.capsule)
            .controlSize(.small)
        }
    }

    /// One quiet line per currency: currencies are never added up.
    private var totals: some View {
        VStack(alignment: .leading, spacing: 4) {
            ForEach(page.totals) { total in
                totalLine(total)
            }
            if let note = PaymentsLogic.totalsNote(page.totals, filters: page.filters) {
                Text(note).foregroundStyle(.secondary)
            }
        }
        .font(.caption)
    }

    private func totalLine(_ total: PaymentsPage.Total) -> some View {
        let figures = PaymentsLogic.shownFigures(total)
        return ViewThatFits(in: .horizontal) {
            HStack(spacing: 12) {
                totalCount(total)
                totalIn(figures.inflow, total.currency)
                totalOut(figures.outflow, total.currency)
            }
            VStack(alignment: .leading, spacing: 2) {
                totalCount(total)
                totalIn(figures.inflow, total.currency)
                totalOut(figures.outflow, total.currency)
            }
        }
    }

    private func totalCount(_ total: PaymentsPage.Total) -> some View {
        Text(PaymentsLogic.countText(total.count)).foregroundStyle(.secondary)
    }

    private func totalIn(_ amount: Int64, _ currency: String) -> some View {
        HStack(spacing: 4) {
            Text("Money in").foregroundStyle(.secondary)
            AmountText(amount, currency, tone: .signed, showPlus: true)
        }
    }

    private func totalOut(_ amount: Int64, _ currency: String) -> some View {
        HStack(spacing: 4) {
            Text("Money out").foregroundStyle(.secondary)
            AmountText(amount, currency)
        }
    }

    // MARK: Payments

    private var paymentGroups: some View {
        let groups = PaymentsLogic.groups(page.transactions.items, byDay: page.sort.key == "date")
        return ForEach(groups) { group in
            Section {
                ForEach(group.items) { transaction in
                    paymentRow(transaction, showsDate: group.day == nil)
                }
            } header: {
                if let day = group.day { Text(formats.date(day)).textCase(nil) }
            }
        }
    }

    private func paymentRow(_ transaction: PaymentsPage.Tx, showsDate: Bool) -> some View {
        let marked = selected.contains(transaction.id)
        return Button {
            if selecting {
                toggle(transaction.id)
            } else {
                open(transaction)
            }
        } label: {
            HStack(alignment: .top, spacing: 10) {
                if selecting {
                    Image(systemName: marked ? "checkmark.circle.fill" : "circle")
                        .foregroundStyle(marked ? Color.accentColor : Color.secondary)
                        .accessibilityHidden(true)
                }
                PaymentsRow(transaction: transaction, showsDate: showsDate)
            }
        }
        .tint(.primary)
        .listRowBackground(isOpenBeside(transaction) ? Color.accentColor.opacity(0.15) : nil)
        .accessibilityAddTraits(selecting && marked ? .isSelected : [])
    }

    @ViewBuilder
    private var emptyState: some View {
        if page.filters.isActive {
            Text("Nothing matches these filters. Try a wider range or clear them.").foregroundStyle(.secondary)
        } else {
            Text("No payments yet. Import a statement, or add a payment.").foregroundStyle(.secondary)
        }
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
        // Only what is on screen can be selected.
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

    /// Everything the filters match, as CSV.
    private func export() async {
        if exporting { return }
        exporting = true
        defer { exporting = false }
        do {
            exported = try await Exports.download("payments/export", query: store.query)
        } catch let error as KeptError {
            store.message = error.message
        } catch is CancellationError {
            // The screen went away; nothing to show.
        } catch {
            store.message = "The export could not be saved on this device."
        }
    }

    // MARK: Query

    private func reload() {
        selected = []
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

/// One payment: counterparty or description, date (outside a day's group) and account, category, signed amount.
struct PaymentsRow: View {
    let transaction: PaymentsPage.Tx
    let showsDate: Bool

    @Environment(\.formats) private var formats

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            VStack(alignment: .leading, spacing: 3) {
                titleLine
                if let subtitle = PaymentsLogic.subtitle(transaction) {
                    Text(subtitle).font(.caption).foregroundStyle(.secondary).lineLimit(1)
                }
                Text(detail).font(.caption).foregroundStyle(.secondary).lineLimit(1)
                categoryLine
                if let transfer = transaction.transfer {
                    Pill(transferLabel(transfer))
                }
            }
            Spacer(minLength: 8)
            AmountText(transaction.amount, transaction.currency, tone: .signed, showPlus: true)
                .fontWeight(.medium)
                .layoutPriority(1)
        }
    }

    private var titleLine: some View {
        let receipts = transaction.receipts ?? 0
        return HStack(spacing: 4) {
            Text(PaymentsLogic.title(transaction)).lineLimit(2)
            if receipts > 0 {
                Image(systemName: "paperclip")
                    .font(.caption2)
                    .foregroundStyle(.secondary)
                    .accessibilityLabel(TransactionReceiptLogic.countLabel(receipts))
            }
        }
    }

    @ViewBuilder
    private var categoryLine: some View {
        let parts = transaction.splits?.count ?? 0
        if let category = TransactionSplitLogic.listCategory(transaction.categoryName, parts: parts) {
            HStack(spacing: 4) {
                Image(systemName: "tag").font(.caption2)
                Text(category).font(.caption).lineLimit(1)
                if parts > 0 {
                    Text("+\(parts)").font(.caption).accessibilityLabel("and \(parts) more")
                }
            }
            .foregroundStyle(.secondary)
        }
    }

    private var detail: String {
        guard showsDate else { return transaction.accountName }
        return formats.date(transaction.bookingDate) + " · " + transaction.accountName
    }

    private func transferLabel(_ transfer: PaymentsPage.Tx.Transfer) -> String {
        let prefix = transfer.direction == "out" ? "To " : "From "
        return prefix + transfer.peerAccountName
    }
}
