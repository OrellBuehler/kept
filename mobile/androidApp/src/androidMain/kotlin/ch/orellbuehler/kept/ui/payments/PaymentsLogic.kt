package ch.orellbuehler.kept.ui.payments

import ch.orellbuehler.kept.model.PaymentsCategory
import ch.orellbuehler.kept.model.PaymentsTx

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

/** What the list asks the page for: filters, sort and page, as the web reads them from its query string. */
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
    /** "all", "in" or "out". */
    val direction: String = "all",
    val sort: PaymentsSort = PaymentsSort.DATE,
    val descending: Boolean = true,
    val page: Int = 1,
) {
    /** Number of filters in effect (the search text counts); sort and page are not filters. */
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
                direction != "all",
            ).count { it }

    val hasFilters: Boolean get() = filterCount > 0

    /** Without filters, but with the same sort. */
    fun cleared(): PaymentsQuery = PaymentsQuery(sort = sort, descending = descending)

    /** Picks a sort and starts it in its natural direction. */
    fun sortedBy(next: PaymentsSort): PaymentsQuery = copy(sort = next, descending = next.defaultDescending, page = 1)

    /** Blank filters and the first page are left out, like the web's form leaves them; the accounts are one comma-separated value. */
    fun toParams(): Map<String, String> =
        buildMap {
            if (accountIds.isNotEmpty()) put("account", accountIds.joinToString(","))
            if (category.isNotBlank()) {
                put("category", category.trim())
            } else if (uncategorized) {
                put("uncategorized", "true")
            }
            if (from.isNotBlank()) put("from", from.trim())
            if (to.isNotBlank()) put("to", to.trim())
            if (q.isNotBlank()) put("q", q.trim())
            if (min.isNotBlank()) put("min", min.trim())
            if (max.isNotBlank()) put("max", max.trim())
            if (direction != "all") put("direction", direction)
            put("sort", sort.param)
            put("order", if (descending) "desc" else "asc")
            if (page > 1) put("page", page.toString())
        }
}

/** The value the category dropdown shows for the query: an id, [UNCATEGORIZED], or empty for any. */
fun categoryChoice(query: PaymentsQuery): String = if (query.uncategorized && query.category.isBlank()) UNCATEGORIZED else query.category

fun PaymentsQuery.withCategoryChoice(value: String): PaymentsQuery =
    if (value == UNCATEGORIZED) copy(category = "", uncategorized = true) else copy(category = value, uncategorized = false)

/** Counterparty, else description: what a row is called. Null when there is neither. */
fun paymentTitle(tx: PaymentsTx): String? = tx.counterpartyName?.takeIf { it.isNotBlank() } ?: tx.description?.takeIf { it.isNotBlank() }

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
