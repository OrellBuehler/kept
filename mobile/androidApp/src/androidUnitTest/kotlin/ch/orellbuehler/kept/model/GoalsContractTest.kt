package ch.orellbuehler.kept.model

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class GoalsContractTest {
    @Test
    fun decodesTheGoals() {
        val page = Contract.page<GoalsPage>("goals")
        assertEquals(10, page.today.length)
        assertTrue(page.goals.all { it.name.isNotEmpty() && it.accountName.isNotEmpty() && it.target > 0 })
        assertTrue(page.goals.any { it.status == "reached" })
        assertNotNull(page.goals.first().monthly)
        assertNotNull(page.goals.first().monthsLeft)
        assertNull(page.goals[1].targetDate)
        assertTrue(page.accounts.all { it.free != null })
        assertTrue(page.accounts.any { it.joint })
    }
}
