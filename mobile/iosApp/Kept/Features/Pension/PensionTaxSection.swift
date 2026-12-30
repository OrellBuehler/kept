import SwiftUI

/// The tax on what is paid out once; without a canton only the way to add it.
struct PensionTaxSection: View {
    let tax: PensionPage.LumpSumTax?
    let onEditProfile: () -> Void

    @Environment(\.formats) private var formats

    var body: some View {
        Section {
            if let tax {
                figures(PensionLogic.taxFigures(tax))
            } else {
                Text("It depends on where you live.")
                Button("Add your canton") { onEditProfile() }
            }
        } header: {
            Text("Tax when it is paid out")
        } footer: {
            if let tax { Text(PensionLogic.ratesNote(tax)) }
        }
    }

    @ViewBuilder
    private func figures(_ figures: PensionTaxFigures) -> some View {
        Text(PensionLogic.taxSentence(figures, formats: formats))
        ForEach(figures.payouts) { payout in
            if figures.payouts.count > 1 {
                Text(String(payout.year)).font(.headline)
            }
            ForEach(PensionLogic.payoutValues(payout, formats: formats)) { item in
                PensionValueRow(item: item)
            }
        }
        if let text = PensionLogic.apartSentence(figures.savedApart, formats: formats) {
            Text(text).font(.subheadline)
        }
    }
}
