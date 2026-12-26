import SwiftUI

/// What the goal form edits: a new goal (`goal` nil) or an existing one.
struct GoalsEditor: Identifiable {
    let id = UUID()
    let goal: GoalsPage.Goal?
    let accounts: [GoalsPage.Account]
}

/// Amounts to reach with the balance of an account.
struct GoalsView: View {
    @State private var store = PageStore<GoalsPage>(path: "goals")
    @State private var editor: GoalsEditor?
    @Environment(Router.self) private var router

    var body: some View {
        PageView("Savings goals", store: store) { page in
            content(page)
        }
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                // The empty state has its own button.
                if let page = store.state.value, !page.goals.isEmpty, !page.accounts.isEmpty {
                    Button {
                        add(page)
                    } label: {
                        Image(systemName: "plus")
                    }
                    .accessibilityLabel("Add goal")
                }
            }
        }
        .sheet(item: $editor) { item in
            GoalsFormSheet(store: store, editor: item)
        }
    }

    @ViewBuilder
    private func content(_ page: GoalsPage) -> some View {
        List {
            if page.goals.isEmpty {
                emptyState(page)
            } else {
                if page.accounts.isEmpty {
                    Section {
                        Text("No account can take a new goal.").foregroundStyle(.secondary)
                        Button("Go to accounts") { router.follow(webPath: "/accounts") }
                    }
                }
                goalsSection(page)
            }
        }
    }

    private func goalsSection(_ page: GoalsPage) -> some View {
        Section {
            ForEach(page.goals) { goal in
                Button {
                    edit(goal, page: page)
                } label: {
                    GoalsRow(goal: goal)
                }
                .buttonStyle(.plain)
                .accessibilityHint("Edits the goal")
            }
        } footer: {
            if GoalsLogic.sharesAccount(page.goals) {
                Text("Goals on the same account share its balance, the earliest date first.")
            }
        }
    }

    private func emptyState(_ page: GoalsPage) -> some View {
        let canAdd = !page.accounts.isEmpty
        let description: String = canAdd
            ? "Set an amount to reach on one of your accounts and see how far you are."
            : "A goal needs an account that holds money, such as a savings account. Add one first."
        return Section {
            ContentUnavailableView {
                Label("No savings goals yet", systemImage: "target")
            } description: {
                Text(description)
            } actions: {
                if canAdd {
                    Button("Add goal") { add(page) }
                        .buttonStyle(.borderedProminent)
                } else {
                    Button("Go to accounts") { router.follow(webPath: "/accounts") }
                        .buttonStyle(.bordered)
                }
            }
            .listRowBackground(Color.clear)
        }
    }

    private func add(_ page: GoalsPage) {
        store.formErrors = [:]
        editor = GoalsEditor(goal: nil, accounts: page.accounts)
    }

    private func edit(_ goal: GoalsPage.Goal, page: GoalsPage) {
        store.formErrors = [:]
        editor = GoalsEditor(goal: goal, accounts: page.accounts)
    }
}

/// A goal: how far it is and what is left.
private struct GoalsRow: View {
    let goal: GoalsPage.Goal

    @Environment(\.formats) private var formats

    private var reached: Bool { goal.status == "reached" }

    private var savedText: String {
        formats.money(goal.saved, goal.currency) + " of " + formats.money(goal.target, goal.currency)
    }

    private var fraction: Double {
        min(max(Double(goal.percent) / 100, 0), 1)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            VStack(alignment: .leading, spacing: 2) {
                Text(goal.name)
                    .font(.body.weight(.medium))
                    .foregroundStyle(reached ? Color.secondary : Color.primary)
                Text(GoalsLogic.accountName(goal))
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            ProgressView(value: fraction)
                .opacity(reached ? 0.6 : 1)
                .accessibilityLabel(goal.name + ": saved so far")
            HStack(alignment: .firstTextBaseline) {
                Text(savedText).monospacedDigit()
                Spacer(minLength: 8)
                Text("\(goal.percent)%").monospacedDigit().foregroundStyle(.secondary)
            }
            .font(.subheadline)
            leftLine
        }
        .padding(.vertical, 2)
        .frame(maxWidth: .infinity, alignment: .leading)
        .contentShape(Rectangle())
    }

    @ViewBuilder
    private var leftLine: some View {
        let left = GoalsLogic.left(goal)
        let text: String = GoalsLogic.sentence(
            left,
            money: { formats.money($0, goal.currency) },
            date: { formats.date($0) },
            month: { formats.month($0) }
        )
        switch left {
        case .reached:
            Label(text, systemImage: "checkmark")
                .font(.subheadline)
                .foregroundStyle(.secondary)
        case .overdue:
            Label(text, systemImage: "exclamationmark.triangle")
                .font(.subheadline)
                .foregroundStyle(KeptColor.warning)
        case .monthly, .toGo:
            Text(text).font(.subheadline.weight(.medium))
        }
    }
}
