import SwiftUI

/// The latest payments that count; all of them, with a year filter, behind "Show all".
struct Pillar3aContributionSection: View {
    let contributions: [Pillar3aPage.Contribution]
    let onEdit: (Pillar3aPage.Contribution) -> Void
    let onBuyIn: (Pillar3aPage.Contribution) -> Void
    let onDelete: (Pillar3aPage.Contribution) -> Void

    @State private var showAll = false
    @State private var yearFilter = "all"
    @Environment(\.formats) private var formats

    private var years: [Int] {
        Set(contributions.map(\.year)).sorted(by: >)
    }

    private var visible: [Pillar3aPage.Contribution] {
        if !showAll { return Array(contributions.prefix(Pillar3aText.contributionPreview)) }
        if yearFilter == "all" { return contributions }
        return contributions.filter { String($0.year) == yearFilter }
    }

    var body: some View {
        Section {
            if showAll, years.count > 1 {
                yearPicker
            }
            if visible.isEmpty {
                Text("No contributions yet. Import a statement that has them, or add one by hand.")
                    .foregroundStyle(.secondary)
            }
            ForEach(visible, id: \.key) { contribution in
                row(contribution)
            }
            if contributions.count > Pillar3aText.contributionPreview {
                Button(showAll ? "Show fewer" : "Show all \(contributions.count)") {
                    showAll.toggle()
                }
            }
        } header: {
            Text("Contributions")
        }
    }

    private var yearPicker: some View {
        Picker("Year", selection: $yearFilter) {
            Text("All years").tag("all")
            ForEach(years, id: \.self) { year in
                Text(String(year)).tag(String(year))
            }
        }
    }

    private func subtitle(_ contribution: Pillar3aPage.Contribution) -> String {
        var line = contribution.portfolioName
        if contribution.source == "manual" { line += " · added by hand" }
        if contribution.dateOverridden, let booking = contribution.bookingDate {
            line += " · booked " + formats.date(booking)
        }
        return line
    }

    private func buyInText(_ contribution: Pillar3aPage.Contribution) -> String {
        if contribution.gapYears.isEmpty { return "Buy-in" }
        return "Buy-in for " + Pillar3aText.yearsText(contribution.gapYears)
    }

    private func row(_ contribution: Pillar3aPage.Contribution) -> some View {
        Button {
            onEdit(contribution)
        } label: {
            label(contribution)
        }
        .tint(.primary)
        .swipeActions { removeButton(contribution) }
        .contextMenu {
            Button {
                onEdit(contribution)
            } label: {
                Label("Edit", systemImage: "pencil")
            }
            if contribution.kind != "buy_in" {
                Button {
                    onBuyIn(contribution)
                } label: {
                    Label("Mark as buy-in", systemImage: "arrow.left.arrow.right")
                }
            }
            removeButton(contribution)
        }
    }

    private func label(_ contribution: Pillar3aPage.Contribution) -> some View {
        HStack(alignment: .top, spacing: 8) {
            VStack(alignment: .leading, spacing: 3) {
                Text(formats.date(contribution.date))
                Text(subtitle(contribution))
                    .font(.caption)
                    .foregroundStyle(.secondary)
                if contribution.kind == "buy_in" {
                    Pill(buyInText(contribution), color: .accentColor)
                }
                if let note = contribution.note, !note.isEmpty {
                    Text(note).font(.caption).foregroundStyle(.secondary)
                }
                if let warning = contribution.lateDecemberWarning {
                    Text(warning).font(.caption).foregroundStyle(KeptColor.warning)
                }
            }
            Spacer(minLength: 8)
            AmountText(contribution.amount, "CHF")
        }
    }

    /// A manual entry is deleted; an annotated payment goes back to an ordinary contribution.
    @ViewBuilder
    private func removeButton(_ contribution: Pillar3aPage.Contribution) -> some View {
        if contribution.source == "manual" {
            Button(role: .destructive) {
                onDelete(contribution)
            } label: {
                Label("Delete", systemImage: "trash")
            }
        } else if contribution.id != nil {
            Button {
                onDelete(contribution)
            } label: {
                Label("Reset to ordinary", systemImage: "arrow.clockwise")
            }
            .tint(.orange)
        }
    }
}

/// Entries whose payment no longer counts as a contribution.
struct Pillar3aOrphanSection: View {
    let orphans: [Pillar3aPage.Orphan]
    let onDelete: (Pillar3aPage.Orphan) -> Void

    @Environment(\.formats) private var formats

    var body: some View {
        if !orphans.isEmpty {
            Section {
                ForEach(orphans) { orphan in
                    row(orphan)
                }
            } header: {
                Text("Entries without a payment")
            } footer: {
                Text("Their payment no longer counts as a contribution (changed reference or refund). A buy-in among them keeps its years closed until you delete it.")
            }
        }
    }

    private func text(_ orphan: Pillar3aPage.Orphan) -> String {
        var kind = "Ordinary"
        if orphan.kind == "buy_in" {
            let years = Pillar3aText.yearsText(orphan.gapYears)
            kind = "Buy-in for " + (years.isEmpty ? "no year" : years)
        }
        return formats.date(orphan.date) + " · " + kind
    }

    private func row(_ orphan: Pillar3aPage.Orphan) -> some View {
        ValueRow(orphan.portfolioName, subtitle: text(orphan)) {
            Button("Delete") { onDelete(orphan) }
                .buttonStyle(.borderless)
        }
    }
}
