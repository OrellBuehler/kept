import SwiftUI

/// What the user should do something about; nothing at all when there is nothing.
struct DashboardAttentionSection: View {
    let items: [DashboardAttention]
    let store: PageStore<DashboardPage>

    @State private var expanded = false
    @Environment(Router.self) private var router
    @Environment(\.formats) private var formats

    var body: some View {
        if !items.isEmpty {
            let shown = DashboardLogic.attentionShown(items.count, expanded: expanded)
            Section("Needs attention") {
                ForEach(Array(items.prefix(shown))) { item in
                    row(item)
                }
                if items.count > DashboardLogic.attentionLimit + 1 {
                    Button(expanded ? "Show less" : "Show \(items.count - shown) more") {
                        expanded.toggle()
                    }
                }
            }
        }
    }

    @ViewBuilder
    private func row(_ item: DashboardAttention) -> some View {
        switch item.kind {
        case .stale: staleRow(item)
        default: linkRow(item)
        }
    }

    private func sentence(_ kind: DashboardAttention.Kind) -> String {
        DashboardLogic.text(kind) { formats.date($0) }
    }

    private func linkRow(_ item: DashboardAttention) -> some View {
        Button {
            open(item.target)
        } label: {
            HStack(spacing: 12) {
                icon(item.kind)
                VStack(alignment: .leading, spacing: 2) {
                    Text(sentence(item.kind)).font(.subheadline)
                    below(item)
                }
                Spacer(minLength: 8)
                Image(systemName: "chevron.right").font(.footnote).foregroundStyle(.tertiary)
            }
        }
        .tint(.primary)
    }

    @ViewBuilder
    private func below(_ item: DashboardAttention) -> some View {
        ForEach(item.amounts) { money in
            AmountText(money.amount, money.currency, tone: .negative).font(.subheadline.weight(.semibold))
        }
        if let word = DashboardLogic.actionWord(item.kind) {
            Text(word).font(.subheadline.weight(.semibold)).foregroundStyle(Color.accentColor)
        }
    }

    private func staleRow(_ item: DashboardAttention) -> some View {
        HStack(alignment: .top, spacing: 12) {
            icon(item.kind)
            VStack(alignment: .leading, spacing: 6) {
                Text(sentence(item.kind)).font(.subheadline)
                HStack(spacing: 16) {
                    Button(item.target == .importFiles ? "Import statement" : "Enter balance") { open(item.target) }
                    if let account = item.checkable {
                        Button("No new payments") {
                            Task { await markChecked(account, item: item) }
                        }
                        .disabled(store.busy)
                    }
                }
                .font(.subheadline)
                .buttonStyle(.borderless)
            }
        }
    }

    private func icon(_ kind: DashboardAttention.Kind) -> some View {
        let name: String
        let color: Color
        switch kind {
        case .lowBalance, .overdue:
            name = "exclamationmark.triangle"
            color = KeptColor.negative
        case .cancel:
            name = "calendar.badge.exclamationmark"
            color = KeptColor.warning
        case .transfers:
            name = "arrow.left.arrow.right"
            color = KeptColor.warning
        case .matches:
            name = "link"
            color = KeptColor.warning
        case .unlinked:
            name = "qrcode"
            color = KeptColor.warning
        case .stale:
            name = "clock"
            color = KeptColor.warning
        case .empty:
            name = "square.and.arrow.up"
            color = Color.secondary
        }
        return Image(systemName: name).foregroundStyle(color).frame(width: 24)
    }

    private func open(_ target: DashboardAttention.Target) {
        switch target {
        case .forecast: router.push(.forecast)
        case .bills: router.tab = .bills
        case .importFiles: router.push(.importFiles)
        case .recurring: router.push(.recurring)
        case let .account(id): router.push(.account(id))
        }
    }

    private func markChecked(_ accountId: String, item: DashboardAttention) async {
        var form = FormFields()
        form.set("accountId", accountId)
        let result = await store.submit("markChecked", form: form, showRefusal: true)
        guard result != nil, case let .stale(name, _) = item.kind else { return }
        store.message = "\(name) marked as up to date"
    }
}
