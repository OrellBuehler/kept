import SwiftUI

/// What the planned payment form edits: a new one (`item` nil) or an existing one.
struct ForecastPlannedEditor: Identifiable {
    let id = UUID()
    let item: ForecastPage.Planned?
}

/// The account whose forecast settings are edited.
struct ForecastSettingsTarget: Identifiable {
    let id: String
    let name: String
    let currency: String
    let threshold: Int64?
    let defaultPayment: Bool

    /// `asPayer`: opened from "Choose paying account", so the switch starts on.
    static func make(
        _ account: ForecastPage.Account,
        settings: [ForecastPage.Setting],
        asPayer: Bool = false
    ) -> ForecastSettingsTarget {
        let setting = settings.first { $0.accountId == account.accountId }
        return ForecastSettingsTarget(
            id: account.accountId,
            name: account.name,
            currency: account.currency,
            threshold: setting?.threshold,
            defaultPayment: asPayer || setting?.defaultPayment == true
        )
    }
}

/// The account whose chart is shown.
struct ForecastAccountTarget: Identifiable {
    let id: String
}

/// Whether the money lasts, what is coming up, and the accounts.
struct ForecastView: View {
    @State private var store = PageStore<ForecastPage>(path: "forecast")
    @State private var plannedEditor: ForecastPlannedEditor?
    @State private var settingsTarget: ForecastSettingsTarget?
    @State private var accountTarget: ForecastAccountTarget?
    @State private var deleting: ForecastPage.Planned?
    @State private var appeared = false

    var body: some View {
        PageView("Forecast", store: store) { page in
            content(page)
        }
        .toolbar { toolbar }
        .onAppear {
            // Coming back from the recurring payments: what is counted may have changed.
            if appeared { Task { await store.load() } }
            appeared = true
        }
        .sheet(item: $plannedEditor) { editor in
            plannedSheet(editor)
        }
        .sheet(item: $settingsTarget) { target in
            ForecastSettingsSheet(store: store, target: target)
        }
        .sheet(item: $accountTarget) { target in
            ForecastAccountSheet(store: store, accountId: target.id)
        }
        .confirmationDialog(
            "Delete this planned payment?",
            isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }),
            titleVisibility: .visible,
            presenting: deleting
        ) { item in
            Button("Delete", role: .destructive) { Task { await delete(item) } }
        } message: { item in
            Text("\(item.label) is removed. Your accounts and bills are not affected.")
        }
    }

    @ToolbarContentBuilder
    private var toolbar: some ToolbarContent {
        ToolbarItemGroup(placement: .primaryAction) {
            if let page = store.state.value, !page.forecast.accounts.isEmpty {
                horizonMenu(page)
                Button {
                    plannedEditor = ForecastPlannedEditor(item: nil)
                } label: {
                    Image(systemName: "plus")
                }
                .accessibilityLabel("Add planned payment")
            }
        }
    }

    private func horizonMenu(_ page: ForecastPage) -> some View {
        let selection = Binding<Int>(
            get: { page.days },
            set: { value in
                store.query["days"] = String(value)
                Task { await store.load() }
            }
        )
        return Menu("\(page.days) days") {
            Picker("Forecast period", selection: selection) {
                ForEach(page.horizons, id: \.self) { days in
                    Text("\(days) days").tag(days)
                }
            }
        }
    }

    private func content(_ page: ForecastPage) -> some View {
        List {
            if page.forecast.accounts.isEmpty {
                ForecastEmptySection()
            } else {
                ForecastAnswerSection(page: page) { account in
                    settingsTarget = ForecastSettingsTarget.make(account, settings: page.settings, asPayer: true)
                }
            }
            if !page.forecast.accounts.isEmpty || !page.planned.isEmpty {
                ForecastComingUpSection(
                    page: page,
                    onEdit: { plannedEditor = ForecastPlannedEditor(item: $0) },
                    onDelete: { deleting = $0 }
                )
            }
            if !page.forecast.accounts.isEmpty {
                ForecastAccountsSection(forecast: page.forecast) { id in
                    accountTarget = ForecastAccountTarget(id: id)
                }
            }
        }
    }

    @ViewBuilder
    private func plannedSheet(_ editor: ForecastPlannedEditor) -> some View {
        let page = store.state.value
        ForecastPlannedSheet(
            store: store,
            item: editor.item,
            today: page?.today ?? "",
            accounts: page?.forecast.accounts ?? []
        )
    }

    private func delete(_ item: ForecastPage.Planned) async {
        var form = FormFields()
        form.set("id", item.id)
        await store.submit("deletePlanned", form: form, showRefusal: true)
    }
}
