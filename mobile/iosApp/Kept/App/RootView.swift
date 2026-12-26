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
                ServerView().readableWidth()
            case let .signedOut(serverURL, expired):
                LoginView(serverURL: serverURL, expired: expired).readableWidth()
            case .signedIn:
                MainView()
            }
        }
        .messageAlert($model.shareProblem)
    }
}

/// The signed-in app: five tabs, everything else is pushed onto the tab's stack. On an iPad the tabs
/// that lead to details show them beside the list.
struct MainView: View {
    @Environment(AppModel.self) private var model
    @Environment(Router.self) private var router
    @Environment(\.horizontalSizeClass) private var sizeClass
    @State private var addedPayment = false

    private var wide: Bool { sizeClass == .regular }

    var body: some View {
        @Bindable var router = router
        TabView(selection: $router.tab) {
            Tab("Overview", systemImage: "square.grid.2x2", value: AppTab.overview) {
                stack(.overview) { DashboardView() }
            }
            Tab("Payments", systemImage: "list.bullet.rectangle", value: AppTab.payments) {
                stack(.payments) { PaymentsView(detailsBeside: wide) }
            }
            Tab("Bills", systemImage: "doc.text", value: AppTab.bills) {
                columns(.bills, empty: "Choose a bill", systemImage: "doc.text") { BillsView() }
            }
            .badge(model.session?.overdueBills ?? 0)
            Tab("Accounts", systemImage: "building.columns", value: AppTab.accounts) {
                columns(.accounts, empty: "Choose an account", systemImage: "building.columns") { AccountsView() }
            }
            Tab("More", systemImage: "ellipsis", value: AppTab.more) {
                columns(.more, empty: "Choose a page", systemImage: "ellipsis") { MoreView() }
            }
        }
        .environment(\.wide, wide)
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

    /// The tab's list with the page it leads to beside it, where there is room. A link in the list
    /// replaces what the stack in the second column shows.
    @ViewBuilder
    private func columns<Content: View>(
        _ tab: AppTab,
        empty: String,
        systemImage: String,
        @ViewBuilder root: () -> Content
    ) -> some View {
        if wide {
            NavigationSplitView(columnVisibility: .constant(.all)) {
                root()
                    .listStyle(.insetGrouped)
                    .toolbar(removing: .sidebarToggle)
                    .navigationSplitViewColumnWidth(min: 320, ideal: 380, max: 440)
            } detail: {
                stack(tab) {
                    ContentUnavailableView(empty, systemImage: systemImage)
                        .background(KeptColor.page)
                }
            }
            .navigationSplitViewStyle(.balanced)
        } else {
            stack(tab, root: root)
        }
    }

    @ViewBuilder
    private func destination(_ route: Route) -> some View {
        switch route {
        case let .account(id): AccountView(id: id)
        case let .accountImports(id): AccountImportsView(id: id)
        case let .bill(id): BillView(id: id)
        case .billNew: BillNewView()
        case .payBills: PayBillsView()
        case let .billFromDocument(id): BillNewView(documentId: id)
        case let .billShared(id): BillNewView(shared: id).id(id)
        case let .paymentsFiltered(query): PaymentsView(query: query)
        case .budgets: BudgetsView()
        case .goals: GoalsView()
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
        case .settingsCalendar: CalendarLinksView()
        }
    }
}
