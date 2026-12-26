package ch.orellbuehler.kept.ui.goals

import ch.orellbuehler.kept.model.Goal
import ch.orellbuehler.kept.model.GoalAccount
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class GoalsLogicTest {
    private val goal = Goal("g", accountId = "a", accountName = "Savings", remaining = 500, targetDate = "2027-07-14")

    @Test
    fun saysWhatIsLeft() {
        assertEquals(GoalLine.Reached, goalLine(goal.copy(status = "reached")))
        assertEquals(GoalLine.Overdue("2027-07-14", 500), goalLine(goal.copy(status = "overdue")))
        assertEquals(GoalLine.Monthly(100, "2027-07"), goalLine(goal.copy(monthly = 100, monthsLeft = 5)))
        assertEquals(GoalLine.ToGo(500, "2027-07-14"), goalLine(goal.copy(monthly = 500, monthsLeft = 1)))
        assertEquals(GoalLine.ToGo(500, null), goalLine(goal.copy(targetDate = null)))
    }

    @Test
    fun keepsTheAccountOfAGoalThatTakesNoNewOnes() {
        val accounts = listOf(GoalAccount("b"))
        assertEquals(accounts, goalAccountOptions(null, accounts) { it })
        val options = goalAccountOptions(goal.copy(accountArchived = true), accounts) { "$it (old)" }
        assertEquals(listOf("b", "a"), options.map { it.id })
        assertEquals("Savings (old)", options.last().name)
    }

    @Test
    fun noticesGoalsOnOneAccount() {
        assertFalse(goalsShareAnAccount(listOf(goal)))
        assertTrue(goalsShareAnAccount(listOf(goal, goal.copy(id = "h"))))
    }
}
