import SwiftUI

struct ForecastEmptySection: View {
    @Environment(Router.self) private var router

    var body: some View {
        Section {
            ContentUnavailableView {
                Label("No accounts to forecast", systemImage: "chart.line.uptrend.xyaxis")
            } description: {
                Text("The forecast shows whether your money lasts until your next bills are paid. Add an account first.")
            } actions: {
                Button("Go to accounts") { router.tab = .accounts }
                    .buttonStyle(.borderedProminent)
            }
        }
    }
}

/// The answer first: whether the money lasts, when it runs short, and what is not counted.
struct ForecastAnswerSection: View {
    let page: ForecastPage
    let onChoosePayer: (ForecastPage.Account) -> Void

    @Environment(Router.self) private var router
    @Environment(\.formats) private var formats

    var body: some View {
        let answer: ForecastAnswer = ForecastLogic.answer(page)
        Section {
            summary(answer)
            ForEach(answer.uncounted) { row in
                uncountedRow(row)
            }
            notes(answer)
        }
    }

    private func day(_ iso: String) -> String {
        formats.date(iso)
    }

    private func money(_ amount: Int64, _ currency: String) -> String {
        formats.money(amount, currency)
    }

    private func summary(_ answer: ForecastAnswer) -> some View {
        let title: String = ForecastLogic.headline(answer, days: page.days) { day($0) }
        let until: String = "Expected balances until " + day(page.forecast.to) + "."
        return HStack(alignment: .top, spacing: 12) {
            icon(answer.tone)
            VStack(alignment: .leading, spacing: 4) {
                Text(title).font(.title3.weight(.semibold))
                Text(until).font(.subheadline).foregroundStyle(.secondary)
                riskLines(answer)
                calm(answer)
            }
        }
        .padding(.vertical, 4)
    }

    private func riskLines(_ answer: ForecastAnswer) -> some View {
        ForEach(Array(answer.risks.enumerated()), id: \.element.id) { index, risk in
            Text(line(risk, first: index == 0)).font(.subheadline).foregroundStyle(.secondary)
        }
    }

    private func line(_ risk: ForecastRisk, first: Bool) -> String {
        ForecastLogic.riskLine(risk, first: first, date: { day($0) }, money: { money($0, $1) })
    }

    @ViewBuilder
    private func calm(_ answer: ForecastAnswer) -> some View {
        if answer.risks.isEmpty && answer.tone != .incomplete {
            let text: String = answer.tone == .unknown
                ? "Import a statement or enter a balance on an account to see whether money runs short."
                : "No account goes below zero or below your limit."
            Text(text).font(.subheadline).foregroundStyle(.secondary)
        }
    }

    private func icon(_ tone: ForecastAnswer.Tone) -> some View {
        let name: String
        let color: Color
        switch tone {
        case .danger:
            name = "exclamationmark.triangle"
            color = KeptColor.negative
        case .warn:
            name = "exclamationmark.triangle"
            color = KeptColor.warning
        case .ok:
            name = "checkmark.circle"
            color = KeptColor.positive
        case .unknown, .incomplete:
            name = "info.circle"
            color = Color.secondary
        }
        return Image(systemName: name).font(.title3).foregroundStyle(color)
    }

    private func uncountedRow(_ row: ForecastUncounted) -> some View {
        let text: String = ForecastLogic.uncountedText(row) { money($0, $1) }
        return VStack(alignment: .leading, spacing: 6) {
            Text(text).font(.subheadline)
            payerButton(row)
        }
    }

    @ViewBuilder
    private func payerButton(_ row: ForecastUncounted) -> some View {
        if row.payers.isEmpty {
            Button("Add an account") { router.tab = .accounts }.buttonStyle(.borderless)
        } else if row.payers.count == 1, let only = row.payers.first {
            Button("Choose paying account") { onChoosePayer(only) }.buttonStyle(.borderless)
        } else {
            Menu("Choose paying account") {
                ForEach(row.payers) { account in
                    Button(account.name) { onChoosePayer(account) }
                }
            }
        }
    }

    @ViewBuilder
    private func notes(_ answer: ForecastAnswer) -> some View {
        if let text = ForecastLogic.suggestedText(answer.suggested) {
            let action: String = answer.suggested == 1 ? "Check it" : "Check them"
            NavigationLink(value: Route.recurring) {
                noteText(text, action)
            }
        }
        if answer.unprojected > 0 {
            Button {
                router.tab = .bills
            } label: {
                noteText(ForecastLogic.unprojectedText(answer.unprojected), "Check bills")
            }
            .tint(.primary)
        }
        uncheckedRow(answer.withoutBalance)
    }

    @ViewBuilder
    private func uncheckedRow(_ accounts: [ForecastPage.Account]) -> some View {
        if accounts.count == 1, let only = accounts.first {
            NavigationLink(value: Route.account(only.accountId)) {
                noteText("\(only.name) is not checked: no payments or recorded balance yet.", "Open account")
            }
        } else if accounts.count > 1 {
            Button {
                router.tab = .accounts
            } label: {
                noteText("\(accounts.count) accounts are not checked: no payments or recorded balance yet.", "Open accounts")
            }
            .tint(.primary)
        }
    }

    private func noteText(_ text: String, _ action: String) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(text).font(.subheadline)
            Text(action).font(.subheadline.weight(.semibold)).foregroundStyle(Color.accentColor)
        }
    }
}
