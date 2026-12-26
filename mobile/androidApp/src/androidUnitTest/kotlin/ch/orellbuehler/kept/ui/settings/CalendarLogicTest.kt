package ch.orellbuehler.kept.ui.settings

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class CalendarLogicTest {
    @Test
    fun turnsAWebAddressIntoACalendarAddress() {
        assertEquals("webcal://kept.example.org/c.ics", webcalAddress("https://kept.example.org/c.ics"))
        assertEquals("webcal://kept.example.org/c.ics", webcalAddress("HTTP://kept.example.org/c.ics"))
        assertNull(webcalAddress("ftp://kept.example.org/c.ics"))
    }
}
