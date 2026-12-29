package ch.orellbuehler.kept.reminders

import ch.orellbuehler.kept.ui.nav.Routes
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class ReminderRouteTest {
    @Test
    fun aTapOnANoticeOpensItsScreen() {
        assertEquals(Routes.BUDGETS, reminderRoute("budget"))
        assertEquals(Routes.IMPORT, reminderRoute("stale-import"))
        assertEquals(Routes.FORECAST, reminderRoute("low-balance"))
        assertEquals(Routes.PILLAR_3A, reminderRoute("pillar3a"))
        assertEquals(Routes.RECURRING, reminderRoute("cancel-by"))
        assertNull(reminderRoute("bill-due"))
        assertNull(reminderRoute("settings/security"))
        assertNull(reminderRoute(null))
    }
}
