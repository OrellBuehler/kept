@testable import Kept
import XCTest

final class FormatsTests: XCTestCase {
    func testHiddenAmountsShowNeitherNumberNorSign() {
        let hidden = Formats(localeTag: "en-GB", hideAmounts: true)
        XCTAssertEqual(hidden.money(123_450, "CHF"), "CHF •••")
        XCTAssertEqual(hidden.money(500, "eur", showPlus: true), "EUR •••")
        XCTAssertEqual(hidden.money(-1, "CHF"), "CHF •••")
        XCTAssertEqual(hidden.signedPercent(basisPoints: 425), "+4.25%")
    }
}
