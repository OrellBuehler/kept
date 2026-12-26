import SwiftUI

struct RootView: View {
    @Environment(AppModel.self) private var model

    var body: some View {
        @Bindable var model = model
        Group {
            switch model.status {
            case nil:
                Color.clear
            case .noServer:
                ServerView()
            case let .signedOut(serverURL, expired):
                LoginView(serverURL: serverURL, expired: expired)
            case .signedIn:
                MainView()
            }
        }
        .messageAlert($model.shareProblem)
    }
}

/// The signed-in app: five tabs, everything else is pushed onto the tab's stack.
struct MainView: View {
    @Environment(AppModel.self) private var model
    @Environment(Router.self) private var router
    @State private var addedPayment = false

    var body: some View {
        @Bindable var router = router
        TabView(selection: $router.tab) {
            Tab("Overview", systemImage: "square.grid.2x2", value: AppTab.overview) {
                stack(.overview) { DashboardView() }
            }
            Tab("Payments", systemImage: "list.bullet.rectangle", value: AppTab.payments) {
                stack(.payments) { PaymentsView() }
            }
            Tab("Bills", systemImage: "doc.text", value: AppTab.bills) {
                stack(.bills) { BillsView() }
            }
            .badge(model.session?.overdueBills ?? 0)
            Tab("Accounts", systemImage: "building.columns", value: AppTab.accounts) {
                stack(.accounts) { AccountsView() }
            }
            Tab("More", systemImage: "ellipsis", value: AppTab.more) {
                stack(.more) { MoreView() }
            }
        }
        .sheet(isPresented: $router.addingPayment, onDismiss: reportAddedPayment) {
            AddPaymentSheet(onAdded: { addedPayment = true })
        }
    }

    /// Counted once the form is gone, so the list can show its message.
    private func reportAddedPayment() {
        if addedPayment { router.paymentsAdded += 1 }
        addedPayment = false
    }

    private func stack<Content: View>(_ tab: AppTab, @ViewBuilder root: () -> Content) -> some View {
        NavigationStack(path: router.path(for: tab)) {
            root()
                .navigationDestination(for: Route.self) { route in
                    destination(route)
                }
        }
    }

    @ViewBuilder
    private func destination(_ route: Route) -> some View {
        switch route {
        case let .account(id): AccountView(id: id)
        case let .accountImports(id): AccountImportsView(id: id)
        case let .bill(id): BillView(id: id).id(id)
        case .billNew: BillNewView()
        case .billScan: BillNewView(startScanning: true)
        case let .billFromDocument(id): BillNewView(documentId: id)
        case let .billShared(id): BillNewView(shared: id).id(id)
        case let .paymentsFiltered(query): PaymentsView(query: query).id(query)
        case .budgets: BudgetsView()
        case .forecast: ForecastView()
        case .recurring: RecurringView()
        case .review: ReviewView()
        case .reports: ReportsView()
        case .investments: InvestmentsView()
        case .pillar3a: Pillar3aView()
        case .pension: PensionView()
        case .taxes: TaxesView()
        case let .taxYear(year): TaxYearView(year: year)
        case .importFiles: ImportView()
        case let .importShared(id): ImportView(shared: id).id(id)
        case let .importPending(id): ImportPendingView(pendingId: id)
        case let .importMapping(id): ImportMappingView(pendingId: id)
        case .settings: SettingsView()
        case .settingsCategories: CategoriesView()
        case .settingsPreferences: PreferencesView()
        case .settingsNotifications: NotificationsView()
        case .settingsAccount: AccountSettingsView()
        case .settingsMarketData: MarketDataView()
        case .settingsApplePay: ApplePayView()
        }
    }
}
