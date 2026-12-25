import SwiftUI
import UIKit

/// Offers reminders with an open bill, until they are switched on or turned down.
struct BillReminderOffer: View {
    private enum Step {
        case hidden, offered, on, denied
    }

    @State private var step: Step = SDKClient.shared.reminderOfferDue ? .offered : .hidden

    var body: some View {
        switch step {
        case .hidden:
            EmptyView()
        case .offered:
            Section {
                offer
            }
        case .on:
            Section {
                Label("Reminders are on. You can change them in the settings.", systemImage: "bell")
                    .font(.footnote)
            }
        case .denied:
            Section {
                Text("Notifications are switched off for Kept in the system settings.")
                    .font(.footnote)
                    .foregroundStyle(KeptColor.warning)
                Button("Open system settings") {
                    if let url = URL(string: UIApplication.openNotificationSettingsURLString) {
                        UIApplication.shared.open(url)
                    }
                }
            }
        }
    }

    private var offer: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("Get reminded before bills are due?").fontWeight(.medium)
            Text("Kept notifies you a few days before the due date, on the day itself, and when a bill is overdue.")
                .font(.footnote)
                .foregroundStyle(.secondary)
            HStack(spacing: 12) {
                Button("Turn on") { Task { await accept() } }
                    .buttonStyle(.borderedProminent)
                Button("Not now") {
                    SDKClient.shared.turnDownReminderOffer()
                    step = .hidden
                }
                .buttonStyle(.bordered)
            }
            .controlSize(.small)
        }
        .padding(.vertical, 4)
    }

    private func accept() async {
        var preferences = SDKClient.shared.reminderPreferences
        preferences.enabled = true
        SDKClient.shared.reminderPreferences = preferences
        let allowed = await ReminderScheduler.authorized(request: true)
        step = allowed ? .on : .denied
        await ReminderScheduler.sync()
    }
}
