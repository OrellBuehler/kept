package ch.orellbuehler.kept.ui.payments

import androidx.annotation.StringRes
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.ApiJson
import ch.orellbuehler.kept.model.PaymentsCategorized
import ch.orellbuehler.kept.model.PaymentsCategory
import ch.orellbuehler.kept.model.PaymentsTotal
import ch.orellbuehler.kept.model.PaymentsTx
import ch.orellbuehler.kept.ui.nav.Routes
import kotlinx.serialization.SerializationException
import java.time.YearMonth
import java.time.format.DateTimeParseException

/** The sorts the server offers, with the direction each starts in (names A to Z, dates and amounts newest and largest first). */
enum class PaymentsSort(
    val param: String,
    val defaultDescending: Boolean,
) {
    DATE("date", true),
    AMOUNT("amount", true),
    COUNTERPARTY("counterparty", false),
    ACCOUNT("account", false),
}

/** Value of the category choice that stands for "no category" (not an id, so it never clashes with one). */
const val UNCATEGORIZED = "uncategorized"

/** Rows in one card when they are not grouped by day: few enough to draw at once. */
private const val UNSORTED_GROUP = 25

/** What the list asks the page for: filters and sort, as the web reads them from its query string. */
data class PaymentsQuery(
    val accountIds: List<String> = emptyList(),
    /** A category id, or empty for any. */
    val category: String = "",
    val uncategorized: Boolean = false,
    val from: String = "",
    val to: String = "",
    val q: String = "",
    val min: String = "",
    val max: String = "",
    /** Amounts without sign, for money in and out alike. */
    val atLeast: String = "",
    val atMost: String = "",
    /** "all", "in" or "out". */
    val direction: String = "all",
    /** A currency code, or empty for any. */
    val currency: String = "",
    /** The category without its subcategories; only with [category]. */
    val direct: Boolean = false,
    /** False leaves out transfers between own accounts. */
    val transfers: Boolean = true,
    val sort: PaymentsSort = PaymentsSort.DATE,
    val descending: Boolean = true,
) {
    /** Number of filters in effect (the search text counts); the sort is not a filter. */
    val filterCount: Int
        get() =
            listOf(
                accountIds.isNotEmpty(),
                category.isNotBlank() || uncategorized,
                from.isNotBlank(),
                to.isNotBlank(),
                q.isNotBlank(),
                min.isNotBlank(),
                max.isNotBlank(),
                atLeast.isNotBlank(),
                atMost.isNotBlank(),
                direction != "all",
                currency.isNotBlank(),
                direct,
                !transfers,
            ).count { it }

    val hasFilters: Boolean get() = filterCount > 0

    val defaultSort: Boolean get() = sort == PaymentsSort.DATE && descending

    /** Without filters, but with the same sort. */
    fun cleared(): PaymentsQuery = PaymentsQuery(sort = sort, descending = descending)

    /** Picks a sort and starts it in its natural direction. */
    fun sortedBy(next: PaymentsSort): PaymentsQuery = copy(sort = next, descending = next.defaultDescending)

    /** Blank filters are left out, like the web's form leaves them; the accounts are one comma-separated value. */
    fun toParams(): Map<String, String> =
        buildMap {
            if (accountIds.isNotEmpty()) put("account", accountIds.joinToString(","))
            if (category.isNotBlank()) {
                put("category", category.trim())
                if (direct) put("direct", "true")
            } else if (uncategorized) {
                put("uncategorized", "true")
            }
            if (from.isNotBlank()) put("from", from.trim())
            if (to.isNotBlank()) put("to", to.trim())
            if (q.isNotBlank()) put("q", q.trim())
            if (min.isNotBlank()) put("min", min.trim())
            if (max.isNotBlank()) put("max", max.trim())
            if (atLeast.isNotBlank()) put("atLeast", atLeast.trim())
            if (atMost.isNotBlank()) put("atMost", atMost.trim())
            if (direction != "all") put("direction", direction)
            if (currency.isNotBlank()) put("currency", currency)
            if (!transfers) put("transfers", "false")
            put("sort", sort.param)
            put("order", if (descending) "desc" else "asc")
        }
}

/** The value the category dropdown shows for the query: an id, [UNCATEGORIZED], or empty for any. */
fun categoryChoice(query: PaymentsQuery): String = if (query.uncategorized && query.category.isBlank()) UNCATEGORIZED else query.category

/** "Without subcategories" goes with the category it was asked for, so another choice drops it. */
fun PaymentsQuery.withCategoryChoice(value: String): PaymentsQuery =
    if (value == UNCATEGORIZED) {
        copy(category = "", uncategorized = true, direct = false)
    } else {
        copy(category = value, uncategorized = false, direct = direct && value == category)
    }

/** What the totals say about transfers between own accounts, which depends on the filters. */
@StringRes
fun totalsNote(query: PaymentsQuery): Int =
    when {
        query.uncategorized -> R.string.payments_totals_note_uncategorized
        query.transfers -> R.string.payments_totals_note
        else -> R.string.payments_totals_note_no_transfers
    }

/** The sort choices of the filters, worded as the web words them. */
enum class PaymentsOrder(
    val sort: PaymentsSort,
    val descending: Boolean,
    @param:StringRes val label: Int,
) {
    NEWEST(PaymentsSort.DATE, true, R.string.payments_order_newest),
    OLDEST(PaymentsSort.DATE, false, R.string.payments_order_oldest),
    HIGHEST(PaymentsSort.AMOUNT, true, R.string.payments_order_highest),
    LOWEST(PaymentsSort.AMOUNT, false, R.string.payments_order_lowest),
    NAME(PaymentsSort.COUNTERPARTY, false, R.string.payments_order_name),
    NAME_REVERSED(PaymentsSort.COUNTERPARTY, true, R.string.payments_order_name_reversed),
    ACCOUNT(PaymentsSort.ACCOUNT, false, R.string.payments_order_account),
    ACCOUNT_REVERSED(PaymentsSort.ACCOUNT, true, R.string.payments_order_account_reversed),
}

fun orderOf(query: PaymentsQuery): PaymentsOrder =
    PaymentsOrder.entries.first { it.sort == query.sort && it.descending == query.descending }

fun PaymentsQuery.ordered(order: PaymentsOrder): PaymentsQuery = copy(sort = order.sort, descending = order.descending)

/** A date range the filters set with one tap. */
enum class DatePreset(
    @param:StringRes val label: Int,
) {
    THIS_MONTH(R.string.payments_preset_this_month),
    LAST_MONTH(R.string.payments_preset_last_month),
    THIS_YEAR(R.string.payments_preset_this_year),
}

/** The first and last day of the preset, seen from [today]; null when [today] is no date. */
fun presetRange(
    preset: DatePreset,
    today: String,
): Pair<String, String>? {
    if (monthRange(today.take(7)) == null) return null
    val month = YearMonth.parse(today.take(7))
    return when (preset) {
        DatePreset.THIS_MONTH -> monthRange(month.toString())
        DatePreset.LAST_MONTH -> monthRange(month.minusMonths(1).toString())
        DatePreset.THIS_YEAR -> "${month.year}-01-01" to "${month.year}-12-31"
    }
}

/** The figures to show: without the transfers between own accounts, when the server says how much they are. */
fun withoutTransfers(total: PaymentsTotal): PaymentsTotal {
    val transfers = total.transfers?.takeIf { it.count > 0 } ?: return total
    return total.copy(inflow = total.inflow - transfers.inflow, outflow = total.outflow - transfers.outflow)
}

/** How many transfers between own accounts [withoutTransfers] leaves out. */
fun transfersLeftOut(totals: List<PaymentsTotal>): Int = totals.sumOf { it.transfers?.count ?: 0 }

/** Whether [totalsNote] still says something: always for older servers, else only when the query excludes transfers. */
fun showsTotalsNote(
    totals: List<PaymentsTotal>,
    query: PaymentsQuery,
): Boolean = totals.all { it.transfers == null } || query.uncategorized || !query.transfers

/** Counterparty, else description: what a row is called. Null when there is neither. */
fun paymentTitle(tx: PaymentsTx): String? = tx.counterpartyName?.takeIf { it.isNotBlank() } ?: tx.description?.takeIf { it.isNotBlank() }

/** Rows shown together: the payments of one [day], or without a day when the list is not sorted by date. */
data class PaymentGroup(
    val day: String?,
    val items: List<PaymentsTx>,
)

fun paymentGroups(
    items: List<PaymentsTx>,
    byDay: Boolean,
): List<PaymentGroup> =
    if (byDay) {
        items.groupBy { it.bookingDate }.map { (day, rows) -> PaymentGroup(day, rows) }
    } else {
        items.chunked(UNSORTED_GROUP).map { PaymentGroup(null, it) }
    }

/** A category with the text the dropdown shows: subcategories are listed under their parent as "Parent / Child". */
data class CategoryOption(
    val id: String,
    val label: String,
)

fun categoryOptions(categories: List<PaymentsCategory>): List<CategoryOption> {
    val byParent = categories.groupBy { it.parentId }
    val ids = categories.map { it.id }.toSet()
    // A category whose parent is unknown is listed at the top level rather than dropped.
    val roots = categories.filter { it.parentId == null || it.parentId !in ids }.sortedBy { it.name.lowercase() }
    return roots.flatMap { root ->
        listOf(CategoryOption(root.id, root.name)) +
            byParent[root.id].orEmpty().sortedBy { it.name.lowercase() }.map { CategoryOption(it.id, "${root.name} / ${it.name}") }
    }
}

/** The name of a category for a chip, in the same form as the dropdown. */
fun categoryLabel(
    id: String,
    categories: List<PaymentsCategory>,
): String = categoryOptions(categories).firstOrNull { it.id == id }?.label ?: categories.firstOrNull { it.id == id }?.name.orEmpty()

/** Adds the account to the selection or removes it. */
fun List<String>.toggled(id: String): List<String> = if (id in this) this - id else this + id

/** Where a tap on an upcoming payment leads: its bill, or the recurring payments. */
fun upcomingRoute(
    source: String,
    ref: String?,
): String? =
    when (source) {
        "bill" -> ref?.let { Routes.bill(it) }
        "recurring" -> Routes.RECURRING
        else -> null
    }

@StringRes
fun upcomingSourceLabel(source: String): Int =
    when (source) {
        "bill" -> R.string.payments_source_bill
        "recurring" -> R.string.payments_source_recurring
        else -> R.string.payments_source_planned
    }

/** The fields of `categorize`: `transactionId` once per payment; an empty `categoryId` clears their category. */
fun categorizeFields(
    ids: List<String>,
    categoryId: String?,
): List<Pair<String, String>> = ids.map { "transactionId" to it } + ("categoryId" to categoryId.orEmpty())

/** How many payments `categorize` changed; null when the answer cannot be read. */
fun categorizedCount(json: String): Int? =
    try {
        ApiJson.decodeFromString<PaymentsCategorized>(json).categorized
    } catch (e: SerializationException) {
        // The categories are saved either way; there is just no count to show.
        null
    }

/** The route to the list behind a figure of another screen, with the query of the web's link. */
fun paymentsRoute(
    /** Null for the payments without a category. */
    category: String?,
    /** Null where the figure spans currencies. */
    currency: String?,
    from: String,
    to: String,
    direction: String? = null,
    /** Only the category itself, for a figure without its subcategories. */
    direct: Boolean = false,
): String {
    val params =
        buildList {
            if (category == null) {
                // This list leaves transfers out already.
                add("uncategorized=true")
            } else {
                add("category=$category")
                add("transfers=false")
            }
            if (direct) add("direct=true")
            if (currency != null) add("currency=$currency")
            if (direction != null) add("direction=$direction")
            add("from=$from")
            add("to=$to")
        }
    return Routes.paymentsFiltered(params.joinToString("&"))
}

/** The query a [paymentsRoute] carries, as the list asks for it. */
fun linkedQuery(filter: String): PaymentsQuery {
    val params = filter.split('&').associate { it.substringBefore('=') to it.substringAfter('=') }
    return PaymentsQuery(
        category = params["category"].orEmpty(),
        uncategorized = params["uncategorized"] == "true",
        from = params["from"].orEmpty(),
        to = params["to"].orEmpty(),
        direction = params["direction"] ?: "all",
        currency = params["currency"].orEmpty(),
        direct = params["direct"] == "true",
        transfers = params["transfers"] != "false",
    )
}

/** A category's figure for a month, on the dashboard and in Budgets; null when [month] is none. */
fun monthCategoryRoute(
    category: String?,
    currency: String,
    month: String,
    direct: Boolean = false,
): String? = monthRange(month)?.let { (from, to) -> paymentsRoute(category, currency, from, to, direct = direct) }

/** The dashboard's payments without a category, which count money out in any currency. */
fun monthUncategorizedRoute(month: String): String? =
    monthRange(month)?.let { (from, to) -> paymentsRoute(null, null, from, to, direction = "out") }

/** The first and last day of a "YYYY-MM" month; null when it is not one. */
fun monthRange(month: String): Pair<String, String>? =
    try {
        YearMonth.parse(month).let { it.atDay(1).toString() to it.atEndOfMonth().toString() }
    } catch (e: DateTimeParseException) {
        // The row then just leads nowhere.
        null
    }
