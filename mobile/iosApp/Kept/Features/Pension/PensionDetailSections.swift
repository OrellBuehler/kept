import SwiftUI

/// The newest certificate of each account, one section each, and below them the button for a new one and the older
/// certificates.
struct PensionCertificateSections: View {
    let current: [PensionPage.Certificate]
    let earlier: [PensionPage.Certificate]
    let onAdd: () -> Void
    let onEdit: (PensionPage.Certificate) -> Void
    let onDelete: (PensionPage.Certificate) -> Void

    /// Nil until the user opened or closed the older ones.
    @State private var earlierOpen: Bool?
    @Environment(\.formats) private var formats

    private var title: String {
        current.count > 1 ? "Your certificates" : "Your certificate"
    }

    var body: some View {
        ForEach(current) { certificate in
            currentSection(certificate)
        }
        Section {
            Button {
                onAdd()
            } label: {
                Label("Add new certificate", systemImage: "plus")
            }
            if !earlier.isEmpty {
                earlierGroup
            }
        } header: {
            if current.isEmpty { Text(title) }
        }
    }

    private func currentSection(_ certificate: PensionPage.Certificate) -> some View {
        let date = formats.date(certificate.asOf)
        let name = "certificate of \(certificate.accountName), \(date)"
        return Section {
            NavigationLink(value: Route.account(certificate.accountId)) {
                ValueRow(certificate.accountName, subtitle: "As of \(date)")
            }
            PensionProblemText(code: certificate.problem)
            ForEach(PensionLogic.certificateValues(certificate, formats: formats)) { item in
                PensionValueRow(item: item)
            }
            Button {
                onEdit(certificate)
            } label: {
                Label("Edit", systemImage: "pencil")
            }
            .accessibilityLabel("Edit \(name)")
            Button(role: .destructive) {
                onDelete(certificate)
            } label: {
                Label("Delete", systemImage: "trash")
            }
            .accessibilityLabel("Delete \(name)")
        } header: {
            if certificate.id == current.first?.id { Text(title) }
        } footer: {
            if current.count > 1, certificate.id == current.last?.id {
                Text("All of these count. Have you left one of the funds? Archive its account.")
            }
        }
    }

    private var earlierGroup: some View {
        let open = Binding<Bool>(
            get: { earlierOpen ?? PensionLogic.opensEarlier(current: current, earlier: earlier) },
            set: { earlierOpen = $0 }
        )
        let label = PensionLogic.earlierTitle(count: earlier.count, hasCurrent: !current.isEmpty)
        return DisclosureGroup(label, isExpanded: open) {
            ForEach(earlier) { certificate in
                earlierRow(certificate)
            }
        }
    }

    private func earlierRow(_ certificate: PensionPage.Certificate) -> some View {
        let date = formats.date(certificate.asOf)
        let savings = formats.money(certificate.savings, PensionLogic.currency)
        return HStack(alignment: .top, spacing: 8) {
            VStack(alignment: .leading, spacing: 2) {
                Text(certificate.accountName)
                Text("As of \(date) · \(savings)")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                PensionProblemText(code: certificate.problem)
            }
            Spacer(minLength: 8)
            Menu {
                Button {
                    onEdit(certificate)
                } label: {
                    Label("Edit", systemImage: "pencil")
                }
                Button(role: .destructive) {
                    onDelete(certificate)
                } label: {
                    Label("Delete", systemImage: "trash")
                }
            } label: {
                Image(systemName: "ellipsis")
                    .frame(width: 32, height: 32)
                    .contentShape(Rectangle())
            }
            .menuStyle(.button)
            .buttonStyle(.borderless)
            .accessibilityLabel("Actions for certificate of \(certificate.accountName), \(date)")
        }
    }
}

/// Birth month, AHV and spending, with the button for their form.
struct PensionProfileSection: View {
    let page: PensionPage
    let onEdit: () -> Void

    @Environment(\.formats) private var formats

    var body: some View {
        Section("You") {
            ForEach(PensionLogic.profileValues(page, formats: formats)) { item in
                PensionValueRow(item: item)
            }
            Button {
                onEdit()
            } label: {
                Label("Edit", systemImage: "pencil")
            }
            .accessibilityLabel("Edit your details")
        }
    }
}

struct PensionAssumptionsSection: View {
    let lines: [String]

    var body: some View {
        Section("What this assumes") {
            ForEach(lines, id: \.self) { line in
                Text(line).font(.footnote).foregroundStyle(.secondary)
            }
        }
    }
}

private struct PensionValueRow: View {
    let item: PensionValue

    var body: some View {
        LabeledContent(item.label) {
            VStack(alignment: .trailing, spacing: 2) {
                Text(item.value).monospacedDigit()
                if let detail = item.detail {
                    Text(detail).font(.caption).foregroundStyle(.secondary)
                }
            }
        }
    }
}

/// What does not fit about a certificate's numbers; nothing when they do.
private struct PensionProblemText: View {
    let code: String?

    var body: some View {
        if let text = PensionLogic.problemText(code) {
            Text(text).font(.subheadline).foregroundStyle(KeptColor.negative)
        }
    }
}
