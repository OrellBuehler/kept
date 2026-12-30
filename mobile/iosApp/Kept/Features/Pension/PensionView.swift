import SwiftUI

/// Which certificate the form edits (nil: a new one).
struct PensionCertificateTarget: Identifiable {
    let id: String
    let certificate: PensionPage.Certificate?
}

/// What to expect a month in retirement: the answer, what can be tried out, and the numbers behind it.
struct PensionView: View {
    @State private var store = PageStore<PensionPage>(path: "pension")
    @State private var picked = PensionPick()
    /// The waiting reload after a change under "What if".
    @State private var reload: Task<Void, Never>?
    @State private var certificateTarget: PensionCertificateTarget?
    @State private var editingProfile = false
    @State private var deleting: PensionPage.Certificate?
    @Environment(\.formats) private var formats

    var body: some View {
        PageView("Pension", store: store) { page in
            content(page)
        }
        .onChange(of: wantedQuery) { _, query in
            schedule(query)
        }
        .sheet(item: $certificateTarget) { target in
            certificateSheet(target)
        }
        .sheet(isPresented: $editingProfile) {
            profileSheet
        }
        .confirmationDialog(
            deleteTitle,
            isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }),
            titleVisibility: .visible,
            presenting: deleting
        ) { certificate in
            Button("Delete", role: .destructive) { Task { await delete(certificate) } }
        } message: { _ in
            Text("The balance it recorded stays on the account.")
        }
    }

    private var wantedQuery: [String: String] {
        PensionLogic.query(picked, maxBuyIn: store.state.value?.scenario.maxBuyIn)
    }

    /// Asks for a new estimate shortly after the last change; the old one stays on screen meanwhile.
    private func schedule(_ query: [String: String]) {
        reload?.cancel()
        reload = Task {
            try? await Task.sleep(for: .milliseconds(300))
            if Task.isCancelled { return }
            store.query = query
            await store.load()
        }
    }

    @ViewBuilder
    private func content(_ page: PensionPage) -> some View {
        if PensionLogic.isEmpty(page) {
            emptyState
        } else {
            list(page)
        }
    }

    private var emptyState: some View {
        ContentUnavailableView {
            Label("Take the pension certificate your fund sends every year", systemImage: "chair.lounge")
        } description: {
            Text("It is called Vorsorgeausweis or certificat de prévoyance. A few of its numbers show what you can expect a month.")
        } actions: {
            Button("Add your pension certificate") { openCertificate(nil) }
                .buttonStyle(.borderedProminent)
        }
    }

    private func list(_ page: PensionPage) -> some View {
        let current = PensionLogic.currentCertificates(page)
        let whatIf = PensionLogic.showsWhatIf(page)
        return List {
            PensionAnswerSection(
                page: page,
                showsWarnings: !whatIf,
                onAddCertificate: { openCertificate(nil) },
                onEditProfile: { openProfile() }
            )
            if whatIf {
                PensionWhatIfSection(page: page, current: current, picked: $picked)
            }
            if PensionLogic.showsTax(page) {
                PensionTaxSection(tax: page.projection?.lumpSumTax, onEditProfile: { openProfile() })
            }
            if !page.certificates.isEmpty {
                PensionCertificateSections(
                    current: current,
                    earlier: PensionLogic.earlierCertificates(page),
                    onAdd: { openCertificate(nil) },
                    onEdit: { (certificate: PensionPage.Certificate) in openCertificate(certificate) },
                    onDelete: { (certificate: PensionPage.Certificate) in deleting = certificate }
                )
            }
            PensionProfileSection(page: page, onEdit: { openProfile() })
            assumptions(page, current: current)
        }
    }

    @ViewBuilder
    private func assumptions(_ page: PensionPage, current: [PensionPage.Certificate]) -> some View {
        if let projection = page.projection, !PensionLogic.reached(page) {
            PensionAssumptionsSection(
                lines: PensionLogic.assumptions(
                    current,
                    uncounted: page.uncounted ?? [],
                    conversionBps: projection.conversionBps,
                    pillar3aYearly: page.pillar3a.yearly,
                    ahv: (page.ahv?.monthly ?? 0) > 0,
                    formats: formats
                )
            )
        }
    }

    private func openCertificate(_ certificate: PensionPage.Certificate?) {
        store.formErrors = [:]
        certificateTarget = PensionCertificateTarget(id: certificate?.id ?? "new", certificate: certificate)
    }

    private func openProfile() {
        store.formErrors = [:]
        editingProfile = true
    }

    private func certificateSheet(_ target: PensionCertificateTarget) -> some View {
        let page = store.state.value
        let accountId = page.flatMap { (value: PensionPage) -> String? in
            PensionLogic.currentCertificates(value).first?.accountId
        }
        return PensionCertificateSheet(
            store: store,
            certificate: target.certificate,
            readsDocuments: page.map { PensionLogic.knowsTax($0) } ?? false,
            accounts: page?.accounts ?? [],
            defaultAccountId: accountId
        )
    }

    @ViewBuilder
    private var profileSheet: some View {
        if let page = store.state.value {
            PensionProfileSheet(store: store, page: page)
        }
    }

    private var deleteTitle: String {
        guard let deleting else { return "Delete the certificate of this fund?" }
        return "Delete the certificate of \(deleting.accountName), \(formats.date(deleting.asOf))?"
    }

    private func delete(_ certificate: PensionPage.Certificate) async {
        var form = FormFields()
        form.set("id", certificate.id)
        await store.submit("deleteCertificate", form: form, showRefusal: true)
    }
}
