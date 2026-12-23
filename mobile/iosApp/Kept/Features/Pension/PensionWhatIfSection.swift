import SwiftUI

/// "What if": what can be tried out. Nothing of it is stored.
struct PensionWhatIfSection: View {
    let page: PensionPage
    /// The certificates the estimate is computed from.
    let current: [PensionPage.Certificate]
    @Binding var picked: PensionPick

    @Environment(\.formats) private var formats

    private var choice: PensionChoice {
        PensionLogic.choice(picked, ages: page.ages, scenario: page.scenario)
    }

    var body: some View {
        Section {
            agePicker
            lumpPicker
            buyInField
            notes
        } header: {
            header
        }
    }

    private var header: some View {
        HStack {
            Text("What if")
            Spacer()
            if PensionLogic.isChanged(choice) {
                Button("Reset") { picked = PensionLogic.resetPick }
                    .buttonStyle(.borderless)
                    .textCase(nil)
            }
        }
    }

    @ViewBuilder
    private var agePicker: some View {
        if page.ages.count > 1 {
            Picker("Retirement age", selection: age) {
                ForEach(page.ages, id: \.self) { value in
                    Text(String(value)).tag(value)
                }
            }
        }
    }

    @ViewBuilder
    private var lumpPicker: some View {
        if current.contains(where: { $0.yearlyPension != nil }) {
            Picker("Take as a lump sum", selection: lump) {
                ForEach(PensionLogic.lumpOptions(choice.lumpBps), id: \.self) { value in
                    Text(PensionLogic.lumpLabel(value)).tag(value)
                }
            }
            if choice.lumpBps > 0 {
                Text("A quarter is always possible for the mandatory part; more depends on your fund, which may want to know years ahead.")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
        }
    }

    @ViewBuilder
    private var buyInField: some View {
        if let limit = page.scenario.maxBuyIn {
            let typed = PensionLogic.buyIn(choice.buyIn, limit: limit)
            VStack(alignment: .leading, spacing: 4) {
                Text("One-off buy-in now").accessibilityHidden(true)
                AmountField("One-off buy-in now", text: buyInText, currency: PensionLogic.currency, prompt: "0")
                FieldError(typed.error)
                Text(PensionLogic.buyInHint(limit, capped: typed.capped, formats: formats))
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
        }
    }

    @ViewBuilder
    private var notes: some View {
        let ahead = PensionLogic.earlierAgeAhead(birthMonth: page.profile.birthMonth, today: page.today)
        if let note = PensionLogic.earlyNote(ages: page.ages, certificates: current, ahead: ahead) {
            Text(note).font(.subheadline).foregroundStyle(.secondary)
        }
        ForEach(PensionLogic.warningTexts(page.projection?.warnings ?? []), id: \.self) { text in
            Text(text).font(.subheadline)
        }
    }

    private var age: Binding<Int> {
        Binding(
            get: { choice.age },
            set: { picked.age = $0 }
        )
    }

    private var lump: Binding<Int> {
        Binding(
            get: { choice.lumpBps },
            set: { picked.lumpBps = $0 }
        )
    }

    private var buyInText: Binding<String> {
        Binding(
            get: { choice.buyIn },
            set: { picked.buyIn = $0 }
        )
    }
}
