import SwiftUI

/// How to set up the automation that logs Apple Pay payments, and the payments that are not on the server yet.
struct ApplePayView: View {
    @Environment(\.openURL) private var openURL

    var body: some View {
        List {
            WaitingPaymentsSection(cardsOnly: true)
            Section {
                ForEach(Array(Self.steps.enumerated()), id: \.offset) { index, step in
                    Label {
                        Text(step)
                    } icon: {
                        Text("\(index + 1)").monospacedDigit().foregroundStyle(.secondary)
                    }
                }
                Button("Open Shortcuts") {
                    if let url = URL(string: "shortcuts://") { openURL(url) }
                }
            } header: {
                Text("Log payments by themselves")
            } footer: {
                Text(Self.footer)
            }
        }
        .navigationTitle("Apple Pay")
        .navigationBarTitleDisplayMode(.inline)
        .refreshable { await SDKClient.shared.sendPayments() }
    }

    private static let steps = [
        "In the Shortcuts app open Automation, tap + and choose Wallet. On iOS 18 it is called Transaction.",
        "Choose the cards that belong to one account and Run Immediately. Add another automation for another account.",
        "Create a new shortcut for it and add the Kept action \u{201C}Log an Apple Pay payment\u{201D}.",
        "Tap Amount, choose Shortcut Input, tap it again and choose Amount. Do the same with Merchant, then choose the account.",
    ]

    private static let footer = "For payments you make with the iPhone in a shop. If your server is out of reach, the payment waits "
        + "on this iPhone, encrypted, and is sent later. A declined payment can be logged too: delete it in Kept. "
        + "The import of your statement recognises logged payments."
}
