import PhotosUI
import SwiftUI
import UIKit
import UniformTypeIdentifiers
import VisionKit

/// A file ready to be sent: always a PDF, because that is all the server accepts.
struct BillPickedDocument: Sendable {
    let name: String
    let data: Data
    /// What was recognised in a photo or scan.
    var text: String? = nil
}

struct BillDocumentError: Error, LocalizedError, Sendable {
    let message: String
    var errorDescription: String? { message }
}

enum BillDocumentFile {
    /// The server's limit (`MAX_DOCUMENT_BYTES`): 20 MB.
    nonisolated static let maxBytes = 20 * 1024 * 1024

    nonisolated static func isPDF(_ data: Data) -> Bool {
        data.starts(with: Array("%PDF".utf8))
    }

    /// "scan.jpg" becomes "scan.pdf".
    nonisolated static func pdfName(_ name: String) -> String {
        let base = (name as NSString).deletingPathExtension
        return (base.isEmpty ? "bill" : base) + ".pdf"
    }

    nonisolated static func tooLarge() -> BillDocumentError {
        BillDocumentError(message: "The file is larger than 20 MB.")
    }

    /// A PDF goes as it is; a photo is wrapped into a PDF. Anything else, or anything over the limit, is refused.
    @MainActor
    static func prepare(data: Data, name: String) async throws -> BillPickedDocument {
        if data.count > maxBytes { throw tooLarge() }
        if data.isEmpty { throw BillDocumentError(message: "The file is empty.") }
        if isPDF(data) { return BillPickedDocument(name: name, data: data) }
        guard let image = UIImage(data: data) else {
            throw BillDocumentError(message: "Choose a PDF file or an image.")
        }
        let pdf = await BillDocumentPDF.make(from: [image])
        if pdf.data.count > maxBytes { throw tooLarge() }
        return BillPickedDocument(name: pdfName(name), data: pdf.data, text: pdf.text)
    }
}

enum BillDocumentPDF {
    /// The longest side of a page in points; larger photos are scaled down to keep the PDF small.
    nonisolated static let maxSide: CGFloat = 2000

    /// The size of the page for an image of this size: its own size, at most `maxSide` on the long side.
    nonisolated static func pageSize(width: CGFloat, height: CGFloat) -> CGSize {
        guard width > 0, height > 0 else { return CGSize(width: 595, height: 842) }
        let scale = min(1, maxSide / max(width, height))
        return CGSize(width: max(1, (width * scale).rounded()), height: max(1, (height * scale).rounded()))
    }

    /// The image redrawn at page size and stored as JPEG, so a large photo or a PNG does not bloat the PDF.
    @MainActor
    private static func compressed(_ image: UIImage, size: CGSize) -> UIImage {
        let format = UIGraphicsImageRendererFormat()
        format.scale = 1
        // Opaque on white: the image has to cover the text drawn under it.
        format.opaque = true
        let rendered = UIGraphicsImageRenderer(size: size, format: format).image { context in
            UIColor.white.setFill()
            context.fill(CGRect(origin: .zero, size: size))
            image.draw(in: CGRect(origin: .zero, size: size))
        }
        guard let jpeg = rendered.jpegData(compressionQuality: 0.7), let decoded = UIImage(data: jpeg) else {
            return rendered
        }
        return decoded
    }

    /// One page per image, each as large as its image (scaled down), as a PDF with the recognised text under
    /// the image. `text` is nil when nothing was recognised.
    @MainActor
    static func make(from images: [UIImage]) async -> (data: Data, text: String?) {
        var pages: [(image: UIImage, rows: [[BillTextLine]])] = []
        for image in images {
            let size = pageSize(width: image.size.width, height: image.size.height)
            let page = compressed(image, size: size)
            let lines = await BillTextLayer.lines(in: page)
            pages.append((image: page, rows: BillTextLayer.rows(lines)))
        }
        let renderer = UIGraphicsPDFRenderer(bounds: CGRect(x: 0, y: 0, width: 595, height: 842))
        let finished = pages
        let data = renderer.pdfData { context in
            for page in finished {
                let bounds = CGRect(origin: .zero, size: page.image.size)
                context.beginPage(withBounds: bounds, pageInfo: [:])
                BillTextLayer.draw(page.rows, page: bounds.size, in: context.cgContext)
                page.image.draw(in: bounds)
            }
        }
        let text = finished.map { BillTextLayer.text($0.rows) }.filter { !$0.isEmpty }.joined(separator: "\n")
        return (data: data, text: text.isEmpty ? nil : text)
    }
}

/// Adds the three ways to get a document (file, photo library, camera scan) to a screen. The
/// screen only flips the three flags from its buttons and receives the result.
struct BillDocumentSources: ViewModifier {
    @Binding var showFiles: Bool
    @Binding var showPhotos: Bool
    @Binding var showScanner: Bool
    let onPicked: (BillPickedDocument) -> Void
    let onFailed: (String) -> Void

    @State private var photoItem: PhotosPickerItem?
    @State private var reading = false

    func body(content: Content) -> some View {
        content
            .disabled(reading)
            .overlay {
                if reading { BillReadingOverlay() }
            }
            .fileImporter(isPresented: $showFiles, allowedContentTypes: [.pdf, .image]) { result in
                handleFile(result)
            }
            .photosPicker(isPresented: $showPhotos, selection: $photoItem, matching: .images)
            .onChange(of: photoItem) { _, item in
                guard let item else { return }
                photoItem = nil
                Task { await loadPhoto(item) }
            }
            .fullScreenCover(isPresented: $showScanner) {
                BillScannerView(
                    onFinish: { pages in
                        showScanner = false
                        Task { await useScan(pages) }
                    },
                    onCancel: { showScanner = false }
                )
                .ignoresSafeArea()
            }
    }

    @MainActor
    private func handleFile(_ result: Result<URL, Error>) {
        switch result {
        case let .failure(error):
            onFailed(error.localizedDescription)
        case let .success(url):
            let started = url.startAccessingSecurityScopedResource()
            defer { if started { url.stopAccessingSecurityScopedResource() } }
            do {
                let data = try Data(contentsOf: url)
                Task { await use(data, name: url.lastPathComponent) }
            } catch {
                onFailed("The file could not be read.")
            }
        }
    }

    @MainActor
    private func use(_ data: Data, name: String) async {
        reading = true
        defer { reading = false }
        do {
            onPicked(try await BillDocumentFile.prepare(data: data, name: name))
        } catch let error as BillDocumentError {
            onFailed(error.message)
        } catch {
            onFailed("The file could not be read.")
        }
    }

    @MainActor
    private func useScan(_ pages: [UIImage]) async {
        reading = true
        defer { reading = false }
        let pdf = await BillDocumentPDF.make(from: pages)
        if pdf.data.count > BillDocumentFile.maxBytes {
            onFailed("The scan is larger than 20 MB.")
        } else {
            onPicked(BillPickedDocument(name: "scan.pdf", data: pdf.data, text: pdf.text))
        }
    }

    @MainActor
    private func loadPhoto(_ item: PhotosPickerItem) async {
        let data: Data?
        do {
            data = try await item.loadTransferable(type: Data.self)
        } catch {
            onFailed("The photo could not be loaded.")
            return
        }
        guard let data else {
            onFailed("The photo could not be loaded.")
            return
        }
        await use(data, name: "photo.jpg")
    }
}

private struct BillReadingOverlay: View {
    var body: some View {
        ProgressView("Reading the text\u{2026}")
            .padding()
            .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 12))
    }
}

extension View {
    func billDocumentSources(
        showFiles: Binding<Bool>,
        showPhotos: Binding<Bool>,
        showScanner: Binding<Bool>,
        onPicked: @escaping (BillPickedDocument) -> Void,
        onFailed: @escaping (String) -> Void
    ) -> some View {
        modifier(
            BillDocumentSources(
                showFiles: showFiles,
                showPhotos: showPhotos,
                showScanner: showScanner,
                onPicked: onPicked,
                onFailed: onFailed
            )
        )
    }
}

/// The three buttons that start the sources above; put them in a `Section`.
struct BillDocumentButtons: View {
    @Binding var showFiles: Bool
    @Binding var showPhotos: Bool
    @Binding var showScanner: Bool
    var disabled = false

    var body: some View {
        Button {
            showFiles = true
        } label: {
            Label("Choose a PDF or image", systemImage: "folder")
        }
        .disabled(disabled)
        Button {
            showPhotos = true
        } label: {
            Label("Choose a photo", systemImage: "photo")
        }
        .disabled(disabled)
        if VNDocumentCameraViewController.isSupported {
            Button {
                showScanner = true
            } label: {
                Label("Scan with the camera", systemImage: "camera")
            }
            .disabled(disabled)
        }
    }
}

/// The system document scanner. It hands back the scanned pages.
struct BillScannerView: UIViewControllerRepresentable {
    let onFinish: ([UIImage]) -> Void
    let onCancel: () -> Void

    func makeCoordinator() -> Coordinator {
        Coordinator(onFinish: onFinish, onCancel: onCancel)
    }

    func makeUIViewController(context: Context) -> VNDocumentCameraViewController {
        let controller = VNDocumentCameraViewController()
        controller.delegate = context.coordinator
        return controller
    }

    func updateUIViewController(_ uiViewController: VNDocumentCameraViewController, context: Context) {}

    /// The delegate is called on the main thread; the conformance says so to the compiler.
    @MainActor
    final class Coordinator: NSObject, @preconcurrency VNDocumentCameraViewControllerDelegate {
        let onFinish: ([UIImage]) -> Void
        let onCancel: () -> Void

        init(onFinish: @escaping ([UIImage]) -> Void, onCancel: @escaping () -> Void) {
            self.onFinish = onFinish
            self.onCancel = onCancel
        }

        func documentCameraViewController(
            _ controller: VNDocumentCameraViewController,
            didFinishWith scan: VNDocumentCameraScan
        ) {
            var pages: [UIImage] = []
            for index in 0 ..< scan.pageCount {
                pages.append(scan.imageOfPage(at: index))
            }
            onFinish(pages)
        }

        func documentCameraViewControllerDidCancel(_ controller: VNDocumentCameraViewController) {
            onCancel()
        }

        func documentCameraViewController(
            _ controller: VNDocumentCameraViewController,
            didFailWithError error: Error
        ) {
            onCancel()
        }
    }
}
