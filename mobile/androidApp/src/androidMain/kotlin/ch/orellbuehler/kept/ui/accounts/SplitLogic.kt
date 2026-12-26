package ch.orellbuehler.kept.ui.accounts

import ch.orellbuehler.kept.Amounts
import ch.orellbuehler.kept.FormBody
import ch.orellbuehler.kept.model.AccountDetailCategory
import ch.orellbuehler.kept.model.AccountDetailPage
import ch.orellbuehler.kept.model.AccountDetailTx
import kotlin.math.abs

/** `MAX_SPLIT_PARTS` and `MAX_SPLIT_NOTE` of `src/lib/ledger-types.ts`. */
const val MAX_SPLIT_PARTS = 20
const val MAX_SPLIT_NOTE = 100

/** One part as typed into the editor. */
data class SplitRow(
    val categoryId: String = "",
    val amount: String = "",
    val note: String = "",
)

enum class SplitCategoryError { MISSING, TAKEN }

enum class SplitAmountError { NOT_POSITIVE, INVALID, OUT_OF_RANGE }

data class SplitRowErrors(
    val category: SplitCategoryError? = null,
    val amount: SplitAmountError? = null,
)

/**
 * [rest] is what stays under the payment's own category, without sign; 0 or less when the parts use it up.
 * [rows] is in the order of the typed rows, [filled] counts the ones the server would keep.
 */
data class SplitCheck(
    val rest: Long,
    val rows: List<SplitRowErrors>,
    val filled: Int,
)

fun isBlankRow(row: SplitRow): Boolean = row.categoryId.isEmpty() && row.amount.isBlank() && row.note.isBlank()

private val amountShape = Regex("[+-]?\\d+([.,]\\d+)?")

private fun amountError(
    text: String,
    value: Long?,
): SplitAmountError? =
    when {
        value != null -> if (value > 0) null else SplitAmountError.NOT_POSITIVE
        amountShape.matches(text.filterNot { it.isWhitespace() || it == '\'' || it == '’' }) -> SplitAmountError.OUT_OF_RANGE
        else -> SplitAmountError.INVALID
    }

/** The server checks the same again; this is only so that a message sits at its row. */
fun checkSplit(
    paymentAmount: Long,
    mainCategoryId: String?,
    rows: List<SplitRow>,
    currency: String,
): SplitCheck {
    var rest = abs(paymentAmount)
    var filled = 0
    val used = mutableSetOf(mainCategoryId.orEmpty())
    val errors =
        rows.map { row ->
            if (isBlankRow(row)) return@map SplitRowErrors()
            filled++
            val category =
                when {
                    row.categoryId.isEmpty() -> SplitCategoryError.MISSING
                    row.categoryId in used -> SplitCategoryError.TAKEN
                    else -> null
                }
            used += row.categoryId
            val value = Amounts.parse(row.amount, currency)
            val amount = amountError(row.amount, value)
            if (amount == null && value != null) rest -= value
            SplitRowErrors(category, amount)
        }
    return SplitCheck(rest, errors, filled)
}

/** Categories a row can still take; its own choice stays listed. */
fun categoriesForRow(
    categories: List<AccountDetailCategory>,
    mainCategoryId: String?,
    rows: List<SplitRow>,
    index: Int,
): List<AccountDetailCategory> {
    val taken = rows.mapTo(mutableSetOf()) { it.categoryId }
    if (mainCategoryId != null) taken += mainCategoryId
    val own = rows.getOrNull(index)?.categoryId
    return categories.filter { it.id == own || it.id !in taken }
}

/** The errors to show at a row after a try to save; a blank row only has one when there is nothing else to save. */
fun splitRowErrors(
    check: SplitCheck,
    rows: List<SplitRow>,
    index: Int,
): SplitRowErrors =
    if (check.filled == 0 && isBlankRow(rows[index])) {
        SplitRowErrors(SplitCategoryError.MISSING, SplitAmountError.NOT_POSITIVE)
    } else {
        check.rows[index]
    }

/** No rows may be saved: that removes the split. */
fun canSaveSplit(
    check: SplitCheck,
    rows: List<SplitRow>,
): Boolean = (rows.isEmpty() || check.filled > 0) && check.rows.all { it == SplitRowErrors() } && check.rest > 0

fun canAddSplitRow(
    categories: List<AccountDetailCategory>,
    mainCategoryId: String?,
    rows: List<SplitRow>,
): Boolean = rows.size < MAX_SPLIT_PARTS && categories.any { c -> c.id != mainCategoryId && rows.none { it.categoryId == c.id } }

/** Whether this payment can be split, or its split changed. */
fun offersSplit(
    page: AccountDetailPage,
    tx: AccountDetailTx,
): Boolean =
    tx.splits != null &&
        tx.id !in page.ownTransferIds &&
        tx.transfer == null &&
        tx.source != "mirror" &&
        page.categories.any { it.id != tx.categoryId }

/** What stays of a split payment under its own category, signed like the payment. */
fun splitRest(tx: AccountDetailTx): Long = tx.amount - tx.splits.orEmpty().sumOf { it.amount }

/** The rows the editor opens with: the saved parts, or one empty row. */
fun splitRows(
    tx: AccountDetailTx,
    currency: String,
): List<SplitRow> =
    tx.splits
        .orEmpty()
        .map { SplitRow(it.categoryId.orEmpty(), Amounts.toInput(abs(it.amount), currency), it.note.orEmpty()) }
        .ifEmpty { listOf(SplitRow()) }

/** The repeated fields of `setSplits`: one of each per row, in row order, also when empty. */
fun splitFields(rows: List<SplitRow>): List<Pair<String, String>> =
    rows.flatMap { listOf("partCategoryId" to it.categoryId, "partAmount" to it.amount, "partNote" to it.note) }

fun splitForm(
    transactionId: String,
    rows: List<SplitRow>,
): FormBody = splitFields(rows).fold(FormBody().set("transactionId", transactionId)) { form, (name, value) -> form.add(name, value) }
