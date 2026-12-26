import AppIntents

/// Opens the app on a new bill with the document scanner.
struct ScanBillIntent: AppIntent {
    static let title: LocalizedStringResource = "Scan a bill"
    static let description = IntentDescription("Opens Kept and scans a bill with the camera.")
    static let openAppWhenRun: Bool = true

    @Dependency
    private var router: Router

    @MainActor
    func perform() async throws -> some IntentResult {
        router.openBillScanner()
        return .result()
    }
}
