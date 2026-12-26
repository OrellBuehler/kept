import SwiftUI

/// Everything that has no tab of its own.
struct MoreView: View {
    var body: some View {
        List {
            MoreSections { link in
                NavigationLink(value: link.route) {
                    ValueRow(link.title, systemImage: link.systemImage)
                }
            }
        }
        .navigationTitle("More")
    }
}

/// The pages without a tab in their groups, for the More tab and for the sidebar of an iPad.
struct MoreSections<Row: View>: View {
    @ViewBuilder let row: (MoreLink) -> Row

    var body: some View {
        Section {
            row(MoreLink("Budgets", "chart.pie", .budgets))
            row(MoreLink("Import", "square.and.arrow.up", .importFiles))
        }
        Section("Planning") {
            row(MoreLink("Forecast", "chart.line.uptrend.xyaxis", .forecast))
            row(MoreLink("Recurring", "repeat", .recurring))
        }
        Section("Wealth") {
            row(MoreLink("Savings goals", "target", .goals))
            row(MoreLink("Investments", "chart.xyaxis.line", .investments))
            row(MoreLink("Pillar 3a", "lock.shield", .pillar3a))
            row(MoreLink("Pension", "chair.lounge", .pension))
        }
        Section("Year-end") {
            row(MoreLink("Taxes", "scalemass", .taxes))
            row(MoreLink("Year in review", "calendar", .review))
            row(MoreLink("Reports", "doc.richtext", .reports))
        }
        Section {
            row(MoreLink("Settings", "gearshape", .settings))
        }
    }
}

struct MoreLink {
    let title: String
    let systemImage: String
    let route: Route

    init(_ title: String, _ systemImage: String, _ route: Route) {
        self.title = title
        self.systemImage = systemImage
        self.route = route
    }
}
