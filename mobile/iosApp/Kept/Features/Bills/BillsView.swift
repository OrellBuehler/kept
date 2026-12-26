import SwiftUI

/// The bills tab: what is still to pay, or every bill with search and filter.
struct BillsView: View {
    @State private var store = PageStore<BillsPage>(path: "bills")
    @State private var showAll = false
    @State private var appeared = false
    @Environment(Router.self) private var router

    var body: some View {
        PageView("Bills", store: store) { page in
            content(page)
        }
        .onAppear {
            if appeared {
                Task { await store.load() }
            } else {
                appeared = true
            }
        }
        .reloadsBesideDetails(store)
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                // The empty state has its own button.
                if store.state.value?.counts.total != 0 {
                    Button {
                        router.push(.billNew)
                    } label: {
                        Image(systemName: "plus")
                    }
                    .accessibilityLabel("Add bill")
                }
            }
        }
    }

    @ViewBuilder
    private func content(_ page: BillsPage) -> some View {
        if page.counts.total == 0 {
            BillsEmptyList(store: store, page: page)
        } else if showAll {
            BillsAllList(store: store, page: page, showAll: $showAll)
        } else {
            BillsToPayList(store: store, page: page, showAll: $showAll)
        }
    }
}

private struct BillsEmptyList: View {
    let store: PageStore<BillsPage>
    let page: BillsPage

    @Environment(Router.self) private var router

    var body: some View {
        List {
            BillsMatching(store: store, page: page)
            Section {
                ContentUnavailableView {
                    Label("No bills yet", systemImage: "doc.text")
                } description: {
                    Text("Upload a bill as a PDF or add it by hand. Kept shows what is due and finds the payment for you.")
                } actions: {
                    Button("Add bill") { router.push(.billNew) }
                        .buttonStyle(.borderedProminent)
                }
                .listRowBackground(Color.clear)
            }
        }
    }
}

/// Automatic matching: what it could link, or that it did not run.
private struct BillsMatching: View {
    let store: PageStore<BillsPage>
    let page: BillsPage

    var body: some View {
        if page.autoMatchPending > 0 {
            Section {
                let count = page.autoMatchPending
                Text(count == 1 ? "1 payment fits a bill exactly." : "\(count) payments fit a bill exactly.")
                Button {
                    Task { await matchNow() }
                } label: {
                    Label("Link now", systemImage: "link")
                }
                .disabled(store.busy)
            }
        }
        if page.matchingFailed {
            Section {
                Label(
                    "Automatic matching could not run, so payment suggestions are missing. Pull down to try again.",
                    systemImage: "exclamationmark.triangle"
                )
                .foregroundStyle(KeptColor.warning)
            }
        }
    }

    private func matchNow() async {
        guard let result = await store.submit("matchNow", showRefusal: true) else { return }
        do {
            let answer = try result.decode(BillsMatchResult.self)
            let count = answer.matched ?? 0
            store.message = count == 1 ? "1 payment linked." : "\(count) payments linked."
        } catch {
            store.message = "Payments linked."
        }
    }
}

/// "To pay" or "All bills", with the number of bills in each.
private struct BillsViewPicker: View {
    let page: BillsPage
    @Binding var showAll: Bool

    var body: some View {
        Section {
            Picker("View", selection: $showAll) {
                Text("To pay (\(BillText.toPay(page).count))").tag(false)
                Text("All bills (\(page.counts.total))").tag(true)
            }
            .pickerStyle(.segmented)
            .listRowBackground(Color.clear)
            .listRowInsets(EdgeInsets())
        }
    }
}

private struct BillsToPayList: View {
    let store: PageStore<BillsPage>
    let page: BillsPage
    @Binding var showAll: Bool

    var body: some View {
        List {
            BillsViewPicker(page: page, showAll: $showAll)
            BillsMatching(store: store, page: page)
            payButton
            toPaySection
            suggestionSections
            refundSection
        }
    }

    @ViewBuilder
    private var payButton: some View {
        if !BillText.toPay(page).isEmpty {
            Section {
                NavigationLink(value: Route.payBills) {
                    Label("Pay bills", systemImage: "banknote")
                        .fontWeight(.semibold)
                        .foregroundStyle(Color.accentColor)
                }
                .marksOpen(.payBills)
            }
        }
    }

    private var toPaySection: some View {
        let bills = BillText.toPay(page)
        let suggested = Set(page.suggestions.map(\.billId))
        return Section {
            if bills.isEmpty {
                Label("Nothing to pay right now.", systemImage: "checkmark.circle")
                    .foregroundStyle(.secondary)
            }
            ForEach(bills) { bill in
                BillRowView(bill: bill, paymentFound: suggested.contains(bill.id))
            }
        }
    }

    @ViewBuilder
    private var suggestionSections: some View {
        let groups = BillText.suggestionGroups(page.suggestions)
        ForEach(groups) { group in
            Section {
                BillSuggestionCard(store: store, group: group)
            } header: {
                if group.id == groups.first?.id { Text("Did these payments pay your bills?") }
            }
        }
        if page.suggestionsTruncated, !page.matchingFailed {
            Section {
                Text("Only recent payments were checked. Older ones can be linked from the bill.")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
        }
    }

    @ViewBuilder
    private var refundSection: some View {
        if !page.groups.awaitingRefund.isEmpty {
            Section("Money you are waiting for") {
                ForEach(page.groups.awaitingRefund) { bill in
                    BillRowView(bill: bill)
                }
            }
        }
    }
}

private struct BillsAllList: View {
    let store: PageStore<BillsPage>
    let page: BillsPage
    @Binding var showAll: Bool

    @State private var search: String

    init(store: PageStore<BillsPage>, page: BillsPage, showAll: Binding<Bool>) {
        self.store = store
        self.page = page
        _showAll = showAll
        _search = State(initialValue: store.query["q"] ?? "")
    }

    private var filtered: Bool {
        page.query.status != "all" || !page.query.q.isEmpty
    }

    var body: some View {
        List {
            BillsViewPicker(page: page, showAll: $showAll)
            BillsMatching(store: store, page: page)
            billsSection
            LoadMoreRow(store: store)
        }
        .searchable(text: $search, prompt: "Name, number or amount")
        .onSubmit(of: .search) { applySearch() }
        .onChange(of: search) { _, value in
            let current = store.query["q"] ?? ""
            if value.isEmpty, !current.isEmpty { applySearch() }
        }
    }

    private var billsSection: some View {
        Section {
            Picker("Status", selection: statusBinding) {
                ForEach(BillText.statusOptions, id: \.value) { option in
                    Text(option.label).tag(option.value)
                }
            }
            if page.list.total == 0 {
                Text("No bills match. Try other words or another status.").foregroundStyle(.secondary)
                if filtered {
                    Button("Clear filter") { clearFilter() }
                }
            }
            ForEach(page.list.items) { bill in
                BillRowView(bill: bill)
            }
        }
    }

    private var statusBinding: Binding<String> {
        Binding(
            get: { store.query["status"] ?? page.query.status },
            set: { value in
                store.query["status"] = value == "all" ? nil : value
                Task { await store.load() }
            }
        )
    }

    private func applySearch() {
        let text = search.trimmingCharacters(in: .whitespacesAndNewlines)
        store.query["q"] = text.isEmpty ? nil : text
        Task { await store.load() }
    }

    private func clearFilter() {
        search = ""
        store.query["q"] = nil
        store.query["status"] = nil
        Task { await store.load() }
    }
}

/// A bill in a list: who, when it is due in words, and how much.
struct BillRowView: View {
    let bill: BillRecord
    var paymentFound = false

    @Environment(\.formats) private var formats

    var body: some View {
        NavigationLink(value: Route.bill(bill.id)) {
            ValueRow(
                bill.creditorName ?? "Unnamed creditor",
                subtitle: subtitle,
                systemImage: bill.overdue ? "exclamationmark.circle" : "doc.text",
                tint: bill.overdue ? KeptColor.negative : Color.accentColor
            ) {
                amountLine
                noteLines
            }
        }
        .marksOpen(.bill(bill.id))
    }

    private var subtitle: String {
        var parts: [String] = []
        if let due = bill.dueDate {
            parts.append("Due " + formats.date(due))
        } else {
            parts.append("No due date")
        }
        if let hint = BillText.dueHint(dueInDays: bill.dueInDays, overdue: bill.overdue, status: bill.status) {
            parts.append(hint)
        }
        if bill.kind == "credit_note" { parts.append("Credit note") }
        if let number = bill.invoiceNumber, !number.isEmpty { parts.append("No. " + number) }
        return parts.joined(separator: " \u{00B7} ")
    }

    @ViewBuilder
    private var amountLine: some View {
        if let amount = bill.amount {
            AmountText(amount, bill.currency).fontWeight(.semibold)
        } else {
            Text("Open amount").font(.subheadline).foregroundStyle(.secondary)
        }
    }

    @ViewBuilder
    private var noteLines: some View {
        if bill.status == "partially_paid", let remaining = bill.remaining {
            HStack(spacing: 4) {
                AmountText(remaining, bill.currency)
                Text("left")
            }
            .font(.caption)
            .foregroundStyle(.secondary)
        }
        if paymentFound {
            Text("Payment found").font(.caption).foregroundStyle(KeptColor.positive)
        }
        if bill.status != "open" { BillStatusPill(status: bill.status) }
    }
}

/// The status of a bill as a small coloured label.
struct BillStatusPill: View {
    let status: String

    var body: some View {
        Pill(BillText.statusLabel(status), color: color)
    }

    private var color: Color {
        switch status {
        case "paid": return KeptColor.positive
        case "partially_paid": return KeptColor.warning
        case "overpaid": return KeptColor.charts[1]
        case "credit_due": return KeptColor.charts[3]
        default: return .secondary
        }
    }
}
