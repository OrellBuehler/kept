package ch.orellbuehler.kept.ui.settings

/** The `webcal:` form of a calendar address, which opens the calendar app; null for other schemes. */
fun webcalAddress(address: String): String? =
    if (address.startsWith("http://", ignoreCase = true) || address.startsWith("https://", ignoreCase = true)) {
        "webcal:" + address.substringAfter(':')
    } else {
        null
    }
