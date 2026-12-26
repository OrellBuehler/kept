import SwiftUI

/// Which contribution the form edits (nil: a new manual one), optionally with the type preset.
struct Pillar3aContributionTarget: Identifiable {
    let id: String
    let contribution: Pillar3aPage.Contribution?
    let presetKind: String?
}

/// Pillar 3a: this year first, then the value, the contributions and, folded, the performance and earlier years.
struct Pillar3aView: View {
    @State private var store = PageStore<Pillar3aPage>(path: "pillar-3a")
    @State private var yearTarget: Pillar3aPage.Year?
    @State private var contributionTarget: Pillar3aContributionTarget?
    @State private var deleting: Pillar3aPage.Contribution?
    @State private var deletingOrphan: Pillar3aPage.Orphan?
    @Environment(Router.self) private var router

    private var canAdd: Bool {
        store.state.value?.overview.portfolios.isEmpty == false
    }

    var body: some View {
        PageView("Pillar 3a", store: store) { page in
            content(page)
        }
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                if canAdd {
                    Button {
                        openContribution(nil, presetKind: nil)
                    } label: {
                        Image(systemName: "plus")
                    }
                    .accessibilityLabel("Add contribution")
                }
            }
        }
        .sheet(item: $yearTarget) { year in
            Pillar3aYearSheet(store: store, year: year)
        }
        .sheet(item: $contributionTarget) { target in
            Pillar3aContributionSheet(
                store: store,
                contribution: target.contribution,
                presetKind: target.presetKind,
                portfolios: store.state.value?.overview.portfolios ?? [],
                gaps: store.state.value?.overview.gaps ?? []
            )
        }
        .confirmationDialog(
            deleteTitle,
            isPresented: deleteBinding,
            titleVisibility: .visible
        ) {
            Button(deleteButton, role: .destructive) {
                if let target = deleting {
                    Task { await deleteContribution(target) }
                }
            }
        } message: {
            Text(deleteMessage)
        }
        .confirmationDialog(
            "Delete this entry?",
            isPresented: orphanBinding,
            titleVisibility: .visible
        ) {
            Button("Delete", role: .destructive) {
                if let target = deletingOrphan {
                    Task { await deleteOrphan(target) }
                }
            }
        } message: {
            Text("The entry is removed and any gap years it holds are released.")
        }
    }

    // MARK: Delete dialogs

    private var isReset: Bool { deleting?.source == "detected" }

    private var deleteTitle: String {
        isReset ? "Reset this contribution?" : "Delete this contribution?"
    }

    private var deleteButton: String {
        isReset ? "Reset" : "Delete"
    }

    private var deleteMessage: String {
        if isReset {
            return "The payment stays, but its type, credit date, gap years and note are reset to an ordinary contribution on the booking date."
        }
        return "This contribution is removed and any gap years it closed are released."
    }

    private var deleteBinding: Binding<Bool> {
        Binding(
            get: { deleting != nil },
            set: { value in
                if !value { deleting = nil }
            }
        )
    }

    private var orphanBinding: Binding<Bool> {
        Binding(
            get: { deletingOrphan != nil },
            set: { value in
                if !value { deletingOrphan = nil }
            }
        )
    }

    // MARK: Content

    @ViewBuilder
    private func content(_ page: Pillar3aPage) -> some View {
        if page.accounts.isEmpty {
            ContentUnavailableView {
                Label("No Pillar 3a account yet", systemImage: "banknote")
            } description: {
                Text("Add an account of type Pillar 3a to see how much you can still pay in this year and what it is worth.")
            } actions: {
                Button("Go to accounts") { router.tab = .accounts }
                    .buttonStyle(.borderedProminent)
            }
        } else {
            list(page)
        }
    }

    private func list(_ page: Pillar3aPage) -> some View {
        List {
            if let year = page.currentYear {
                Pillar3aThisYearSection(
                    year: year,
                    today: page.today,
                    buyIn: page.pastYears.filter { $0.buyInEligible },
                    onLimit: { openYear(year) }
                )
            }
            Pillar3aOrphanSection(
                orphans: page.overview.orphanAnnotations,
                onDelete: { (orphan: Pillar3aPage.Orphan) in deletingOrphan = orphan }
            )
            Pillar3aValueSection(page: page)
            if !page.overview.portfolios.isEmpty {
                Pillar3aContributionSection(
                    contributions: page.contributions,
                    onEdit: { (contribution: Pillar3aPage.Contribution) in openContribution(contribution, presetKind: nil) },
                    onBuyIn: { (contribution: Pillar3aPage.Contribution) in openContribution(contribution, presetKind: "buy_in") },
                    onDelete: { (contribution: Pillar3aPage.Contribution) in deleting = contribution }
                )
                Pillar3aPerformanceSection(page: page)
            }
            Pillar3aPastYearsSection(years: page.pastYears, onLimit: { (year: Pillar3aPage.Year) in openYear(year) })
        }
    }

    // MARK: Actions

    private func openYear(_ year: Pillar3aPage.Year) {
        store.formErrors = [:]
        yearTarget = year
    }

    private func openContribution(_ contribution: Pillar3aPage.Contribution?, presetKind: String?) {
        store.formErrors = [:]
        var id = contribution?.key ?? "new"
        if let presetKind { id += "-" + presetKind }
        contributionTarget = Pillar3aContributionTarget(id: id, contribution: contribution, presetKind: presetKind)
    }

    private func deleteContribution(_ contribution: Pillar3aPage.Contribution) async {
        await store.submit("deleteContribution", form: Pillar3aText.deleteForm(contribution), showRefusal: true)
    }

    private func deleteOrphan(_ orphan: Pillar3aPage.Orphan) async {
        var form = FormFields()
        form.set("contributionId", orphan.id)
        await store.submit("deleteContribution", form: form, showRefusal: true)
    }
}
