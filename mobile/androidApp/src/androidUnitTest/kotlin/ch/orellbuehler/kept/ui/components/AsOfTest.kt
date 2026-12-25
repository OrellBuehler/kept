package ch.orellbuehler.kept.ui.components

import java.time.Instant
import java.time.ZoneId
import java.util.Locale
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class AsOfTest {
    private val zone = ZoneId.of("Europe/Zurich")
    private val locale = Locale.forLanguageTag("de-CH")

    private fun millis(instant: String) = Instant.parse(instant).toEpochMilli()

    @Test
    fun `only the time for today in the device's zone`() {
        val now = millis("2026-03-12T10:00:00Z")

        assertEquals("00:30", asOf(millis("2026-03-11T23:30:00Z"), now, zone, locale))
    }

    @Test
    fun `the date as well for another day`() {
        val text = asOf(millis("2026-03-11T08:15:00Z"), millis("2026-03-12T10:00:00Z"), zone, locale)

        assertTrue("2026" in text && "09:15" in text, text)
    }
}
