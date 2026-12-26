import Foundation
@testable import Kept
import XCTest

final class CalendarLinksContractTests: XCTestCase {
    func testCalendarLinks() throws {
        let page = try ContractTests.decode(CalendarLinksPage.self, "settings.calendar")
        XCTAssertEqual(page.max, 10)
        let link = try XCTUnwrap(page.links.first)
        XCTAssertTrue(link.showAmounts)
        XCTAssertNotNil(link.lastUsedAt)
    }

    func testWebcalAddress() {
        XCTAssertEqual(
            CalendarLinksLogic.webcalAddress("https://kept.example.com/calendar/t.ics"),
            "webcal://kept.example.com/calendar/t.ics"
        )
        XCTAssertEqual(CalendarLinksLogic.webcalAddress("HTTP://host/a"), "webcal://host/a")
        XCTAssertNil(CalendarLinksLogic.webcalAddress("ftp://host/a"))
        XCTAssertTrue(CalendarLinksLogic.insecure("http://host/a"))
        XCTAssertFalse(CalendarLinksLogic.insecure("https://host/a"))
    }

    func testFormFields() {
        let off = CalendarLinksLogic.form(id: nil, name: "iPhone", showAmounts: false)
        XCTAssertEqual(off.fields.map { $0.name }, ["name"])
        let on = CalendarLinksLogic.form(id: "l", name: "iPhone", showAmounts: true)
        XCTAssertEqual(on.fields.map { $0.name }, ["id", "name", "showAmounts"])
        XCTAssertEqual(on.fields.last?.value, "on")
    }
}
