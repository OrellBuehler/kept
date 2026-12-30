import SwiftUI

/// What the connected server said about its version when it was last asked.
@MainActor
@Observable
final class ServerVersion {
    private(set) var details: ServerDetails?
    private(set) var problem: String?

    func load() async {
        do {
            details = try await SDKClient.shared.serverDetails()
            problem = nil
        } catch let error as KeptError {
            details = nil
            problem = error.message
        } catch {
            // Cancelled (the view went away, or a newer refresh replaced this one): keep what is there.
        }
    }
}

/// The versions of the app and of the server, and which of the two to update.
struct VersionSection: View {
    let server: ServerVersion

    var body: some View {
        Section("Versions") {
            LabeledContent("App", value: SDKClient.shared.appVersion)
            LabeledContent("Server", value: serverVersion)
            if let note {
                Text(note)
                    .font(.footnote)
                    .foregroundStyle(KeptColor.warning)
            }
        }
    }

    private var serverVersion: String {
        guard let details = server.details else { return server.problem == nil ? "Checking…" : "Unknown" }
        return details.version.isEmpty ? "Unknown" : details.version
    }

    private var note: String? {
        guard let details = server.details else { return server.problem }
        switch details.outdated {
        case .app?:
            return "The app is outdated. Update it to \(details.version) to get everything your server offers."
        case .server?:
            return "Your server is outdated. Update Kept on the server to \(SDKClient.shared.appVersion) to use everything in this app."
        case nil:
            return nil
        }
    }
}
