package ch.orellbuehler.kept.ui.accounts

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.AccountDetailPage
import ch.orellbuehler.kept.model.AccountDetailTx
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.components.AmountField
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.AmountTone
import ch.orellbuehler.kept.ui.components.Choice
import ch.orellbuehler.kept.ui.components.ChoiceField
import ch.orellbuehler.kept.ui.components.ConfirmDialog
import ch.orellbuehler.kept.ui.components.FormSheet
import ch.orellbuehler.kept.ui.components.FormTextField

/** The parts of a split payment below its category, or the button that starts a split. */
@Composable
internal fun TransactionSplit(
    page: AccountDetailPage,
    tx: AccountDetailTx,
    vm: AccountViewModel,
    busy: Boolean,
    errors: Map<String, String>,
) {
    val splits = tx.splits ?: return
    val offered = offersSplit(page, tx)
    var editing by remember(tx.id) { mutableStateOf(false) }
    var removing by remember(tx.id) { mutableStateOf(false) }
    var refusal by remember(tx.id) { mutableStateOf<String?>(null) }

    fun edit() {
        vm.clearFormErrors()
        refusal = null
        editing = true
    }

    if (splits.isNotEmpty()) {
        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Text(
                stringResource(R.string.split_title),
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.semantics { heading() },
            )
            val none = stringResource(R.string.split_no_category)
            val main = page.categories.firstOrNull { it.id == tx.categoryId }
            val mainName = main?.let { categoryLabel(it, page.categories) } ?: none
            PartRow(stringResource(R.string.split_rest_part, mainName), null, splitRest(tx), page.account.currency)
            splits.forEach { part ->
                val category = page.categories.firstOrNull { it.id == part.categoryId }
                val name = category?.let { categoryLabel(it, page.categories) } ?: part.categoryName ?: none
                PartRow(name, part.note, part.amount, page.account.currency)
            }
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                if (offered) {
                    val change = stringResource(R.string.split_change_label)
                    TextButton(onClick = ::edit, enabled = !busy, modifier = Modifier.semantics { contentDescription = change }) {
                        Text(stringResource(R.string.split_change))
                    }
                }
                TextButton(onClick = { removing = true }, enabled = !busy) { Text(stringResource(R.string.split_remove)) }
            }
            if (!editing) refusal?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
        }
    } else if (offered) {
        TextButton(onClick = ::edit, enabled = !busy) { Text(stringResource(R.string.split_title)) }
    }

    if (removing) {
        ConfirmDialog(
            title = stringResource(R.string.split_remove_title),
            text = stringResource(R.string.split_remove_text),
            confirmLabel = stringResource(R.string.split_remove),
            onConfirm = {
                refusal = null
                vm.setSplits(tx.id, emptyList(), onRefused = { refusal = it })
            },
            onDismiss = { removing = false },
        )
    }
    if (editing) {
        SplitSheet(
            page = page,
            tx = tx,
            busy = busy,
            error =
                errors.values
                    .distinct()
                    .joinToString(" ")
                    .ifEmpty { refusal.orEmpty() },
            onDismiss = {
                editing = false
                refusal = null
                vm.clearFormErrors()
            },
            onSave = { rows ->
                refusal = null
                vm.setSplits(tx.id, rows, onRefused = { refusal = it }) { editing = false }
            },
        )
    }
}

@Composable
private fun PartRow(
    name: String,
    note: String?,
    amount: Long,
    currency: String,
) {
    Row(
        Modifier.fillMaxWidth().semantics(mergeDescendants = true) {},
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Column(Modifier.weight(1f)) {
            Text(name, style = MaterialTheme.typography.bodyMedium)
            if (!note.isNullOrBlank()) {
                Text(note, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        AmountText(amount, currency, tone = AmountTone.SIGNED, showPlus = true, style = MaterialTheme.typography.bodyMedium)
    }
}

private data class EditorRow(
    val values: SplitRow,
    val noteOpen: Boolean = values.note.isNotEmpty(),
)

@Composable
private fun SplitSheet(
    page: AccountDetailPage,
    tx: AccountDetailTx,
    busy: Boolean,
    error: String,
    onDismiss: () -> Unit,
    onSave: (List<SplitRow>) -> Unit,
) {
    val currency = page.account.currency
    var editor by remember { mutableStateOf(splitRows(tx, currency).map { EditorRow(it) }) }
    var tried by remember { mutableStateOf(false) }
    val rows = editor.map { it.values }
    val check = checkSplit(tx.amount, tx.categoryId, rows, currency)
    val ordered = remember(page.categories) { orderedCategories(page.categories) }

    fun change(
        index: Int,
        row: EditorRow,
    ) {
        editor = editor.toMutableList().also { it[index] = row }
    }

    FormSheet(
        title = stringResource(R.string.split_title),
        onDismiss = onDismiss,
        onSubmit = {
            tried = true
            if (canSaveSplit(check, rows)) onSave(rows)
        },
        busy = busy,
        error = error,
        submitLabel = stringResource(R.string.split_save),
    ) {
        editor.forEachIndexed { index, row ->
            SplitPartFields(
                number = index + 1,
                row = row,
                currency = currency,
                options =
                    categoriesForRow(ordered, tx.categoryId, rows, index).map { Choice(it.id, categoryLabel(it, page.categories)) },
                errors = if (tried) splitRowErrors(check, rows, index) else SplitRowErrors(),
                onChange = { change(index, it) },
                onRemove = { editor = editor.filterIndexed { i, _ -> i != index } },
            )
        }
        if (canAddSplitRow(page.categories, tx.categoryId, rows)) {
            TextButton(onClick = { editor = editor + EditorRow(SplitRow()) }) {
                Icon(Icons.Outlined.Add, contentDescription = null)
                Text(stringResource(R.string.split_add_part))
            }
        }
        RestLine(page, tx, check.rest)
    }
}

@Composable
private fun SplitPartFields(
    number: Int,
    row: EditorRow,
    currency: String,
    options: List<Choice>,
    errors: SplitRowErrors,
    onChange: (EditorRow) -> Unit,
    onRemove: () -> Unit,
) {
    val values = row.values
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(
                stringResource(R.string.split_part, number),
                style = MaterialTheme.typography.titleSmall,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f).semantics { heading() },
            )
            IconButton(onClick = onRemove) {
                Icon(Icons.Outlined.Close, contentDescription = stringResource(R.string.split_remove_part, number))
            }
        }
        ChoiceField(
            label = stringResource(R.string.accounts_category),
            options = options,
            selected = values.categoryId,
            onSelect = { onChange(row.copy(values = values.copy(categoryId = it))) },
            modifier = Modifier.fillMaxWidth(),
            error =
                when (errors.category) {
                    SplitCategoryError.MISSING -> stringResource(R.string.split_error_category)
                    SplitCategoryError.TAKEN -> stringResource(R.string.split_error_category_taken)
                    null -> null
                },
        )
        AmountField(
            label = stringResource(R.string.split_amount),
            value = values.amount,
            onValueChange = { onChange(row.copy(values = values.copy(amount = it))) },
            error =
                when (errors.amount) {
                    SplitAmountError.NOT_POSITIVE -> stringResource(R.string.split_error_amount_zero)
                    SplitAmountError.INVALID -> stringResource(R.string.split_error_amount_invalid)
                    SplitAmountError.OUT_OF_RANGE -> stringResource(R.string.split_error_amount_range)
                    null -> null
                },
            currency = currency,
        )
        if (row.noteOpen) {
            FormTextField(
                label = stringResource(R.string.split_note),
                value = values.note,
                onValueChange = { onChange(row.copy(values = values.copy(note = it.take(MAX_SPLIT_NOTE)))) },
                capitalization = KeyboardCapitalization.Sentences,
                autoCorrect = true,
            )
        } else {
            TextButton(onClick = { onChange(row.copy(noteOpen = true)) }) { Text(stringResource(R.string.split_add_note)) }
        }
    }
}

@Composable
private fun RestLine(
    page: AccountDetailPage,
    tx: AccountDetailTx,
    rest: Long,
) {
    val main = page.categories.firstOrNull { it.id == tx.categoryId }
    val money = LocalFormats.current.money(rest, page.account.currency)
    Text(
        when {
            rest < 0 -> stringResource(R.string.split_too_much)
            rest == 0L -> stringResource(R.string.split_used_up)
            main != null -> stringResource(R.string.split_stays_in, money, categoryLabel(main, page.categories))
            else -> stringResource(R.string.split_stays_uncategorised, money)
        },
        style = MaterialTheme.typography.bodyMedium,
        color = if (rest > 0) MaterialTheme.colorScheme.onSurface else MaterialTheme.colorScheme.error,
        modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
    )
}
