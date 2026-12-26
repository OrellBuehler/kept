import Foundation

/// What `addReceipt` answers.
struct TransactionReceiptAnswer: Decodable, Sendable {
    let receiptIds: [String]?
}

/// The rules and texts of receipts.
enum TransactionReceiptLogic {
    static let maxPerPayment = 10

    static let tooMany = "A payment can have at most \(maxPerPayment) files."
    static let full = "This payment has \(maxPerPayment) files, the most it can have. Remove one to add another."

    /// A name that is safe in the temporary directory, with the ending Quick Look reads the type from.
    static func previewName(_ fileName: String, mimeType: String) -> String {
        let base = (fileName as NSString).deletingPathExtension
        let cleaned = String(base.map { $0.isLetter || $0.isNumber || $0 == "-" || $0 == "_" ? $0 : "_" }.prefix(60))
        let ending: String
        switch mimeType {
        case "application/pdf": ending = "pdf"
        case "image/jpeg": ending = "jpg"
        case "image/png": ending = "png"
        case "image/webp": ending = "webp"
        default: ending = (fileName as NSString).pathExtension.filter { $0.isLetter || $0.isNumber }
        }
        return (cleaned.isEmpty ? "receipt" : cleaned) + (ending.isEmpty ? "" : "." + ending)
    }

    static func icon(_ mimeType: String) -> String {
        return mimeType.hasPrefix("image/") ? "photo" : "doc.text"
    }

    static func countLabel(_ count: Int) -> String {
        return AccountsLogic.plural(count, "receipt")
    }
}
