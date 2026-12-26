import Foundation
@testable import Kept
import XCTest

/// What the phone's search gets and what a tapped result opens.
final class SpotlightTests: XCTestCase {
    func testIdentifiersKeepColonsInNames() {
        let payee = SpotlightTarget.payee("Shop: Example: 2")
        XCTAssertEqual(payee.identifier, "payee:Shop: Example: 2")
        XCTAssertEqual(SpotlightTarget(identifier: payee.identifier), payee)
        XCTAssertEqual(SpotlightTarget(identifier: "bill:abc"), .bill("abc"))
        XCTAssertNil(SpotlightTarget(identifier: "bill:"))
        XCTAssertNil(SpotlightTarget(identifier: "other:abc"))
        XCTAssertNil(SpotlightTarget(identifier: "abc"))
    }

    func testDecodesAndDescribes() throws {
        let json = """
        {"payees":[{"name":"Example Store","count":12,"lastDate":"2026-03-03"},
                   {"name":"Example Kiosk","count":1,"lastDate":"2026-03-03"}],
         "bills":[{"id":"a","creditorName":"Example Supplier","invoiceNumber":"17","dueDate":"2026-03-03","settled":false},
                  {"id":"b","creditorName":null,"invoiceNumber":null,"dueDate":"2026-03-03","settled":false},
                  {"id":"c","creditorName":"Example Supplier","invoiceNumber":null,"dueDate":null,"settled":false},
                  {"id":"d","creditorName":"Example Supplier","invoiceNumber":"18","dueDate":null,"settled":true}]}
        """
        let data = try JSONDecoder().decode(SpotlightData.self, from: Data(json.utf8))
        let formats = Formats(localeTag: "en-GB")
        let entries = SpotlightEntry.list(data, formats: formats)
        let day = formats.date("2026-03-03")

        XCTAssertEqual(entries.map(\.title), [
            "Example Store", "Example Kiosk", "Example Supplier", "Bill", "Example Supplier", "Example Supplier",
        ])
        XCTAssertEqual(entries.map(\.text), [
            "12 payments, last on \(day)",
            "1 payment, last on \(day)",
            "Bill no. 17, due \(day)",
            "Due \(day)",
            "Open bill",
            "Paid",
        ])
        XCTAssertEqual(entries[2].target, .bill("a"))
    }

    func testRefreshIsDueAfterADay() {
        let now = Date(timeIntervalSince1970: 1_000_000)
        XCTAssertTrue(SpotlightSettings.isRefreshDue(last: nil, now: now))
        XCTAssertFalse(SpotlightSettings.isRefreshDue(last: now.addingTimeInterval(-3600), now: now))
        XCTAssertTrue(SpotlightSettings.isRefreshDue(last: now.addingTimeInterval(-86400), now: now))
        XCTAssertTrue(SpotlightSettings.isRefreshDue(last: now.addingTimeInterval(60), now: now))
    }

    func testOldServerIsNamed() {
        let missing = KeptError(kind: .notFound, message: "Not found", status: 404)
        XCTAssertEqual(SpotlightIndex.message(for: missing), "Update your Kept server to use this.")
    }
}
