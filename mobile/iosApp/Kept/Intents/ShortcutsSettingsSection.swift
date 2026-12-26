import AppIntents
import SwiftUI

struct ShortcutsSettingsSection: View {
    @State private var waiting = 0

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
        .task { waiting = await SDKClient.shared.waitingCardPayments().count }
    }
}
