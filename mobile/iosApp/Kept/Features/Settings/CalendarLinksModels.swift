import Foundation

/// `GET pages/settings/calendar`. Instants are milliseconds.
struct CalendarLinksPage: Decodable, Sendable {
    let links: [Item]
    /// The most links a user can have.
    let max: Int

    struct Item: Decodable, Sendable, Identifiable {
        let id: String
        let name: String
        let showAmounts: Bool
        var lastUsedAt: Int64?
    }
}

/// What `create` answers. The address is a secret that the server shows only once: never store or log it.
struct CalendarLinksCreated: Decodable, Sendable {
    let url: String
    var localOnly: Bool?
}

enum CalendarLinksLogic {
    /// The `webcal:` form of a calendar address, which opens the calendar app; nil for other schemes.
    nonisolated static func webcalAddress(_ address: String) -> String? {
        let lower = address.lowercased()
        for scheme in ["https://", "http://"] where lower.hasPrefix(scheme) {
            return "webcal://" + String(address.dropFirst(scheme.count))
        }
        return nil
    }

    nonisolated static func insecure(_ address: String) -> Bool {
        address.lowercased().hasPrefix("http://")
    }

    nonisolated static func fullText(_ max: Int) -> String {
        "You have \(max) links, which is the most possible. Remove one to create another."
    }

    /// The fields of `create`, and with `id` those of `update`.
    nonisolated static func form(id: String?, name: String, showAmounts: Bool) -> FormFields {
        var form = FormFields()
        form.set("id", id)
        form.set("name", name)
        form.check("showAmounts", showAmounts)
        return form
    }
}
