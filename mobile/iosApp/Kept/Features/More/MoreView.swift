import SwiftUI

/// Everything that has no tab of its own.
struct MoreView: View {
    var body: some View {
        List {
            Section {
                link("Budgets", "chart.pie", .budgets)
                link("Import", "square.and.arrow.up", .importFiles)
            }
            Section("Planning") {
                link("Forecast", "chart.line.uptrend.xyaxis", .forecast)
                link("Recurring", "repeat", .recurring)
            }
            Section("Wealth") {
                link("Savings goals", "target", .goals)
                link("Investments", "chart.xyaxis.line", .investments)
                link("Pillar 3a", "lock.shield", .pillar3a)
                link("Pension", "chair.lounge", .pension)
            }
            Section("Year-end") {
                link("Taxes", "scalemass", .taxes)
                link("Year in review", "calendar", .review)
                link("Reports", "doc.richtext", .reports)
            }
            Section {
                link("Settings", "gearshape", .settings)
            }
        }
        .navigationTitle("More")
    }

    private func link(_ title: String, _ systemImage: String, _ route: Route) -> some View {
        NavigationLink(value: route) {
            ValueRow(title, systemImage: systemImage)
        }
        .marksOpen(route)
    }
}
