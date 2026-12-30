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

/// The signed-in app: five tabs, everything else is pushed onto the tab's stack. An iPad has room for
/// a sidebar instead (`WideView`).
struct MainView: View {
    @Environment(AppModel.self) private var model
    @Environment(Router.self) private var router
    @Environment(\.horizontalSizeClass) private var sizeClass
    @State private var addedPayment = false
    @State private var keptPayment = false
    @State private var notice: String?

    private var wide: Bool { sizeClass == .regular }

    var body: some View {
        @Bindable var router = router
        Group {
            if wide { WideView() } else { tabs }
        }
        .environment(\.wide, wide)
        .sheet(isPresented: $router.addingPayment, onDismiss: reportAddedPayment) {
            AddPaymentSheet(onAdded: { waits in
                addedPayment = !waits
                keptPayment = waits
            })
        }
        // One that gets through this way reloads the lists by itself: it counts as sent later.
        .sheet(item: $router.editingPayment, onDismiss: reportAddedPayment) { payment in
            AddPaymentSheet(waits: payment, onAdded: { waits in keptPayment = waits })
        }
        .messageAlert($notice)
    }

    private var tabs: some View {
        @Bindable var router = router
        return TabView(selection: $router.tab) {
            Tab("Overview", systemImage: "square.grid.2x2", value: AppTab.overview) {
                PageStack(path: router.path(for: .overview)) { DashboardView() }
            }
            Tab("Payments", systemImage: "list.bullet.rectangle", value: AppTab.payments) {
                PageStack(path: router.path(for: .payments)) { PaymentsView(isTab: true) }
            }
            .badge(WaitingPayments.shared.problems)
            Tab("Bills", systemImage: "doc.text", value: AppTab.bills) {
                PageStack(path: router.path(for: .bills)) { BillsView() }
            }
            .badge(model.session?.overdueBills ?? 0)
            Tab("Accounts", systemImage: "building.columns", value: AppTab.accounts) {
                PageStack(path: router.path(for: .accounts)) { AccountsView() }
            }
            Tab("More", systemImage: "ellipsis", value: AppTab.more) {
                PageStack(path: router.path(for: .more)) { MoreView() }
            }
        }
    }

    /// Counted once the form is gone, so the list can show its message.
    private func reportAddedPayment() {
        if addedPayment { router.paymentsAdded += 1 }
        addedPayment = false
        if keptPayment { notice = WaitingPayments.keptMessage }
        keptPayment = false
    }
}

/// A page with what is pushed onto it.
struct PageStack<Root: View>: View {
    @Binding var path: [Route]
    /// Whether the root is only a hint to choose something: the page on it then has no back button.
    var startsEmpty = false
    @ViewBuilder let root: () -> Root

    var body: some View {
        NavigationStack(path: $path) {
            root()
                .navigationDestination(for: Route.self) { route in
                    RoutePage(route: route)
                        .navigationBarBackButtonHidden(startsEmpty && path.count <= 1)
                        .id(route)
                }
        }
    }
}

struct RoutePage: View {
    let route: Route

    var body: some View {
        switch route {
        case let .account(id): AccountView(id: id)
        case let .accountImports(id): AccountImportsView(id: id)
        case let .bill(id): BillView(id: id).id(id)
        case .billNew: BillNewView()
        case .payBills: PayBillsView()
        case .billScan: BillNewView(startScanning: true)
        case let .billFromDocument(id): BillNewView(documentId: id)
        case let .billShared(id): BillNewView(shared: id).id(id)
        case let .paymentsFiltered(query): PaymentsView(query: query).id(query)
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
        case .settingsApplePay: ApplePayView()
        }
    }
}
