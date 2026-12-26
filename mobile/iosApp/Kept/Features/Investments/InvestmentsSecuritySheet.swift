import SwiftUI

/// Adds a security or edits one.
struct InvestmentsSecuritySheet: View {
    let store: PageStore<InvestmentsPage>
    let security: InvestmentsPage.Security?
    let canLookup: Bool
    let lookupEnabled: Bool

    @State private var name: String
    @State private var kind: String
    @State private var isin: String
    @State private var symbol: String
    @State private var currency: String
    @State private var query = ""
    @State private var searching = false
    @State private var matches: [InvestmentsLookupResult.Match]?

    init(
        store: PageStore<InvestmentsPage>,
        security: InvestmentsPage.Security?,
        defaultCurrency: String,
        canLookup: Bool,
        lookupEnabled: Bool
    ) {
        self.store = store
        self.security = security
        self.canLookup = canLookup
        self.lookupEnabled = lookupEnabled
        _name = State(initialValue: security?.name ?? "")
        _kind = State(initialValue: security?.kind ?? "etf")
        _isin = State(initialValue: security?.isin ?? "")
        _symbol = State(initialValue: security?.symbol ?? "")
        _currency = State(initialValue: security?.currency ?? defaultCurrency)
    }

    var body: some View {
        FormSheet(
            security == nil ? "Add security" : "Edit security",
            busy: store.busy,
            error: store.formErrors["form"],
            submitLabel: security == nil ? "Add" : "Save",
            submitDisabled: name.trimmingCharacters(in: .whitespaces).isEmpty
        ) {
            return await save()
        } content: {
            lookupSection
            fieldsSection
        }
    }

    @ViewBuilder
    private var lookupSection: some View {
        if canLookup {
            Section {
                TextField("ISIN or name", text: $query)
                    .autocorrectionDisabled()
                Button("Search") {
                    Task { await search() }
                }
                .disabled(searching || query.trimmingCharacters(in: .whitespaces).count < 2)
                FieldError(store.formErrors["q"])
                matchRows
            } header: {
                Text("Look up")
            } footer: {
                Text("Sends your search text to the market data provider.")
            }
        } else {
            Section {
                Text(lookupEnabled
                    ? "No market data provider is available, so symbols are entered by hand."
                    : "Turn on market data in Settings to look up securities by ISIN or name.")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
        }
    }

    @ViewBuilder
    private var matchRows: some View {
        if let matches {
            if matches.isEmpty {
                Text("No matches.").foregroundStyle(.secondary)
            }
            ForEach(matches) { match in
                Button {
                    pick(match)
                } label: {
                    ValueRow(match.name, subtitle: match.symbol) {
                        if let kind = match.kind {
                            Pill(InvestmentsText.kindLabel(kind))
                        }
                    }
                }
                .tint(.primary)
            }
        }
    }

    @ViewBuilder
    private var fieldsSection: some View {
        Section {
            TextField("Name", text: $name)
            FieldError(store.formErrors["name"])
            Picker("Type", selection: $kind) {
                ForEach(InvestmentsText.kinds, id: \.self) { value in
                    Text(InvestmentsText.kindLabel(value)).tag(value)
                }
            }
            FieldError(store.formErrors["kind"])
            TextField("Currency (e.g. CHF)", text: $currency)
                .textInputAutocapitalization(.characters)
                .autocorrectionDisabled()
            FieldError(store.formErrors["currency"])
            TextField("ISIN (optional)", text: $isin)
                .textInputAutocapitalization(.characters)
                .autocorrectionDisabled()
            FieldError(store.formErrors["isin"])
            TextField("Symbol (optional)", text: $symbol)
                .textInputAutocapitalization(.characters)
                .autocorrectionDisabled()
            FieldError(store.formErrors["symbol"])
        } footer: {
            Text("An ETF, stock or fund you hold. Without a symbol, prices are entered by hand. The currency is the one prices are quoted in.")
        }
    }

    private func pick(_ match: InvestmentsLookupResult.Match) {
        name = match.name
        symbol = match.symbol
        if let value = match.kind { kind = value }
        if let value = match.isin { isin = value }
        if let value = match.currency { currency = value }
        matches = nil
    }

    private func search() async {
        searching = true
        var form = FormFields()
        form.set("q", query.trimmingCharacters(in: .whitespaces))
        let result = await store.submit("lookup", form: form, reload: false)
        searching = false
        guard let result else {
            matches = nil
            return
        }
        do {
            matches = try result.decode(InvestmentsLookupResult.self).matches
        } catch {
            matches = nil
            store.message = error.localizedDescription
        }
    }

    private func save() async -> Bool {
        var form = FormFields()
        form.set("name", name)
        form.set("kind", kind)
        form.set("isin", isin)
        form.set("symbol", symbol)
        form.set("currency", currency)
        if let security { form.set("securityId", security.id) }
        let action = security == nil ? "createSecurity" : "updateSecurity"
        let result = await store.submit(action, form: form)
        return result != nil
    }
}
