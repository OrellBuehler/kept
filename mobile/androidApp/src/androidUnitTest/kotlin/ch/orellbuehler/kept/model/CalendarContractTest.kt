package ch.orellbuehler.kept.model

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

class CalendarContractTest {
    @Test
    fun decodesTheLinks() {
        val page = Contract.page<CalendarPage>("settings.calendar")
        assertEquals(10, page.max)
        val link = page.links.first()
        assertTrue(link.id.isNotEmpty() && link.name.isNotEmpty() && link.showAmounts)
        assertNotNull(link.lastUsedAt)
    }
}
