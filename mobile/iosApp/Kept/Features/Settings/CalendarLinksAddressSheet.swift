import SwiftUI
import UIKit
import UniformTypeIdentifiers

/// A new calendar address, held only as long as its sheet is open.
struct CalendarLinksAddress: Identifiable {
    let id = UUID()
    let url: String
    let localOnly: Bool
}

/// Shows a new calendar address the one time it can be seen.
struct CalendarLinksAddressSheet: View {
    let address: CalendarLinksAddress

    @State private var copied = false
    @Environment(\.dismiss) private var dismiss

    init(address: CalendarLinksAddress) {
        self.address = address
    }

    private var webcal: URL? {
        CalendarLinksLogic.webcalAddress(address.url).flatMap { URL(string: $0) }
    }

    var body: some View {
        NavigationStack {
            List {
                addressSection
                actionsSection
                notesSection
            }
            .navigationTitle("Your calendar address")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }
                }
            }
        }
        // A swipe would lose the address for good.
        .interactiveDismissDisabled()
    }

    private var addressSection: some View {
        Section {
            Text(address.url)
                .font(.footnote.monospaced())
                .textSelection(.enabled)
                .privacySensitive()
        } footer: {
            Text("You will not see this address again. Anyone who has it can read your due dates.")
        }
    }

    private var actionsSection: some View {
        Section {
            if let webcal {
                Button {
                    UIApplication.shared.open(webcal)
                } label: {
                    Label("Add to Calendar", systemImage: "calendar.badge.plus")
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(.borderedProminent)
                .controlSize(.large)
                .listRowBackground(Color.clear)
                .listRowInsets(EdgeInsets())
            }
            Button {
                copy()
            } label: {
                Label(copied ? "Address copied" : "Copy address", systemImage: copied ? "checkmark" : "doc.on.doc")
            }
            ShareLink(item: address.url) {
                Label("Share", systemImage: "square.and.arrow.up")
            }
        }
    }

    @ViewBuilder
    private var notesSection: some View {
        let insecure = CalendarLinksLogic.insecure(address.url)
        if address.localOnly || insecure {
            Section {
                if address.localOnly {
                    Text("Only devices in the same network can load this address.")
                }
                if insecure {
                    Text("Some calendar apps only accept addresses that start with https.")
                }
            }
            .font(.footnote)
        }
    }

    /// Stays on this device and leaves the clipboard after ten minutes.
    private func copy() {
        UIPasteboard.general.setItems(
            [[UTType.utf8PlainText.identifier: address.url]],
            options: [.localOnly: true, .expirationDate: Date().addingTimeInterval(600)]
        )
        copied = true
    }
}
