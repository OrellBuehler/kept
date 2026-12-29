package ch.orellbuehler.kept.ui.budgets

import ch.orellbuehler.kept.FormBody
import ch.orellbuehler.kept.model.BudgetCategory
import ch.orellbuehler.kept.model.BudgetReport
import ch.orellbuehler.kept.model.BudgetRow
import ch.orellbuehler.kept.model.BudgetUnbudgetedRow
import ch.orellbuehler.kept.ui.payments.monthCategoryRoute
import ch.orellbuehler.kept.ui.payments.monthRange
import ch.orellbuehler.kept.ui.payments.paymentsRoute

const val MONTH = "month"
const val YEAR = "year"

/** The share of a budget that is spent, 0..100, like the web's progress bar. */
fun budgetPercent(
    spent: Long,
    budget: Long,
): Int {
    if (budget <= 0) return 0
    return Math.round(spent.toDouble() / budget * 100).toInt().coerceIn(0, 100)
}

/** The budgets closest to or furthest over their limit first. */
fun closestToLimit(rows: List<BudgetRow>): List<BudgetRow> =
    rows.sortedByDescending { if (it.budget > 0) it.spent.toDouble() / it.budget else 0.0 }

fun budgetRowName(
    category: String,
    parent: String?,
): String = if (parent == null) category else "$parent / $category"

/** The first expense category without a budget in this currency (in any when [currency] is blank), for a new one. */
fun unusedCategory(
    report: BudgetReport,
    categories: List<BudgetCategory>,
    currency: String,
): String? {
    val used =
        report.currencies
            .filter { currency.isBlank() || it.currency == currency }
            .flatMap { group -> (group.rows + group.yearly?.rows.orEmpty()).map { it.categoryId } }
            .toSet()
    return categories.firstOrNull { it.id !in used }?.id
}

/** "Parent / Child" for a subcategory, the name otherwise. */
fun budgetCategoryLabel(
    category: BudgetCategory,
    all: List<BudgetCategory>,
): String {
    val parent = category.parentId?.let { id -> all.firstOrNull { it.id == id } }
    return if (parent != null) "${parent.name} / ${category.name}" else category.name
}

/** Whether the server knows yearly budgets. Without any budget there is no telling, so they are offered. */
fun hasPeriods(report: BudgetReport): Boolean = report.currencies.isEmpty() || report.currencies.any { it.yearly != null }

/** The subcategories a monthly budget leaves out because they have one of the [yearly] budgets. */
fun leftOut(
    row: BudgetRow,
    yearly: List<BudgetRow>,
): String =
    if (row.parentName != null) "" else yearly.filter { it.parentName == row.categoryName }.joinToString(", ") { it.categoryName }

/** The payments a budget's figure counted: of the month, or from January to its end. */
fun budgetRoute(
    row: BudgetRow,
    currency: String,
    month: String,
    period: String,
): String? {
    val (from, to) = monthRange(month) ?: return null
    return paymentsRoute(row.categoryId, currency, if (period == YEAR) month.take(4) + "-01-01" else from, to)
}

/** Without a parent the row's figure is the category alone: its subcategories have rows of their own. */
fun unbudgetedRoute(
    row: BudgetUnbudgetedRow,
    currency: String,
    month: String,
): String? = monthCategoryRoute(row.categoryId, currency, month, direct = row.parentName == null)

fun expenseCategories(all: List<BudgetCategory>): List<BudgetCategory> = all.filter { it.kind == "expense" }

/** The query of the page: the month, and the basis once the user chose one. */
fun budgetsQuery(
    month: String?,
    basis: String?,
): Map<String, String> =
    buildMap {
        if (!month.isNullOrBlank()) put("month", month)
        if (!basis.isNullOrBlank()) put("basis", basis)
    }

/** The fields of the web's budget form; [id] is set when editing. A null value is not sent. */
fun budgetFields(
    id: String?,
    categoryId: String,
    currency: String,
    amount: String,
    /** Null for a server that only knows monthly budgets. */
    period: String?,
): Map<String, String?> =
    linkedMapOf(
        "id" to id,
        "categoryId" to categoryId,
        "currency" to currency.trim().uppercase(),
        "amount" to amount.trim(),
        "period" to period,
    )

fun Map<String, String?>.toFormBody(): FormBody = FormBody().also { form -> forEach { (name, value) -> form.set(name, value) } }
