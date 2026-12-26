import AppIntents
import SwiftUI

struct ShortcutsSettingsSection: View {
    var body: some View {
        Section {
            ShortcutsLink()
        } header: {
            Text("Siri and Shortcuts")
        } footer: {
            Text("To use one with the Action button, choose it in the iPhone's Settings > Action Button > Shortcut.")
        }
    }
}
