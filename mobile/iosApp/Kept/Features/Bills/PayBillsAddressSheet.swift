import SwiftUI

/// The address of who is paid, which banks ask for.
struct PayBillsAddressSheet: View {
    let store: PageStore<PayBillsPage>
    let bill: PayBillsPage.Bill
    let onSaved: () -> Void

    @State private var street: String
    @State private var houseNumber: String
    @State private var postalCode: String
    @State private var town: String
    @State private var country: String

    init(store: PageStore<PayBillsPage>, bill: PayBillsPage.Bill, onSaved: @escaping () -> Void) {
        self.store = store
        self.bill = bill
        self.onSaved = onSaved
        let fromIban = String((bill.creditorIban ?? "").prefix(2))
        _street = State(initialValue: bill.creditorStreet ?? "")
        _houseNumber = State(initialValue: bill.creditorHouseNumber ?? "")
        _postalCode = State(initialValue: bill.creditorPostalCode ?? "")
        _town = State(initialValue: bill.creditorTown ?? "")
        _country = State(initialValue: bill.creditorCountry ?? (fromIban.isEmpty ? "CH" : fromIban))
    }

    private var messageBinding: Binding<String?> {
        Binding(
            get: { store.message },
            set: { store.message = $0 }
        )
    }

    var body: some View {
        FormSheet(
            "Address of " + (bill.creditorName ?? "the sender"),
            busy: store.busy,
            error: store.formErrors["form"],
            submitLabel: "Save address",
            onSubmit: { await save() },
            content: { fields }
        )
        .messageAlert(messageBinding)
    }

    @ViewBuilder
    private var fields: some View {
        Section {
            field("Street", text: $street, error: "creditorStreet")
            field("No.", text: $houseNumber, error: "creditorHouseNumber")
            field("Postal code", text: $postalCode, error: "creditorPostalCode")
            field("Town", text: $town, error: "creditorTown")
        }
        Section {
            field("Country", text: $country, error: "creditorCountry")
                .textInputAutocapitalization(.characters)
        } footer: {
            Text("Two letters, such as CH or DE.")
        }
    }

    @ViewBuilder
    private func field(_ title: String, text: Binding<String>, error: String) -> some View {
        TextField(title, text: text)
            .autocorrectionDisabled()
        FieldError(store.formErrors[error])
    }

    private func save() async -> Bool {
        var form = FormFields()
        form.set("billId", bill.id)
        form.set("creditorIban", bill.creditorIban ?? "")
        form.set("creditorStreet", street)
        form.set("creditorHouseNumber", houseNumber)
        form.set("creditorPostalCode", postalCode)
        form.set("creditorTown", town)
        form.set("creditorCountry", country)
        guard await store.submit("saveAddress", form: form) != nil else { return false }
        onSaved()
        return true
    }
}
