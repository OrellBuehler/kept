import SwiftUI

/// One security: what it is, what is held of it and where, and its prices.
struct InvestmentsDetailSheet: View {
    @Bindable var store: PageStore<InvestmentsPage>
    let defaultCurrency: String
    /// Both run after the sheet was told to close.
    let onDelete: (InvestmentsPage.Security) -> Void
    let onAccount: (String) -> Void

    @State private var date = Formats.isoDate(Date())
    @State private var price = ""
    @State private var deleting: InvestmentsPage.Price?
    @State private var editing: InvestmentsFormTarget?
    @State private var deletingSecurity: InvestmentsPage.Security?
    @Environment(\.dismiss) private var dismiss
    @Environment(\.formats) private var formats

    var body: some View {
        NavigationStack {
            Group {
                if let history = store.state.value?.priceHistory {
                    list(history)
                } else {
                    ProgressView()
                }
            }
            .navigationTitle(store.state.value?.priceHistory?.security.name ?? "Security")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }
                }
            }
        }
        .messageAlert($store.message)
        .sheet(item: $editing) { target in
            editSheet(target)
        }
        .confirmationDialog(
            "Delete this security?",
            isPresented: deleteSecurityBinding,
            titleVisibility: .visible
        ) {
            Button("Delete", role: .destructive) {
                if let security = deletingSecurity {
                    dismiss()
                    onDelete(security)
                }
            }
        } message: {
            Text("The security and its price history are removed. This is not possible while it has trades.")
        }
        .confirmationDialog(
            "Delete this price?",
            isPresented: deleteBinding,
            titleVisibility: .visible
        ) {
            Button("Delete", role: .destructive) {
                if let target = deleting {
                    Task { await deletePrice(target) }
                }
            }
        } message: {
            Text("The manual price will be removed. A fetched price for that day, if any, applies again.")
        }
    }

    private var deleteBinding: Binding<Bool> {
        Binding(
            get: { deleting != nil },
            set: { value in
                if !value { deleting = nil }
            }
        )
    }

    private var deleteSecurityBinding: Binding<Bool> {
        Binding(
            get: { deletingSecurity != nil },
            set: { value in
                if !value { deletingSecurity = nil }
            }
        )
    }

    private func editSheet(_ target: InvestmentsFormTarget) -> some View {
        InvestmentsSecuritySheet(
            store: store,
            security: target.security,
            defaultCurrency: defaultCurrency,
            canLookup: store.state.value?.marketData.canLookup ?? false,
            lookupEnabled: store.state.value?.marketData.enabled ?? false
        )
    }

    private func holding(_ security: InvestmentsPage.Security) -> InvestmentsPage.Group? {
        store.state.value?.overview.securities.first { $0.securityId == security.id }
    }

    private func list(_ history: InvestmentsPage.PriceHistory) -> some View {
        List {
            aboutSection(history.security)
            positionsSection(history.security)
            setPriceSection(history)
            historySection(history)
        }
    }

    private func aboutSection(_ security: InvestmentsPage.Security) -> some View {
        let held = holding(security)
        return Section {
            LabeledContent("Type") { Text(InvestmentsText.kindLabel(security.kind)) }
            LabeledContent("Currency") { Text(security.currency) }
            if let isin = security.isin, !isin.isEmpty {
                LabeledContent("ISIN") { Text(isin).monospaced() }
            }
            if let symbol = security.symbol, !symbol.isEmpty {
                LabeledContent("Symbol") { Text(symbol).monospaced() }
            }
            if let held {
                Text(priceNote(held)).font(.footnote).foregroundStyle(.secondary)
            }
            Button {
                store.formErrors = [:]
                editing = InvestmentsFormTarget(id: security.id, security: security)
            } label: {
                Label("Edit", systemImage: "pencil")
            }
            // A security with trades cannot be deleted.
            if held == nil {
                Button(role: .destructive) {
                    deletingSecurity = security
                } label: {
                    Label("Delete", systemImage: "trash")
                }
            }
        }
    }

    private func priceNote(_ group: InvestmentsPage.Group) -> String {
        "Price of " + formats.date(group.priceDate) + ", " + InvestmentsText.sourceLabel(group.priceSource)
    }

    @ViewBuilder
    private func positionsSection(_ security: InvestmentsPage.Security) -> some View {
        if let held = holding(security) {
            Section {
                ForEach(held.positions) { position in
                    positionRow(position)
                }
            } header: {
                Text("Trades")
            }
        }
    }

    private func positionSubtitle(_ position: InvestmentsPage.Position) -> String {
        let quantity = InvestmentsText.format(position.quantity, locale: formats.locale)
        if let institution = position.institutionName, !institution.isEmpty {
            return "\(institution) · \(quantity)"
        }
        return quantity
    }

    private func positionRow(_ position: InvestmentsPage.Position) -> some View {
        Button {
            dismiss()
            onAccount(position.accountId)
        } label: {
            ValueRow("Trades in " + position.accountName, subtitle: positionSubtitle(position)) {
                AmountText(position.value, position.accountCurrency)
                InvestmentsGainText(gain: position.gain, currency: position.accountCurrency, estimated: position.estimated)
            }
        }
        .tint(.primary)
    }

    @ViewBuilder
    private func setPriceSection(_ history: InvestmentsPage.PriceHistory) -> some View {
        Section {
            DateField("Date", value: $date)
            FieldError(store.formErrors["date"])
            AmountField("Price", text: $price, currency: history.security.currency)
            FieldError(store.formErrors["price"])
            FieldError(store.formErrors["form"])
            Button("Set price") {
                Task { await setPrice(history.security) }
            }
            .disabled(store.busy || price.trimmingCharacters(in: .whitespaces).isEmpty)
        } header: {
            Text("Set a price")
        } footer: {
            Text("A manual price wins over a fetched one on the same day.")
        }
    }

    @ViewBuilder
    private func historySection(_ history: InvestmentsPage.PriceHistory) -> some View {
        Section {
            if history.prices.isEmpty {
                Text("No prices yet. Until you set one, the last trade price is used.")
                    .foregroundStyle(.secondary)
            }
            ForEach(history.prices) { item in
                priceRow(item)
            }
            if history.total > history.prices.count {
                Button("Show all \(history.total) prices") {
                    store.query["all"] = "1"
                    Task { await store.load() }
                }
            }
        } header: {
            Text("Price history in \(history.security.currency)")
        }
    }

    private func priceRow(_ item: InvestmentsPage.Price) -> some View {
        let text = InvestmentsText.format(item.price, locale: formats.locale, minFraction: 2)
        return ValueRow(formats.date(item.date), subtitle: InvestmentsText.sourceLabel(item.source)) {
            Text(text).monospacedDigit()
        }
        .swipeActions {
            if item.source == "manual" {
                Button(role: .destructive) {
                    deleting = item
                } label: {
                    Label("Delete", systemImage: "trash")
                }
            }
        }
    }

    private func setPrice(_ security: InvestmentsPage.Security) async {
        var form = FormFields()
        form.set("securityId", security.id)
        form.set("date", date)
        form.set("price", price.trimmingCharacters(in: .whitespaces))
        let result = await store.submit("setPrice", form: form)
        if result != nil { price = "" }
    }

    private func deletePrice(_ item: InvestmentsPage.Price) async {
        var form = FormFields()
        form.set("priceId", item.id)
        await store.submit("deletePrice", form: form, showRefusal: true)
    }
}
