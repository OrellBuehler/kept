import SwiftUI
import UIKit

/// A file on the device, ready for the share sheet.
struct ExportedFile: Identifiable {
    let url: URL
    var id: String { url.path }
}

/// Files the server exports (CSV, ZIP): written into a folder of the cache and handed to the share sheet.
/// Only the newest is kept.
enum Exports {
    nonisolated static var directory: URL {
        URL.cachesDirectory.appendingPathComponent("exports", isDirectory: true)
    }

    nonisolated static func clear() {
        // Nothing to remove is the usual case.
        try? FileManager.default.removeItem(at: directory)
    }

    static func download(_ path: String, query: [String: String] = [:]) async throws -> ExportedFile {
        clear()
        let file = try await SDKClient.shared.downloadToFile(path, query: query, directory: directory)
        return ExportedFile(url: file.url)
    }
}

/// The system's share sheet for a file: save it, send it or open it somewhere else.
struct ShareSheet: UIViewControllerRepresentable {
    let url: URL

    func makeUIViewController(context: Context) -> UIActivityViewController {
        UIActivityViewController(activityItems: [url], applicationActivities: nil)
    }

    func updateUIViewController(_ uiViewController: UIActivityViewController, context: Context) {}
}
