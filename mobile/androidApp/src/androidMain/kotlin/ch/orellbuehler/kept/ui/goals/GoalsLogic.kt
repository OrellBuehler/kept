package ch.orellbuehler.kept.ui.goals

import ch.orellbuehler.kept.model.Goal
import ch.orellbuehler.kept.model.GoalAccount

/** The line that says what is left of a goal. */
sealed interface GoalLine {
    data object Reached : GoalLine

    data class Overdue(
        val date: String,
        val remaining: Long,
    ) : GoalLine

    data class Monthly(
        val amount: Long,
        /** "YYYY-MM". */
        val month: String,
    ) : GoalLine

    data class ToGo(
        val remaining: Long,
        val date: String?,
    ) : GoalLine
}

fun goalLine(goal: Goal): GoalLine {
    val date = goal.targetDate
    return when {
        goal.status == "reached" -> GoalLine.Reached
        goal.status == "overdue" && date != null -> GoalLine.Overdue(date, goal.remaining)
        date != null && goal.monthly != null && goal.monthsLeft != 1 -> GoalLine.Monthly(goal.monthly, date.take(7))
        else -> GoalLine.ToGo(goal.remaining, date)
    }
}

/** The accounts of the form: a goal can sit on one that takes no new ones, such as an archived one. */
fun goalAccountOptions(
    goal: Goal?,
    accounts: List<GoalAccount>,
    archivedName: (String) -> String,
): List<GoalAccount> {
    if (goal == null || accounts.any { it.id == goal.accountId }) return accounts
    val name = if (goal.accountArchived) archivedName(goal.accountName) else goal.accountName
    return accounts + GoalAccount(goal.accountId, name, goal.currency)
}

fun goalsShareAnAccount(goals: List<Goal>): Boolean = goals.distinctBy { it.accountId }.size < goals.size
