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

/// The signed-in app on an iPad: a sidebar with every page, and the page beside it. Bills and
/// Accounts show their list and what is open from it side by side. A link in the list replaces what
/// the stack beside it shows. There is no tab bar: it and split views do not share the top of the
/// screen well.
struct WideView: View {
    @Environment(Router.self) private var router
    @State private var width: CGFloat = 0
    /// What the user did with the sidebar, as long as it is not what happens anyway.
    @State private var sidebarChosen: Bool?

    private var hasList: Bool { router.tab == .bills || router.tab == .accounts }

    /// Whether the window has room for the sidebar beside the page.
    private var sidebarFits: Bool { width >= (hasList ? 1100 : 1000) }

    private var showsSidebar: Bool { sidebarChosen ?? sidebarFits }

    var body: some View {
        Group {
            if hasList {
                NavigationSplitView(columnVisibility: visibility) {
                    Sidebar()
                } content: {
                    list
                        .listStyle(.insetGrouped)
                        .navigationSplitViewColumnWidth(min: 320, ideal: 380, max: 440)
                } detail: {
                    details.id(router.tab)
                }
            } else {
                NavigationSplitView(columnVisibility: visibility) {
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

    /// The list of bills or accounts always stays; only the sidebar comes and goes.
    private var visibility: Binding<NavigationSplitViewVisibility> {
        Binding(
            get: {
                if showsSidebar { return .all }
                return hasList ? .doubleColumn : .detailOnly
            },
            set: { value in
                let shown = hasList ? value == .all : value != .detailOnly
                sidebarChosen = shown == sidebarFits ? nil : shown
            }
        )
    }

    @ViewBuilder
    private var list: some View {
        if router.tab == .bills { BillsView() } else { AccountsView() }
    }

    private var details: some View {
        let bills = router.tab == .bills
        return PageStack(path: router.path(for: router.tab), startsEmpty: true) {
            EmptyPage(title: bills ? "Choose a bill" : "Choose an account", systemImage: bills ? "doc.text" : "building.columns")
        }
    }

    @ViewBuilder
    private var page: some View {
        switch router.tab {
        case .payments:
            PageStack(path: router.path(for: .payments)) { PaymentsView(detailsBeside: true) }
        case .more:
            PageStack(path: pathBelowMore) { morePage }
        default:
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
            .background(KeptColor.page)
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
                row("Bills", "doc.text", .tab(.bills))
                    .badge(model.session?.overdueBills ?? 0)
                row("Accounts", "building.columns", .tab(.accounts))
            }
            MoreSections { link in
                row(link.title, link.systemImage, .page(link.route))
            }
        }
        .navigationTitle("Kept")
        .navigationSplitViewColumnWidth(min: 220, ideal: 260, max: 320)
    }

    private func row(_ title: String, _ systemImage: String, _ item: SidebarItem) -> some View {
        Label(title, systemImage: systemImage).tag(item)
    }
}
