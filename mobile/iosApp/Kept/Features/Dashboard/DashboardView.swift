import SwiftUI

/// The overview: what needs attention, then net worth, this month, upcoming bills and the accounts.
struct DashboardView: View {
    @State private var store = PageStore<DashboardPage>(path: "dashboard", query: ["range": "12m"])
    /// My share of shared accounts, or their total.
    @State private var share = true
    @Environment(AppModel.self) private var model
    @Environment(\.formats) private var formats

    var body: some View {
        PageView("Overview", store: store) { page in
            List {
                sections(page)
            }
        }
        .toolbar {
            ToolbarItem(placement: .primaryAction) { blurButton }
        }
    }

    @ViewBuilder
    private func sections(_ page: DashboardPage) -> some View {
        let dashboard: Dashboard = page.dashboard
        let started: Bool = DashboardLogic.isStarted(dashboard.accounts)
        let atShare: Bool = dashboard.hasShared && share
        if started && dashboard.hasShared {
            basisPicker
        }
        DashboardAttentionSection(items: DashboardLogic.attention(page, includeEmpty: started), store: store)
        if started {
            DashboardNetWorthSection(dashboard: dashboard, share: atShare, store: store)
            DashboardMonthSection(dashboard: dashboard, share: atShare)
            DashboardBillsSection(bills: dashboard.bills)
            DashboardAccountsSection(accounts: dashboard.accounts, share: atShare)
        } else {
            DashboardStartSection(dashboard: dashboard)
            DashboardBillsSection(bills: dashboard.bills)
        }
    }

    private var basisPicker: some View {
        Picker("Shared accounts", selection: $share) {
            Text("My share").tag(true)
            Text("Total").tag(false)
        }
        .pickerStyle(.segmented)
        .listRowBackground(Color.clear)
    }

    private var blurButton: some View {
        let hidden = formats.hideAmounts
        return Button {
            Task {
                if let message = await model.setBlurAmounts(!hidden) { store.message = message }
            }
        } label: {
            Image(systemName: hidden ? "eye.slash" : "eye")
        }
        .accessibilityLabel(hidden ? "Show amounts" : "Hide amounts")
    }
}
