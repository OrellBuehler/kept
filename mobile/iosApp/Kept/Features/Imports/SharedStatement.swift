import UIKit

/// A bank statement shared into the app, waiting for the import screen.
struct SharedStatement: Sendable {
    let id = UUID()
    let file: ImportPickedFile
}

/// What a file handed over by "Share" or "Open with" is taken as.
enum SharedFileKind {
    case bill, statement, unsupported

    nonisolated static let unsupportedMessage =
        "Kept takes PDF files, images and bank statements (camt XML, MT940, CSV or Excel)."

    nonisolated static let statementExtensions: Set<String> = ["csv", "xml", "txt", "xlsx", "sta", "mt940", "940"]

    /// The content decides for a bill, the file name for a statement.
    nonisolated static func of(data: Data, name: String) -> SharedFileKind {
        if BillDocumentFile.isPDF(data) || UIImage(data: data) != nil { return .bill }
        let ext = (name as NSString).pathExtension.lowercased()
        return statementExtensions.contains(ext) ? .statement : .unsupported
    }
}
