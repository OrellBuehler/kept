import Foundation

/// A file shared into the app, ready for the new-bill screen.
struct SharedBill: Sendable {
    let id = UUID()
    let document: BillPickedDocument
}

/// Reads what "Share" or "Open with" handed the app, and removes the copies the system made for it.
enum SharedBillFile {
    /// The file's content; refuses one over the size limit before reading it. Blocks: call it off the main actor.
    nonisolated static func read(_ url: URL) throws -> Data {
        let scoped = url.startAccessingSecurityScopedResource()
        defer { if scoped { url.stopAccessingSecurityScopedResource() } }
        var coordinationError: NSError?
        var result: Result<Data, Error> = .failure(BillDocumentError(message: "The file could not be read."))
        // Coordinated, so a file a cloud folder has not downloaded yet is fetched first.
        NSFileCoordinator().coordinate(readingItemAt: url, options: [], error: &coordinationError) { readable in
            result = Result {
                let size = try readable.resourceValues(forKeys: [.fileSizeKey]).fileSize ?? 0
                if size > BillDocumentFile.maxBytes { throw BillDocumentFile.tooLarge() }
                return try Data(contentsOf: readable)
            }
        }
        if let coordinationError { throw coordinationError }
        return try result.get()
    }

    /// Whether the system put this file into the app's inbox: a copy that is ours to delete. A file opened in
    /// place belongs to the user and is never touched.
    nonisolated static func isInboxCopy(_ url: URL, documents: URL, temporary: URL) -> Bool {
        let folder = plainPath(url.deletingLastPathComponent())
        if folder == plainPath(documents) + "/Inbox" { return true }
        return folder.hasPrefix(plainPath(temporary) + "/") && folder.hasSuffix("-Inbox")
    }

    nonisolated static func discard(_ urls: [URL]) {
        for url in urls
        where isInboxCopy(url, documents: URL.documentsDirectory, temporary: URL.temporaryDirectory) {
            // A copy that cannot be removed now stays until the system clears the folder.
            try? FileManager.default.removeItem(at: url)
        }
    }

    /// The same folder can be named with and without "/private".
    private nonisolated static func plainPath(_ url: URL) -> String {
        let path = url.standardizedFileURL.path
        return path.hasPrefix("/private/") ? String(path.dropFirst("/private".count)) : path
    }
}
