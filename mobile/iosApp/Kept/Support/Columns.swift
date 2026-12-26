import Observation
import SwiftUI

extension EnvironmentValues {
    /// Whether there is room for a list and its details side by side (an iPad).
    @Entry var wide = false
}

/// Counts the actions that changed data, for the lists that stay on screen beside the details.
@MainActor
@Observable
final class DataChanges {
    static let shared = DataChanges()

    private(set) var count = 0
    @ObservationIgnored private var source: ObjectIdentifier?

    func record(by store: AnyObject) {
        source = ObjectIdentifier(store)
        count += 1
    }

    func lastWasBy(_ store: AnyObject) -> Bool {
        source == ObjectIdentifier(store)
    }
}

extension View {
    /// Marks the row whose page is open beside the list.
    func marksOpen(_ route: Route) -> some View {
        modifier(OpenRowMark(route: route))
    }

    /// Loads the list again after an action on the details beside it.
    func reloadsBesideDetails<T: Decodable & Sendable>(_ store: PageStore<T>) -> some View {
        modifier(ReloadBesideDetails(store: store))
    }

    /// Keeps lists and forms at a width that reads well, in the middle of a wide screen.
    func readableWidth() -> some View {
        modifier(ReadableWidth())
    }
}

private struct OpenRowMark: ViewModifier {
    let route: Route

    @Environment(\.wide) private var wide
    @Environment(Router.self) private var router

    private var open: Bool {
        wide && router.paths[router.tab]?.first == route
    }

    func body(content: Content) -> some View {
        content.listRowBackground(open ? Color.accentColor.opacity(0.15) : nil)
    }
}

private struct ReloadBesideDetails<T: Decodable & Sendable>: ViewModifier {
    let store: PageStore<T>

    @Environment(\.wide) private var wide

    func body(content: Content) -> some View {
        content.onChange(of: DataChanges.shared.count) {
            guard wide, !DataChanges.shared.lastWasBy(store) else { return }
            Task { await store.load() }
        }
    }
}

private struct ReadableWidth: ViewModifier {
    @State private var margin: CGFloat = 0

    func body(content: Content) -> some View {
        content
            .safeAreaPadding(.horizontal, margin)
            .onGeometryChange(for: CGFloat.self) { proxy in
                max(0, (proxy.size.width - 720) / 2)
            } action: { value in
                margin = value
            }
    }
}
