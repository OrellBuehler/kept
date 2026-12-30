package ch.orellbuehler.kept.ui.dashboard

import ch.orellbuehler.kept.model.CancelDeadline
import ch.orellbuehler.kept.model.CurrencyAmount
import ch.orellbuehler.kept.model.Dashboard
import ch.orellbuehler.kept.model.DashboardAccount
import ch.orellbuehler.kept.model.DashboardPage
import ch.orellbuehler.kept.model.ForecastAlert
import ch.orellbuehler.kept.model.UpcomingBill
import ch.orellbuehler.kept.ui.accounts.isSpendingAccount
import java.time.LocalDate
import java.time.temporal.ChronoUnit
import kotlin.math.roundToInt

/** How shared accounts are counted: at the user's percentage, or in full. */
enum class ShareBasis { SHARE, TOTAL }

/** Rows of the attention list shown before "Show more", when there are more than one above that. */
const val ATTENTION_LIMIT = 3

/** Categories of the month shown before "Show all". */
const val TOP_CATEGORIES = 5

/** True once an account has something to show. Until then the overview shows the first steps. */
fun isStarted(accounts: List<DashboardAccount>): Boolean = accounts.any { !it.noData || it.balance != 0L }

/** Why an account counts as out of date. */
data class StaleNote(
    val kind: Kind,
    val days: Int = 0,
) {
    enum class Kind { CHECKED, IMPORT, BALANCE, NONE }
}

fun staleNote(
    account: DashboardAccount,
    today: String,
): StaleNote {
    val imported = account.lastImportAt
    val checked = account.lastCheckedAt
    val days = account.staleDays
    return when {
        imported != null && checked != null && checked > imported && days != null -> StaleNote(StaleNote.Kind.CHECKED, days)
        imported != null && days != null -> StaleNote(StaleNote.Kind.IMPORT, days)
        account.lastSnapshotDate != null ->
            daysBetween(account.lastSnapshotDate, today)?.let { StaleNote(StaleNote.Kind.BALANCE, it) }
                ?: StaleNote(StaleNote.Kind.NONE)
        else -> StaleNote(StaleNote.Kind.NONE)
    }
}

private fun daysBetween(
    from: String,
    to: String,
): Int? = runCatching { ChronoUnit.DAYS.between(LocalDate.parse(from), LocalDate.parse(to)).toInt() }.getOrNull()

/** One row of "Needs attention". */
sealed interface Attention {
    data class LowBalance(
        val alert: ForecastAlert,
    ) : Attention

    data class Overdue(
        val count: Int,
        val withoutAmount: Int,
        val totals: List<CurrencyAmount>,
    ) : Attention

    data class Cancel(
        val deadline: CancelDeadline,
    ) : Attention

    data class Transfers(
        val accountId: String,
        val accountName: String,
        val count: Int,
    ) : Attention

    /** Payments waiting to be confirmed as a bill's. */
    data class Matches(
        val count: Int,
    ) : Attention

    /** Payments with a QR reference that no bill is linked to. */
    data class Unlinked(
        val count: Int,
    ) : Attention

    data class Stale(
        val account: DashboardAccount,
        val note: StaleNote,
    ) : Attention

    data class Empty(
        val account: DashboardAccount,
        /** Takes statements; otherwise only a balance can be entered. */
        val spending: Boolean,
    ) : Attention
}

/** The web's `Attention` list, in its order. [includeEmpty] is off while the first steps are shown. */
fun attentionItems(
    page: DashboardPage,
    includeEmpty: Boolean,
): List<Attention> =
    buildList {
        val dashboard = page.dashboard
        page.forecastAlerts.forEach { add(Attention.LowBalance(it)) }
        val overdue = dashboard.bills.overdue
        if (overdue.count > 0) {
            add(
                Attention.Overdue(
                    overdue.count,
                    overdue.openAmountCount,
                    overdue.totals.filter { it.amount != 0L || overdue.totals.size == 1 },
                ),
            )
        }
        page.cancelDeadlines.forEach { add(Attention.Cancel(it)) }
        page.needsAmount.groupBy { it.targetAccountId }.forEach { (id, transfers) ->
            add(Attention.Transfers(id, transfers.first().targetAccountName, transfers.size))
        }
        val matches = dashboard.bills.unmatchedSuggestions
        if (matches > 0) add(Attention.Matches(matches))
        // The counts cannot be paired up, so this only shows when there is more than the matches explain.
        if (dashboard.unmatched.count > matches) add(Attention.Unlinked(dashboard.unmatched.count))
        dashboard.accounts
            .filter { it.stale && !it.noData }
            .forEach { add(Attention.Stale(it, staleNote(it, page.today))) }
        if (includeEmpty) {
            dashboard.accounts
                .filter { it.noData && it.balance == 0L }
                .forEach { add(Attention.Empty(it, isSpendingAccount(it.type))) }
        }
    }

/** How many rows are shown; one row too many is shown rather than folded. */
fun attentionShown(
    count: Int,
    expanded: Boolean,
): Int = if (expanded || count <= ATTENTION_LIMIT + 1) count else ATTENTION_LIMIT

/** When an upcoming bill is due. */
sealed interface Due {
    data object Unknown : Due

    data object Today : Due

    data object Tomorrow : Due

    data class In(
        val days: Int,
        val date: String,
    ) : Due
}

fun due(bill: UpcomingBill): Due {
    val date = bill.dueDate
    val days = bill.dueInDays
    return when {
        date == null || days == null -> Due.Unknown
        days == 0 -> Due.Today
        days == 1 -> Due.Tomorrow
        else -> Due.In(days, date)
    }
}

enum class Step { ACCOUNT, DATA, BILL }

data class StartStep(
    val step: Step,
    val done: Boolean,
)

fun startSteps(dashboard: Dashboard): List<StartStep> {
    val bills = dashboard.bills
    val hasBill =
        bills.upcoming.isNotEmpty() || bills.overdue.count > 0 || bills.dueSoon.count > 0 || bills.awaitingRefund.count > 0
    return listOf(
        StartStep(Step.ACCOUNT, dashboard.accounts.isNotEmpty()),
        StartStep(Step.DATA, isStarted(dashboard.accounts)),
        StartStep(Step.BILL, hasBill),
    )
}

/** What the "Available now" figure leaves out. */
enum class NotCounted { SECURITIES, PENSION, INVESTMENT_CASH, ASSETS }

fun notCounted(dashboard: Dashboard): List<NotCounted> {
    val reasons =
        dashboard.liquidity
            .flatMap { it.excluded }
            .map { it.reason }
            .toSet()
    return buildList {
        if (dashboard.invested.isNotEmpty()) add(NotCounted.SECURITIES)
        if ("pension" in reasons) add(NotCounted.PENSION)
        if ("investment_cash" in reasons) add(NotCounted.INVESTMENT_CASH)
        if (dashboard.accounts.any { !isSpendingAccount(it.type) }) add(NotCounted.ASSETS)
    }
}

/** The money available now in [currency]; null when it says nothing beyond the net worth [value]. */
fun availableNow(
    dashboard: Dashboard,
    currency: String,
    value: Long,
    basis: ShareBasis,
): Long? {
    val liquidity = dashboard.liquidity.firstOrNull { it.currency == currency } ?: return null
    val now = if (basis == ShareBasis.SHARE) liquidity.now.shareBalance else liquidity.now.balance
    return now.takeIf { it != value || liquidity.ladder.isNotEmpty() }
}

/** The gain on what was paid, in hundredths of a percent; null without a cost to compare with. */
fun gainBasisPoints(
    gain: Long,
    value: Long,
): Int? {
    val cost = value - gain
    return if (cost <= 0) null else (gain * 10_000.0 / cost).roundToInt()
}

/** The share of a category's bar, never invisible. */
fun barFraction(
    spent: Long,
    total: Long,
): Float = if (total <= 0) 1f else (spent.toFloat() / total).coerceAtLeast(0.02f)

/** By institution (accounts without one last), then by name. */
fun sortedAccounts(accounts: List<DashboardAccount>): List<DashboardAccount> =
    accounts.sortedWith(
        compareBy<DashboardAccount, String?>(nullsLast(String.CASE_INSENSITIVE_ORDER)) { it.institution?.name }
            .thenBy(String.CASE_INSENSITIVE_ORDER) { it.name },
    )
