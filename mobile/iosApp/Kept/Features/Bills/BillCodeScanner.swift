import AVFoundation
import SwiftUI
import UIKit
import Vision
import VisionKit

/// `POST endpoints/bills/read-code`: the draft of a bill from the text of its QR code.
struct BillCodeResult: Decodable, Sendable {
    let draft: BillDraft
    var extraction: BillExtraction?
}

enum BillCode {
    /// A Swiss QR-bill code starts with "SPC".
    nonisolated static func isSwissQRBill(_ payload: String) -> Bool {
        payload.trimmingCharacters(in: .whitespacesAndNewlines).hasPrefix("SPC")
    }

    /// An older server has no such endpoint and answers 404.
    nonisolated static func message(for error: KeptError) -> String {
        error.kind == .notFound ? "Update your Kept server to scan codes." : error.message
    }
}

/// Where a scan stands. The new bill screen owns it, so it survives the form being rebuilt.
struct BillCodeScan {
    var presented = false
    var startedAtOnce = false
    var reading = false
    var error: String?
    var result: BillCodeResult?
    /// Goes up with every result.
    var readings = 0
}

/// Presents the scanner and has the server read what it found.
struct BillCodeScanning: ViewModifier {
    @Binding var scan: BillCodeScan
    let startAtOnce: Bool

    func body(content: Content) -> some View {
        content
            .task { startIfAsked() }
            .fullScreenCover(isPresented: $scan.presented) {
                BillCodeScannerScreen(
                    onCode: { text in
                        scan.presented = false
                        Task { await read(text) }
                    },
                    onCancel: { scan.presented = false }
                )
            }
    }

    private func startIfAsked() {
        guard startAtOnce, !scan.startedAtOnce else { return }
        scan.startedAtOnce = true
        if DataScannerViewController.isSupported {
            scan.presented = true
        } else {
            scan.error = "This device cannot scan codes. Upload the bill instead."
        }
    }

    private func read(_ text: String) async {
        scan.reading = true
        scan.error = nil
        defer { scan.reading = false }
        do {
            let body = try JSONEncoder().encode(["text": text])
            let result: BillCodeResult = try await SDKClient.shared.endpoint("bills/read-code", jsonBody: body)
            scan.result = result
            scan.readings += 1
        } catch let error as KeptError {
            scan.error = BillCode.message(for: error)
        } catch {
            scan.error = "The code could not be read."
        }
    }
}

/// The button of the start screen, with what became of the last scan.
struct BillCodeScanSection: View {
    @Binding var scan: BillCodeScan
    let disabled: Bool

    var body: some View {
        if DataScannerViewController.isSupported || scan.error != nil {
            Section {
                if DataScannerViewController.isSupported {
                    Button {
                        scan.error = nil
                        scan.presented = true
                    } label: {
                        Label("Scan the QR code", systemImage: "qrcode.viewfinder")
                            .fontWeight(.semibold)
                    }
                    .disabled(disabled || scan.reading)
                }
                if scan.reading {
                    HStack(spacing: 8) {
                        ProgressView()
                        Text("Reading the code\u{2026}").foregroundStyle(.secondary)
                    }
                }
                if let error = scan.error {
                    Text(error).font(.footnote).foregroundStyle(KeptColor.negative)
                }
            }
        }
    }
}

private struct BillCodeScannerScreen: View {
    let onCode: (String) -> Void
    let onCancel: () -> Void

    private enum Camera {
        case checking, ready, denied, unavailable
    }

    @State private var camera = Camera.checking
    @State private var otherCode = false

    var body: some View {
        NavigationStack {
            content
                .navigationTitle("Scan the QR code")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button("Cancel") { onCancel() }
                    }
                }
        }
        .task { await prepare() }
    }

    @ViewBuilder
    private var content: some View {
        switch camera {
        case .checking:
            ProgressView()
        case .ready:
            scanner
        case .denied:
            ContentUnavailableView {
                Label("No camera access", systemImage: "camera")
            } description: {
                Text("Allow Kept to use the camera in the Settings app to scan codes.")
            } actions: {
                Button("Open Settings") { openSettings() }
            }
        case .unavailable:
            ContentUnavailableView(
                "The scanner is not available",
                systemImage: "camera",
                description: Text("Upload the bill instead.")
            )
        }
    }

    private var scanner: some View {
        VStack(spacing: 0) {
            BillCodeCamera(
                onCode: onCode,
                onOtherCode: { otherCode = true },
                onUnavailable: { camera = .unavailable }
            )
            help
        }
    }

    private var help: some View {
        VStack(spacing: 4) {
            Text("Point the camera at the QR code in the payment part.")
            if otherCode {
                Text("This is not a Swiss QR-bill").foregroundStyle(KeptColor.warning)
            }
        }
        .font(.footnote)
        .multilineTextAlignment(.center)
        .padding(12)
        .frame(maxWidth: .infinity)
    }

    /// `isAvailable` is false until the camera is allowed, so that is asked first.
    private func prepare() async {
        if AVCaptureDevice.authorizationStatus(for: .video) == .notDetermined {
            _ = await AVCaptureDevice.requestAccess(for: .video)
        }
        guard AVCaptureDevice.authorizationStatus(for: .video) == .authorized else {
            camera = .denied
            return
        }
        camera = DataScannerViewController.isSupported && DataScannerViewController.isAvailable ? .ready : .unavailable
    }

    private func openSettings() {
        if let url = URL(string: UIApplication.openSettingsURLString) {
            UIApplication.shared.open(url)
        }
    }
}

/// The system's live scanner, reading QR codes until the first one of a Swiss QR-bill.
private struct BillCodeCamera: UIViewControllerRepresentable {
    let onCode: (String) -> Void
    let onOtherCode: () -> Void
    let onUnavailable: () -> Void

    func makeCoordinator() -> Coordinator {
        Coordinator(onCode: onCode, onOtherCode: onOtherCode, onUnavailable: onUnavailable)
    }

    func makeUIViewController(context: Context) -> DataScannerViewController {
        let scanner = DataScannerViewController(
            recognizedDataTypes: [.barcode(symbologies: [.qr])],
            qualityLevel: .accurate,
            recognizesMultipleItems: true,
            isGuidanceEnabled: true,
            isHighlightingEnabled: true
        )
        scanner.delegate = context.coordinator
        return scanner
    }

    func updateUIViewController(_ uiViewController: DataScannerViewController, context: Context) {
        context.coordinator.start(uiViewController)
    }

    static func dismantleUIViewController(_ uiViewController: DataScannerViewController, coordinator: Coordinator) {
        uiViewController.stopScanning()
    }

    @MainActor
    final class Coordinator: NSObject, DataScannerViewControllerDelegate {
        private let onCode: (String) -> Void
        private let onOtherCode: () -> Void
        private let onUnavailable: () -> Void
        private var seen: Set<String> = []
        private var finished = false

        init(
            onCode: @escaping (String) -> Void,
            onOtherCode: @escaping () -> Void,
            onUnavailable: @escaping () -> Void
        ) {
            self.onCode = onCode
            self.onOtherCode = onOtherCode
            self.onUnavailable = onUnavailable
        }

        func start(_ scanner: DataScannerViewController) {
            guard !finished, !scanner.isScanning else { return }
            do {
                try scanner.startScanning()
            } catch {
                finished = true
                // Not during the view update this is called from.
                Task { onUnavailable() }
            }
        }

        func dataScanner(
            _ dataScanner: DataScannerViewController,
            didAdd addedItems: [RecognizedItem],
            allItems: [RecognizedItem]
        ) {
            handle(addedItems, from: dataScanner)
        }

        func dataScanner(
            _ dataScanner: DataScannerViewController,
            didUpdate updatedItems: [RecognizedItem],
            allItems: [RecognizedItem]
        ) {
            handle(updatedItems, from: dataScanner)
        }

        func dataScanner(
            _ dataScanner: DataScannerViewController,
            becameUnavailableWithError error: DataScannerViewController.ScanningUnavailable
        ) {
            finished = true
            onUnavailable()
        }

        private func handle(_ items: [RecognizedItem], from scanner: DataScannerViewController) {
            for item in items {
                guard !finished,
                      case let .barcode(code) = item,
                      let text = code.payloadStringValue,
                      seen.insert(text).inserted
                else { continue }
                if BillCode.isSwissQRBill(text) {
                    finished = true
                    scanner.stopScanning()
                    UINotificationFeedbackGenerator().notificationOccurred(.success)
                    onCode(text)
                } else {
                    onOtherCode()
                }
            }
        }
    }
}
