package ch.orellbuehler.kept.ui.recurring

import ch.orellbuehler.kept.FormBody
import ch.orellbuehler.kept.model.RecurringSeries

val cadences = listOf("weekly", "monthly", "quarterly", "yearly")

/** The series of each status, in the order the page lists them. */
data class RecurringGroups(
    val suggested: List<RecurringSeries>,
    val confirmed: List<RecurringSeries>,
    val dismissed: List<RecurringSeries>,
) {
    val moneyOut: List<RecurringSeries> get() = confirmed.filter { it.amount < 0 }
    val moneyIn: List<RecurringSeries> get() = confirmed.filter { it.amount >= 0 }
}

fun groupSeries(series: List<RecurringSeries>): RecurringGroups =
    RecurringGroups(
        suggested = series.filter { it.status == "suggested" },
        confirmed = series.filter { it.status == "confirmed" },
        dismissed = series.filter { it.status == "dismissed" },
    )

/** Whether to ask for a cancel-by date: for what the user pays, on a server that knows such dates. */
fun asksCancelBy(
    series: RecurringSeries,
    cancelByDays: Int?,
): Boolean = cancelByDays != null && (series.amount < 0 || series.cancelBy != null)

/** The date is near enough for a warning: the reminder is out and it has not passed. */
fun cancelSoon(
    series: RecurringSeries,
    cancelByDays: Int?,
): Boolean = series.cancelInDays != null && series.cancelInDays in 0..(cancelByDays ?: 0)

/**
 * The fields of the web's edit form; the amount is shown without its sign, the series keeps its direction.
 * [cancelBy] is blank for none and null when it was not asked for, which keeps the stored one.
 */
fun editFields(
    id: String,
    name: String,
    cadence: String,
    amount: String,
    cancelBy: String?,
): Map<String, String?> =
    linkedMapOf(
        "id" to id,
        "name" to name.trim(),
        "cadence" to cadence,
        "amount" to amount.trim(),
    ).also { if (cancelBy != null) it["cancelBy"] = cancelBy }

fun idFields(id: String): Map<String, String?> = linkedMapOf("id" to id)

fun Map<String, String?>.toFormBody(): FormBody = FormBody().also { form -> forEach { (name, value) -> form.set(name, value) } }
