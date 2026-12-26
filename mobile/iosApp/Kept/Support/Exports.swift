import SwiftUI
import UIKit

/// A file on the device, ready for the share sheet.
struct ExportedFile: Identifiable {
    let url: URL
    var id: String { url.path }
}

/// Files the server exports (CSV, ZIP, payment files): written into a folder of the cache and handed to the share sheet.
/// Only the newest is kept.
enum Exports {
    nonisolated static var directory: URL {
        URL.cachesDirectory.appendingPathComponent("exports", isDirectory: true)
    }

    nonisolated static func clear() {
        // Nothing to remove is the usual case.
        try? FileManager.default.removeItem(at: directory)
    }

    /// Writes a file that is in memory already. `name` is a plain file name.
    static func write(_ data: Data, named name: String) throws -> ExportedFile {
        clear()
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        let url = directory.appendingPathComponent(name, isDirectory: false)
        try data.write(to: url, options: .atomic)
        return ExportedFile(url: url)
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
