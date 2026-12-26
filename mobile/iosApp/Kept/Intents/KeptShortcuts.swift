import AppIntents

/// What Siri, Spotlight, the Shortcuts app and the Action button offer without any setup.
struct KeptShortcuts: AppShortcutsProvider {
    static var appShortcuts: [AppShortcut] {
        AppShortcut(
            intent: AddPaymentIntent(),
            phrases: [
                "Add a payment in \(.applicationName)",
                "Add a payment to \(.applicationName)",
                "Record a payment in \(.applicationName)",
            ],
            shortTitle: "Add a payment",
            systemImageName: "plus.circle"
        )
        AppShortcut(
            intent: ScanBillIntent(),
            phrases: [
                "Scan a bill with \(.applicationName)",
                "Scan a bill in \(.applicationName)",
                "Add a bill to \(.applicationName)",
            ],
            shortTitle: "Scan a bill",
            systemImageName: "doc.viewfinder"
        )
        AppShortcut(
            intent: WhatIsDueIntent(),
            phrases: [
                "What is due in \(.applicationName)",
                "Which bills are due in \(.applicationName)",
                "Check my bills in \(.applicationName)",
            ],
            shortTitle: "What is due?",
            systemImageName: "calendar.badge.clock"
        )
    }
}
