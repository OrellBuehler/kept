import QuickLook
import SwiftUI

/// One tax year: the answer first, then your payments and the tax office's statement, or the deductions.
struct TaxYearView: View {
    let year: String

    @State private var store: PageStore<TaxYearPage>
    @State private var tab = "payments"
    @State private var preview: URL?
    @State private var addingCredit = false
    @State private var editingCredit: TaxYearPage.Credit?
    /// Kept from one added line to the next: a statement is copied in order.
    @State private var lastLineDate: String?
    @State private var editingDetails = false
    @State private var deletingCredit: TaxYearPage.Credit?
    @State private var confirmDeleteYear = false
    @Environment(Router.self) private var router

    init(year: String) {
        self.year = year
        _store = State(initialValue: PageStore<TaxYearPage>(path: "taxes/\(year)"))
    }

    var body: some View {
        PageView("Tax \(year)", store: store) { page in
            content(page)
        }
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                actionsMenu
            }
        }
        .quickLookPreview($preview)
        .sheet(isPresented: $addingCredit) {
            creditSheet
        }
        .sheet(item: $editingCredit) { line in
            editSheet(line)
        }
        .sheet(isPresented: $editingDetails) {
            detailsSheet
        }
        .confirmationDialog(
            "Delete this statement line?",
            isPresented: creditBinding,
            titleVisibility: .visible
        ) {
            Button("Delete", role: .destructive) {
                if let credit = deletingCredit {
                    Task { await deleteCredit(credit) }
                }
            }
        } message: {
            Text("The line of the tax office's statement is removed.")
        }
        .confirmationDialog(
            "Delete the details of tax year \(year)?",
            isPresented: $confirmDeleteYear,
            titleVisibility: .visible
        ) {
            Button("Delete", role: .destructive) {
                Task { await deleteYear() }
            }
        } message: {
            Text("The tax office, the final tax amount and the statement lines are removed. Payments and bills keep their tax year.")
        }
    }

    private var actionsMenu: some View {
        Menu {
            Button {
                Task { await openReport("tax") }
            } label: {
                Label("Tax report (PDF)", systemImage: "doc.text")
            }
            Button {
                Task { await openReport("tax-deductions") }
            } label: {
                Label("Deductions report (PDF)", systemImage: "doc.text")
            }
            if let details = store.state.value?.reconciliation.year {
                Button {
                    editingDetails = true
                } label: {
                    Label("Edit year details", systemImage: "pencil")
                }
                if details.id != nil {
                    Button(role: .destructive) {
                        confirmDeleteYear = true
                    } label: {
                        Label("Delete year details", systemImage: "trash")
                    }
                }
            }
        } label: {
            Image(systemName: "ellipsis.circle")
        }
        .accessibilityLabel("More actions")
    }

    private var creditBinding: Binding<Bool> {
        Binding(
            get: { deletingCredit != nil },
            set: { value in
                if !value { deletingCredit = nil }
            }
        )
    }

    // MARK: Content

    @ViewBuilder
    private func content(_ page: TaxYearPage) -> some View {
        List {
            Section {
                Picker("View", selection: $tab) {
                    Text("Payments").tag("payments")
                    Text("Deductions").tag("deductions")
                }
                .pickerStyle(.segmented)
                .labelsHidden()
            }
            if page.deductionMoves > 0 {
                movesSection(page.deductionMoves)
            }
            if tab == "payments" {
                TaxSummarySection(reconciliation: page.reconciliation, onEnterTotal: { editingDetails = true })
                TaxPaymentsSections(
                    store: store,
                    reconciliation: page.reconciliation,
                    onAddCredit: { addingCredit = true },
                    onEditCredit: { (credit: TaxYearPage.Credit) in editingCredit = credit },
                    onDeleteCredit: { (credit: TaxYearPage.Credit) in deletingCredit = credit }
                )
            } else {
                TaxDeductionSections(store: store, page: page)
            }
        }
    }

    @ViewBuilder
    private func movesSection(_ count: Int) -> some View {
        Section {
            Button("Review") { tab = "deductions" }
            Button("Undo") {
                Task { await store.submit("undoDeductionMoves", showRefusal: true) }
            }
            Button("Dismiss") {
                Task { await store.submit("dismissDeductionMoves", showRefusal: true) }
            }
        } header: {
            Text("Moved during the last update")
        } footer: {
            Text(count == 1
                ? "1 payment now counts as a deduction instead of a tax payment."
                : "\(count) payments now count as a deduction instead of a tax payment.")
        }
    }

    // MARK: Sheets

    @ViewBuilder
    private var creditSheet: some View {
        if let details = store.state.value?.reconciliation.year {
            TaxCreditSheet(store: store, currency: details.currency, date: lastLineDate) { added in
                lastLineDate = added
            }
        }
    }

    @ViewBuilder
    private func editSheet(_ line: TaxYearPage.Credit) -> some View {
        if let details = store.state.value?.reconciliation.year {
            TaxCreditSheet(store: store, currency: details.currency, line: line)
        }
    }

    @ViewBuilder
    private var detailsSheet: some View {
        if let details = store.state.value?.reconciliation.year {
            TaxDetailsSheet(
                store: store,
                title: "Details",
                submitLabel: "Save",
                action: "saveDetails",
                fixedYear: String(details.year),
                initialYear: String(details.year),
                authority: details.authority ?? "",
                currency: details.currency,
                assessedTotal: assessedInput(details),
                notes: details.notes ?? ""
            )
        }
    }

    private func assessedInput(_ details: TaxYearPage.Details) -> String {
        guard let total = details.assessedTotal else { return "" }
        return Formats.amountInput(total, details.currency)
    }

    // MARK: Actions

    private func deleteCredit(_ credit: TaxYearPage.Credit) async {
        await store.submit("deleteCredit", form: FormFields(["creditId": credit.id]), showRefusal: true)
    }

    private func deleteYear() async {
        do {
            let result = try await SDKClient.shared.action(store.path, "deleteYear")
            if result.ok {
                router.pop()
            } else {
                store.message = result.message ?? "The tax year could not be deleted."
            }
        } catch let error as KeptError {
            store.message = error.message
        } catch {
            store.message = error.localizedDescription
        }
    }

    private func openReport(_ kind: String) async {
        do {
            let file = try await SDKClient.shared.download("reports/\(kind)", query: ["year": year])
            let url = FileManager.default.temporaryDirectory.appendingPathComponent("\(kind)-\(year).pdf")
            try file.data.write(to: url)
            preview = url
        } catch let error as KeptError {
            store.message = error.message
        } catch {
            store.message = error.localizedDescription
        }
    }
}
