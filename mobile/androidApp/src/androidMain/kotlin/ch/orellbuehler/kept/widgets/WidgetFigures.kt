package ch.orellbuehler.kept.widgets

import android.util.Log
import ch.orellbuehler.kept.KeptException
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.PageCopy
import ch.orellbuehler.kept.Preferences
import ch.orellbuehler.kept.SessionState
import ch.orellbuehler.kept.model.BudgetCurrencyReport
import ch.orellbuehler.kept.model.BudgetRow
import ch.orellbuehler.kept.model.BudgetsPage
import ch.orellbuehler.kept.model.CurrencyAmount
import ch.orellbuehler.kept.model.DashboardPage
import ch.orellbuehler.kept.model.UpcomingBill
import ch.orellbuehler.kept.model.decodePage
import ch.orellbuehler.kept.ui.common.Formats
import java.time.LocalDate
import java.time.YearMonth
import java.time.temporal.ChronoUnit

/** What the widgets show at a moment. It comes from the encrypted copies the app keeps of its pages, which go with the session. */
class WidgetFigures(
    val signedIn: Boolean,
    val now: Long,
    val today: LocalDate,
    val formats: Formats = Formats("en-GB"),
    val overview: OverviewFigures? = null,
    val budgets: BudgetFigures? = null,
)

data class OverviewFigures(
    val loadedAt: Long,
    /** The open bills that are due next, soonest first. Overdue ones are only counted. */
    val bills: List<UpcomingBill>,
    val overdue: Int,
    /** What can be spent now at the user's share, in their own currency first. */
    val available: List<CurrencyAmount>,
)

/** The budgets of a month. */
data class BudgetFigures(
    val loadedAt: Long,
    /** YYYY-MM */
    val month: String,
    /** In the user's own currency if there are any, otherwise in the first one; the fullest category comes first. */
    val budget: BudgetCurrencyReport?,
)

/** The pages the widgets read, asked for like the screens do, so that the copies are the same. */
internal const val OVERVIEW_PAGE = "dashboard"
internal val OVERVIEW_QUERY = mapOf("range" to "12m")
internal const val BUDGETS_PAGE = "budgets"

suspend fun widgetFigures(
    sdk: KeptSdk,
    now: Long,
    today: LocalDate,
): WidgetFigures {
    if (sdk.state.value !is SessionState.SignedIn) return WidgetFigures(signedIn = false, now, today)
    val preferences = sdk.sessionCopy()?.preferences ?: Preferences()
    return WidgetFigures(
        signedIn = true,
        now = now,
        today = today,
        formats = Formats(preferences.locale, sdk.hideAmounts),
        overview = sdk.copies.page(OVERVIEW_PAGE, OVERVIEW_QUERY)?.figures { overviewFigures(it, preferences.defaultCurrency) },
        budgets = sdk.copies.page(BUDGETS_PAGE)?.figures { budgetFigures(it, preferences.defaultCurrency) },
    )
}

/** Null when this version of the app cannot read the copy: the widget then asks to open the app. */
private fun <T> PageCopy.figures(read: (PageCopy) -> T?): T? =
    try {
        read(this)
    } catch (e: KeptException) {
        Log.w("Widgets", "a page has nothing the widgets can read")
        null
    }

fun overviewFigures(
    copy: PageCopy,
    currency: String,
): OverviewFigures {
    val dashboard = decodePage<DashboardPage>(copy.json).dashboard
    return OverviewFigures(
        loadedAt = copy.loadedAtEpochMillis,
        bills = dashboard.bills.upcoming,
        overdue = dashboard.bills.overdue.count,
        available = dashboard.liquidity.map { CurrencyAmount(it.currency, it.now.shareBalance) }.sortedBy { it.currency != currency },
    )
}

/** Null for another month than the current one, and when shared accounts are counted in full. */
fun budgetFigures(
    copy: PageCopy,
    currency: String,
): BudgetFigures? {
    val page = decodePage<BudgetsPage>(copy.json)
    if (page.month != page.currentMonth || page.basis != "share") return null
    val reports = page.report.currencies.filter { it.rows.isNotEmpty() }
    val main = reports.firstOrNull { it.currency == currency } ?: reports.firstOrNull()
    return BudgetFigures(
        loadedAt = copy.loadedAtEpochMillis,
        month = page.month,
        budget = main?.let { report -> report.copy(rows = report.rows.sortedByDescending(::fullness)) },
    )
}

private fun fullness(row: BudgetRow): Double =
    when {
        row.budget > 0 -> row.spent.toDouble() / row.budget
        row.spent > 0 -> Double.POSITIVE_INFINITY
        else -> 0.0
    }

/** How full a budget is, from 0 to 1. */
fun budgetFill(
    spent: Long,
    budget: Long,
): Float =
    if (budget > 0) {
        (spent.toDouble() / budget).coerceIn(0.0, 1.0).toFloat()
    } else if (spent > 0) {
        1f
    } else {
        0f
    }

/** The figures of another month are of no use: the budgets start again. */
fun BudgetFigures.isCurrent(today: LocalDate): Boolean = month == YearMonth.from(today).toString()

/** Days until a bill is due, negative once it is late; null without a due date. */
fun UpcomingBill.daysLeft(today: LocalDate): Int? = Formats.parseDate(dueDate)?.let { ChronoUnit.DAYS.between(today, it).toInt() }

/** The bills that are late by [today]: those that were when the page was loaded, and those that became it since. */
fun OverviewFigures.overdueBy(today: LocalDate): Int = overdue + bills.count { (it.daysLeft(today) ?: 0) < 0 }

/** Whether the server has to be asked again: something is missing or older than [maxAge] milliseconds. */
fun WidgetFigures.isOld(maxAge: Long): Boolean {
    val loadedAt = listOf(overview?.loadedAt, budgets?.loadedAt)
    return loadedAt.any { it == null || now - it > maxAge }
}
