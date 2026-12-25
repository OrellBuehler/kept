import SwiftUI

/// Hands the bill's PDF to the share sheet, where the banking app reads the payment slip itself.
struct BillSharePDFButton: View {
    let billId: String
    let onError: (String) -> Void

    @State private var exported: ExportedFile?
    @State private var busy = false

    var body: some View {
        Button {
            Task { await share() }
        } label: {
            HStack {
                Label("Share the PDF with your banking app", systemImage: "square.and.arrow.up")
                Spacer()
                if busy { ProgressView() }
            }
        }
        .disabled(busy)
        .sheet(item: $exported) { file in
            ShareSheet(url: file.url)
        }
    }

    private func share() async {
        if busy { return }
        busy = true
        defer { busy = false }
        do {
            let file = try await Exports.download("bills/\(billId)/document")
            exported = ExportedFile(url: try Self.withPDFName(file.url))
        } catch let error as KeptError {
            onError(error.message)
        } catch is CancellationError {
            // The screen went away; nothing to show.
        } catch {
            onError("The PDF could not be saved on this device.")
        }
    }

    /// Banking apps only offer to read a file whose name says it is a PDF.
    nonisolated static func pdfName(_ name: String) -> String {
        name.lowercased().hasSuffix(".pdf") ? name : name + ".pdf"
    }

    private static func withPDFName(_ url: URL) throws -> URL {
        let name = pdfName(url.lastPathComponent)
        if name == url.lastPathComponent { return url }
        let renamed = url.deletingLastPathComponent().appendingPathComponent(name)
        try FileManager.default.moveItem(at: url, to: renamed)
        return renamed
    }
}
