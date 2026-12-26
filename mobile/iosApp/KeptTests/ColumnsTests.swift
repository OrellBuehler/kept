@testable import Kept
import XCTest

/// The lists beside the details load again after someone else's change, not after their own.
final class ColumnsTests: XCTestCase {
    @MainActor
    func testChangesAreCountedWithTheirSource() {
        let list = PageStore<BillsPage>(path: "bills")
        let details = PageStore<BillDetailPage>(path: "bills/x")
        let changes = DataChanges()
        XCTAssertFalse(changes.lastWasBy(list))
        changes.record(by: details)
        XCTAssertEqual(changes.count, 1)
        XCTAssertTrue(changes.lastWasBy(details))
        XCTAssertFalse(changes.lastWasBy(list))
    }
}
