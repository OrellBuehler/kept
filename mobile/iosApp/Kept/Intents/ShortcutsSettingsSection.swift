import AppIntents
import SwiftUI

struct ShortcutsSettingsSection: View {
    private var waiting: Int {
        WaitingPayments.shared.payments.filter { $0.paid != nil }.count
    }

    var body: some View {
        Section {
            ShortcutsLink()
            NavigationLink(value: Route.settingsApplePay) {
                LabeledContent("Apple Pay") {
                    if waiting > 0 { Text("\(waiting) waiting") }
                }
            }
        } header: {
            Text("Siri and Shortcuts")
        } footer: {
            Text("To use one with the Action button, choose it in the iPhone's Settings > Action Button > Shortcut.")
        }
    }
}
