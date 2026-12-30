import SwiftUI

/// Adds a budget or edits one: category, period, currency and the amount.
struct BudgetsFormSheet: View {
    let store: PageStore<BudgetsPage>
    let row: BudgetsPage.Row?
    let categories: [BudgetsPage.Category]
    /// Whether the server knows yearly budgets.
    let hasPeriods: Bool

    @State private var categoryId: String
    @State private var period: BudgetsPage.Period
    @State private var currency: String
    @State private var amount: String

    init(
        store: PageStore<BudgetsPage>,
        row: BudgetsPage.Row?,
        rowCurrency: String,
        period: BudgetsPage.Period,
        hasPeriods: Bool,
        categories: [BudgetsPage.Category],
        presetCategoryId: String?,
        currencies: [String],
        defaultCurrency: String
    ) {
        self.store = store
        self.row = row
        self.categories = categories
        self.hasPeriods = hasPeriods
        let startCategory = row?.categoryId ?? presetCategoryId ?? categories.first?.id ?? ""
        let startCurrency = rowCurrency.isEmpty ? (currencies.first ?? defaultCurrency) : rowCurrency
        var startAmount = ""
        if let row { startAmount = Formats.amountInput(row.budget, startCurrency) }
        _categoryId = State(initialValue: startCategory)
        _period = State(initialValue: period)
        _currency = State(initialValue: startCurrency)
        _amount = State(initialValue: startAmount)
    }

    var body: some View {
        FormSheet(
            row == nil ? "Add budget" : "Edit budget",
            busy: store.busy,
            error: store.formErrors["form"],
            submitLabel: row == nil ? "Add budget" : "Save",
            onSubmit: { await save() },
            content: { fields }
        )
    }

    @ViewBuilder
    private var fields: some View {
        Section {
            Picker("Category", selection: $categoryId) {
                ForEach(categories) { category in
                    Text(BudgetsLogic.categoryLabel(category, in: categories)).tag(category.id)
                }
            }
            FieldError(store.formErrors["categoryId"])
            if hasPeriods {
                Picker("Period", selection: $period) {
                    Text("Monthly").tag(BudgetsPage.Period.month)
                    Text("Yearly").tag(BudgetsPage.Period.year)
                }
                FieldError(store.formErrors["period"])
            }
            TextField("Currency", text: $currency)
                .textInputAutocapitalization(.characters)
                .autocorrectionDisabled()
            FieldError(store.formErrors["currency"])
            AmountField(
                period == .year ? "Yearly amount" : "Monthly amount",
                text: $amount,
                currency: currency.uppercased()
            )
            FieldError(store.formErrors["amount"])
        } footer: {
            Text(hint)
        }
    }

    private var hint: String {
        if period == .year {
            return "A spending limit from January to December for a category, for bills that do not come every month. "
                + "It includes the category's subcategories."
        }
        return "A monthly spending limit for a category, in one currency. "
            + "It includes the category's subcategories, except those with a yearly budget."
    }

    private func save() async -> Bool {
        var form = FormFields()
        if let row { form.set("id", row.budgetId) }
        form.set("categoryId", categoryId)
        form.set("currency", currency.trimmingCharacters(in: .whitespaces).uppercased())
        form.set("amount", amount)
        if hasPeriods { form.set("period", period.rawValue) }
        let action = row == nil ? "createBudget" : "updateBudget"
        let result = await store.submit(action, form: form)
        return result != nil
    }
}
