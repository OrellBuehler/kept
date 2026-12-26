package ch.orellbuehler.kept.model

import kotlinx.serialization.Serializable

/** `GET pages/goals`. Amounts are minor units of [Goal.currency]. */
@Serializable
data class GoalsPage(
    val today: String = "",
    val goals: List<Goal> = emptyList(),
    /** The accounts that can take a new goal. */
    val accounts: List<GoalAccount> = emptyList(),
)

@Serializable
data class Goal(
    val id: String,
    val name: String = "",
    val accountId: String = "",
    val accountName: String = "",
    val accountArchived: Boolean = false,
    val currency: String = "CHF",
    val target: Long = 0,
    val targetDate: String? = null,
    val saved: Long = 0,
    val remaining: Long = 0,
    val percent: Int = 0,
    /** "open", "reached" or "overdue". */
    val status: String = "open",
    val monthsLeft: Int? = null,
    /** What has to be saved a month to be there by [targetDate]. */
    val monthly: Long? = null,
)

@Serializable
data class GoalAccount(
    val id: String,
    val name: String = "",
    val currency: String = "CHF",
    /** What no goal uses yet; null when not known. */
    val free: Long? = null,
    val joint: Boolean = false,
)
