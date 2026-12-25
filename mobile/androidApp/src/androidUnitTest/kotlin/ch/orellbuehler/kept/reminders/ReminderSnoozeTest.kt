package ch.orellbuehler.kept.reminders

import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class ReminderSnoozeTest {
    @Test
    fun aSnoozeIsDroppedOnceItsBillIsNotOpen() {
        val tags = setOf("kept-reminder-snoozed", snoozeTag("b1"))
        assertFalse(isStaleSnooze(tags, listOf("b2", "b1")))
        assertTrue(isStaleSnooze(tags, listOf("b2")))
        assertTrue(isStaleSnooze(tags, emptyList()))
    }
}
