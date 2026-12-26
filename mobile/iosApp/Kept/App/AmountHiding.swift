/// Whether amounts are hidden: Kept's "blur amounts" preference, the Focus filter and the app switcher.
enum AmountHiding {
    /// What a tap on the eye button does.
    struct Tap: Equatable {
        /// Show amounts on this device although the Focus filter hides them.
        let overridden: Bool
        /// Change the preference on the server.
        let savesPreference: Bool
    }

    /// An inactive scene is what the app switcher takes its picture of.
    static func hidden(preference: Bool, focus: Bool, overridden: Bool, sceneActive: Bool) -> Bool {
        !sceneActive || preference || (focus && !overridden)
    }

    static func tap(hide: Bool, preference: Bool, focus: Bool, overridden: Bool) -> Tap {
        if hide {
            // Taking back "show" returns to what the Focus says and leaves the preference alone.
            if focus, overridden { return Tap(overridden: false, savesPreference: false) }
            return Tap(overridden: overridden, savesPreference: true)
        }
        return Tap(overridden: focus, savesPreference: preference)
    }
}
