package ch.orellbuehler.kept.ui.recurring

import ch.orellbuehler.kept.model.RecurringSeries
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class RecurringLogicTest {
    @Test
    fun groupsBySeriesStatusKeepingOrder() {
        val a = RecurringSeries("a", status = "confirmed")
        val b = RecurringSeries("b", status = "suggested")
        val c = RecurringSeries("c", status = "dismissed")
        val d = RecurringSeries("d", status = "confirmed")
        val groups = groupSeries(listOf(a, b, c, d))
        assertEquals(listOf(b), groups.suggested)
        assertEquals(listOf(a, d), groups.confirmed)
        assertEquals(listOf(c), groups.dismissed)
    }

    @Test
    fun splitsTheConfirmedOnesByDirection() {
        val rent = RecurringSeries("a", status = "confirmed", amount = -100)
        val salary = RecurringSeries("b", status = "confirmed", amount = 500)
        val groups = groupSeries(listOf(rent, salary))
        assertEquals(listOf(rent), groups.moneyOut)
        assertEquals(listOf(salary), groups.moneyIn)
    }

    @Test
    fun editSendsWhatTheWebFormSends() {
        assertEquals(
            mapOf("id" to "1", "name" to "Rent", "cadence" to "monthly", "amount" to "12.50"),
            editFields("1", " Rent ", "monthly", " 12.50 ", null),
        )
        assertEquals("", editFields("1", "Rent", "monthly", "12.50", "")["cancelBy"])
        assertEquals("2026-06-30", editFields("1", "Rent", "monthly", "12.50", "2026-06-30")["cancelBy"])
        assertEquals(mapOf("id" to "1"), idFields("1"))
    }

    @Test
    fun asksForACancelDateWhereItMakesSense() {
        val rent = RecurringSeries("a", amount = -100)
        assertTrue(asksCancelBy(rent, 14))
        assertFalse(asksCancelBy(rent, null), "an older server ignores the date")
        assertFalse(asksCancelBy(RecurringSeries("b", amount = 500), 14))
        assertTrue(asksCancelBy(RecurringSeries("b", amount = 500, cancelBy = "2026-06-30"), 14))
        assertEquals(
            listOf(false, true, true, false, false),
            listOf(-1, 0, 14, 15, null).map { cancelSoon(rent.copy(cancelInDays = it), 14) },
        )
    }

    @Test
    fun theCadencesAreTheOnesTheServerAccepts() {
        assertEquals(listOf("weekly", "monthly", "quarterly", "yearly"), cadences)
    }
}
