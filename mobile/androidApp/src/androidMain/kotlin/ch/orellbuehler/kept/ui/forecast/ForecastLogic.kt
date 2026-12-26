package ch.orellbuehler.kept.ui.forecast

import androidx.annotation.StringRes
import ch.orellbuehler.kept.FormBody
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.Forecast
import ch.orellbuehler.kept.model.ForecastAccount
import ch.orellbuehler.kept.model.ForecastItem
import ch.orellbuehler.kept.model.ForecastPage
import ch.orellbuehler.kept.model.ForecastPlanned
import ch.orellbuehler.kept.model.ForecastPoint
import java.time.LocalDate
import java.time.temporal.ChronoUnit

/** What an upcoming amount comes from; null for a source this app does not know. */
@StringRes
fun sourceLabelRes(source: String): Int? =
    when (source) {
        "bill" -> R.string.forecast_source_bill
        "planned" -> R.string.forecast_source_planned
        "recurring" -> R.string.forecast_source_recurring
        else -> null
    }

/**
 * The balances of [points] for every calendar day from the first to the last point, the balance
 * of the previous point carried over days that have none. The chart needs evenly spaced values.
 */
fun dailyBalances(points: List<ForecastPoint>): List<Long> {
    val dated =
        points
            .mapNotNull { point -> runCatching { LocalDate.parse(point.date.take(10)) }.getOrNull()?.let { it to point.balance } }
            .sortedBy { it.first }
    if (dated.isEmpty()) return emptyList()
    val first = dated.first().first
    val days = ChronoUnit.DAYS.between(first, dated.last().first).toInt()
    val out = ArrayList<Long>(days + 1)
    var index = 0
    var current = dated.first().second
    for (offset in 0..days) {
        val date = first.plusDays(offset.toLong())
        while (index < dated.size && !dated[index].first.isAfter(date)) {
            current = dated[index].second
            index++
        }
        out += current
    }
    return out
}

/** Rows of "Coming up" shown before "Show all". */
const val COMING_UP_PREVIEW = 8

enum class AnswerTone { DANGER, WARN, UNKNOWN, INCOMPLETE, OK }

/** An account that goes below zero ([negative]) or below its limit. */
data class Risk(
    val account: ForecastAccount,
    val date: String,
    /** The balance on [date]. */
    val balance: Long,
    val negative: Boolean,
    /** [date] is the first day of the forecast. */
    val today: Boolean,
    /** The balance is already below before anything moves. */
    val already: Boolean,
)

/** Money of a currency that no account takes. */
data class Uncounted(
    val currency: String,
    val bills: Int,
    val planned: Int,
    val outflow: Long,
    val inflow: Long,
    val payers: List<ForecastAccount>,
)

/** Whether the money lasts, and what the answer leaves out. The web's `ForecastAnswer`. */
data class Answer(
    val tone: AnswerTone,
    /** Below zero first, then below a limit, each soonest first. The first one is the headline. */
    val risks: List<Risk>,
    val uncounted: List<Uncounted>,
    val suggested: Int,
    val unprojected: Int,
    /** Accounts that cannot be checked; empty when no account has a balance. */
    val withoutBalance: List<ForecastAccount>,
    val hasLimit: Boolean,
)

fun answer(page: ForecastPage): Answer {
    val forecast = page.forecast
    val accounts = forecast.accounts
    val negative =
        accounts
            .mapNotNull { account ->
                val date = account.negativeDate ?: return@mapNotNull null
                val balance = account.points.firstOrNull { it.date == date }?.balance ?: account.lowest.balance
                Risk(account, date, balance, true, date == forecast.from, account.startBalance < 0)
            }.sortedBy { it.date }
    val underLimit =
        accounts
            .mapNotNull { account ->
                val warning = account.warning
                if (warning == null || account.negativeDate != null) return@mapNotNull null
                Risk(
                    account,
                    warning.date,
                    warning.balance,
                    false,
                    warning.date == forecast.from,
                    account.startBalance < warning.limit,
                )
            }.sortedBy { it.date }
    val uncounted =
        forecast.unassigned.map { row ->
            val bills = forecast.items.count { it.accountId == null && it.source == "bill" && it.currency == row.currency }
            Uncounted(
                row.currency,
                bills,
                (row.count - bills).coerceAtLeast(0),
                row.outflow,
                row.inflow,
                accounts.filter { it.currency == row.currency },
            )
        }
    val withoutBalance = accounts.filter { !it.hasBalance }
    val noBalances = withoutBalance.size == accounts.size
    val unprojected = forecast.unprojectedBills.noDueDate + forecast.unprojectedBills.noAmount
    val tone =
        when {
            negative.isNotEmpty() -> AnswerTone.DANGER
            underLimit.isNotEmpty() -> AnswerTone.WARN
            noBalances -> AnswerTone.UNKNOWN
            uncounted.isNotEmpty() || unprojected > 0 || withoutBalance.isNotEmpty() -> AnswerTone.INCOMPLETE
            else -> AnswerTone.OK
        }
    return Answer(
        tone,
        negative + underLimit,
        uncounted,
        page.suggestedRecurring,
        unprojected,
        if (noBalances) emptyList() else withoutBalance,
        accounts.any { (it.threshold ?: 0L) != 0L },
    )
}

/** Accounts that something happens to, the ones at risk first, and the quiet rest. */
data class AccountGroups(
    val changing: List<ForecastAccount>,
    val quiet: List<ForecastAccount>,
)

fun accountGroups(forecast: Forecast): AccountGroups {
    val moving = forecast.items.map { it.accountId }.toSet()
    val (changing, quiet) = forecast.accounts.partition { it.warning != null || it.accountId in moving }
    return AccountGroups(
        changing.sortedBy {
            when {
                it.negativeDate != null -> 0
                it.warning != null -> 1
                else -> 2
            }
        },
        quiet,
    )
}

/** One line of "Coming up". */
data class ComingRow(
    val date: String,
    val label: String,
    val accountId: String?,
    val amount: Long,
    val currency: String,
    /** "bill", "planned" or "recurring". */
    val source: String,
    val ref: String? = null,
    /** The planned payment behind the line, which can be edited and deleted. */
    val planned: ForecastPlanned? = null,
)

data class ComingUp(
    val rows: List<ComingRow>,
    /** Planned payments after the period. */
    val later: List<ComingRow>,
    /** Planned payments whose date has passed; they no longer count. */
    val past: List<ComingRow>,
)

private fun ForecastPlanned.row() = ComingRow(date, label, accountId, amount, currency, "planned", id, this)

fun comingUp(
    items: List<ForecastItem>,
    planned: List<ForecastPlanned>,
): ComingUp {
    val byId = planned.associateBy { it.id }
    val rows =
        items
            .map { item ->
                val own = if (item.source == "planned") byId[item.ref] else null
                ComingRow(
                    own?.date ?: item.date,
                    item.label,
                    item.accountId,
                    item.amount,
                    item.currency,
                    item.source,
                    item.ref,
                    own,
                )
            }.sortedBy { it.date }
    val shown = rows.mapNotNull { it.planned?.id }.toSet()
    return ComingUp(
        rows,
        planned.filter { !it.over && it.id !in shown }.map { it.row() },
        planned.filter { it.over }.map { it.row() },
    )
}

/** Planned items are signed: negative is an expense. */
fun plannedDirection(amount: Long): String = if (amount > 0) "income" else "expense"

fun plannedFields(
    id: String?,
    label: String,
    date: String,
    direction: String,
    amount: String,
    accountId: String,
    currency: String,
): Map<String, String?> =
    linkedMapOf(
        "id" to id,
        "label" to label.trim(),
        "date" to date,
        "direction" to direction,
        "amount" to amount.trim(),
        "accountId" to accountId,
        // The web disables the currency field when an account is chosen, so it is not sent then.
        "currency" to if (accountId.isEmpty()) currency.trim().uppercase() else null,
    )

fun settingsFields(
    accountId: String,
    threshold: String,
    defaultPayment: Boolean,
): Map<String, String?> =
    linkedMapOf(
        "accountId" to accountId,
        "threshold" to threshold.trim(),
        "defaultPayment" to if (defaultPayment) "on" else null,
    )

fun Map<String, String?>.toFormBody(): FormBody = FormBody().also { form -> forEach { (name, value) -> form.set(name, value) } }
