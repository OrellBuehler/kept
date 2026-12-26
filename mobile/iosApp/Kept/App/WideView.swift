import SwiftUI

/// A row of the iPad's sidebar: a tab, or a page that is under "More" on an iPhone.
enum SidebarItem: Hashable {
    case tab(AppTab)
    case page(Route)
}

extension Router {
    /// The open row of the sidebar. A tab opens as it was left, a page from its start.
    var sidebarItem: SidebarItem? {
        get {
            guard tab == .more else { return .tab(tab) }
            return paths[.more]?.first.map { SidebarItem.page($0) }
        }
        set {
            switch newValue {
            case let .tab(chosen):
                tab = chosen
            case let .page(route):
                paths[.more] = [route]
                tab = .more
            case nil:
                break
            }
        }
    }
}

/// The signed-in app on an iPad: a sidebar with every page, and the page beside it. Payments, Bills and
/// Accounts show their list and what is open from it side by side. A link in the list replaces what
/// the stack beside it shows. There is no tab bar: it and split views do not share the top of the
/// screen well.
struct WideView: View {
    @Environment(Router.self) private var router
    /// Nil until measured. The columns are only laid out then, so none of them appears just to go away.
    @State private var width: CGFloat?
    /// What the user did with the sidebar, as long as it is not what happens anyway.
    @State private var sidebarChosen: Bool?

    private var hasList: Bool { router.tab != .overview && router.tab != .more }

    /// Whether the window has room for the sidebar beside the page.
    private var sidebarFits: Bool { (width ?? 0) >= (hasList ? 1100 : 1000) }

    private var showsSidebar: Bool { sidebarChosen ?? sidebarFits }

    var body: some View {
        Group {
            if width == nil {
                Color(.systemGroupedBackground).ignoresSafeArea()
            } else if hasList {
                NavigationSplitView(columnVisibility: visibility(besideList: true)) {
                    Sidebar()
                } content: {
                    list
                        .listStyle(.insetGrouped)
                        .navigationSplitViewColumnWidth(min: 320, ideal: 380, max: 440)
                } detail: {
                    details
                }
            } else {
                NavigationSplitView(columnVisibility: visibility(besideList: false)) {
                    Sidebar()
                } detail: {
                    page
                }
            }
        }
        .navigationSplitViewStyle(.balanced)
        .onGeometryChange(for: CGFloat.self) { proxy in
            proxy.size.width
        } action: { value in
            width = value
        }
        .onChange(of: sidebarFits) { sidebarChosen = nil }
        .onChange(of: router.sidebarItem) {
            if !sidebarFits { sidebarChosen = nil }
        }
    }

    /// The list always stays; only the sidebar comes and goes. Each layout reports only for itself: the
    /// one that goes away may still have something to say.
    private func visibility(besideList: Bool) -> Binding<NavigationSplitViewVisibility> {
        Binding(
            get: {
                if showsSidebar { return .all }
                return besideList ? .doubleColumn : .detailOnly
            },
            set: { value in
                guard besideList == hasList else { return }
                let shown = besideList ? value == .all : value != .detailOnly
                sidebarChosen = shown == sidebarFits ? nil : shown
            }
        )
    }

    @ViewBuilder
    private var list: some View {
        switch router.tab {
        case .payments: PaymentsView(isTab: true)
        case .bills: BillsView()
        default: AccountsView()
        }
    }

    @ViewBuilder
    private var details: some View {
        switch router.tab {
        case .payments:
            if let payment = router.payment, router.paths[.payments, default: []].isEmpty {
                PaymentSheet(accountId: payment.accountId, transactionId: payment.id, onClose: { router.payment = nil })
                    .id(payment)
            } else {
                stack(.payments, "Choose a payment", "list.bullet.rectangle", startsEmpty: router.payment == nil)
            }
        case .bills:
            stack(.bills, "Choose a bill", "doc.text")
        default:
            stack(.accounts, "Choose an account", "building.columns")
        }
    }

    private func stack(_ tab: AppTab, _ hint: String, _ systemImage: String, startsEmpty: Bool = true) -> some View {
        PageStack(path: router.path(for: tab), startsEmpty: startsEmpty) {
            EmptyPage(title: hint, systemImage: systemImage)
        }
    }

    @ViewBuilder
    private var page: some View {
        if router.tab == .more {
            PageStack(path: pathBelowMore) { morePage }
        } else {
            PageStack(path: router.path(for: .overview)) { DashboardView() }
        }
    }

    /// The sidebar takes the place of the More tab, so the page chosen in it is where the stack starts.
    @ViewBuilder
    private var morePage: some View {
        if let route = router.paths[.more]?.first {
            RoutePage(route: route).id(route)
        } else {
            EmptyPage(title: "Choose a page", systemImage: "sidebar.left")
        }
    }

    private var pathBelowMore: Binding<[Route]> {
        Binding(
            get: { Array(router.paths[.more, default: []].dropFirst()) },
            set: { router.paths[.more] = Array(router.paths[.more, default: []].prefix(1)) + $0 }
        )
    }
}

private struct EmptyPage: View {
    let title: String
    let systemImage: String

    var body: some View {
        ContentUnavailableView(title, systemImage: systemImage)
            .background(Color(.systemGroupedBackground))
    }
}

private struct Sidebar: View {
    @Environment(AppModel.self) private var model
    @Environment(Router.self) private var router

    var body: some View {
        @Bindable var router = router
        List(selection: $router.sidebarItem) {
            Section {
                row("Overview", "square.grid.2x2", .tab(.overview))
                row("Payments", "list.bullet.rectangle", .tab(.payments))
                row("Bills", "doc.text", .tab(.bills), count: model.session?.overdueBills ?? 0)
                row("Accounts", "building.columns", .tab(.accounts))
            }
            MoreSections { link in
                row(link.title, link.systemImage, .page(link.route))
            }
        }
        .navigationTitle("Kept")
        .navigationSplitViewColumnWidth(min: 220, ideal: 260, max: 320)
    }

    /// The tag comes last: a badge around it hides it from the selection.
    private func row(_ title: String, _ systemImage: String, _ item: SidebarItem, count: Int = 0) -> some View {
        Label(title, systemImage: systemImage).badge(count).tag(item)
    }
}
