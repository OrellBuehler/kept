import XCTest
@testable import Kept

final class AmountHidingTests: XCTestCase {
    private func hidden(
        preference: Bool = false,
        focus: Bool = false,
        overridden: Bool = false,
        sceneActive: Bool = true
    ) -> Bool {
        AmountHiding.hidden(preference: preference, focus: focus, overridden: overridden, sceneActive: sceneActive)
    }

    func testPreferenceOrFocusHides() {
        XCTAssertFalse(hidden())
        XCTAssertTrue(hidden(preference: true))
        XCTAssertTrue(hidden(focus: true))
    }

    func testOverrideShowsOnlyWhatTheFocusHides() {
        XCTAssertFalse(hidden(focus: true, overridden: true))
        XCTAssertTrue(hidden(preference: true, focus: true, overridden: true))
    }

    func testAnInactiveSceneAlwaysHides() {
        XCTAssertTrue(hidden(sceneActive: false))
        XCTAssertTrue(hidden(focus: true, overridden: true, sceneActive: false))
    }

    func testShowingWhileOnlyTheFocusHidesKeepsThePreference() {
        XCTAssertEqual(
            AmountHiding.tap(hide: false, preference: false, focus: true, overridden: false),
            AmountHiding.Tap(overridden: true, savesPreference: false)
        )
        XCTAssertEqual(
            AmountHiding.tap(hide: true, preference: false, focus: true, overridden: true),
            AmountHiding.Tap(overridden: false, savesPreference: false)
        )
    }

    func testShowingWhileBothHideSavesThePreferenceAndOverridesTheFocus() {
        XCTAssertEqual(
            AmountHiding.tap(hide: false, preference: true, focus: true, overridden: false),
            AmountHiding.Tap(overridden: true, savesPreference: true)
        )
    }

    func testWithoutFocusTheButtonChangesThePreference() {
        XCTAssertEqual(
            AmountHiding.tap(hide: true, preference: false, focus: false, overridden: false),
            AmountHiding.Tap(overridden: false, savesPreference: true)
        )
        XCTAssertEqual(
            AmountHiding.tap(hide: false, preference: true, focus: false, overridden: false),
            AmountHiding.Tap(overridden: false, savesPreference: true)
        )
    }
}
