package ch.orellbuehler.kept.ui.accounts

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.StickyNote2
import androidx.compose.material.icons.outlined.FilterList
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.AccountDetailPage
import ch.orellbuehler.kept.model.AccountDetailTx
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.components.AmountField
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.AmountTone
import ch.orellbuehler.kept.ui.components.DateField
import ch.orellbuehler.kept.ui.components.FormSheet
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes
import ch.orellbuehler.kept.ui.theme.kept

/** The payments of the account: search and filters, then one card per day. */
internal fun LazyListScope.paymentSections(
    page: AccountDetailPage,
    query: TxQuery,
    vm: AccountViewModel,
    nav: Navigator,
    onDialog: (AccountDialog) -> Unit,
    onOpen: (String) -> Unit,
) {
    item(key = "payments") { PaymentsHeader(page, query, vm, nav, onDialog) }
    items(transactionsByDay(page.transactions.items), key = { "day-${it.first}" }) { (day, rows) ->
        DayCard(day, rows, page, onOpen)
    }
}

@Composable
private fun PaymentsHeader(
    page: AccountDetailPage,
    query: TxQuery,
    vm: AccountViewModel,
    nav: Navigator,
    onDialog: (AccountDialog) -> Unit,
) {
    val total = page.transactions.total
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(
            stringResource(R.string.accounts_transactions),
            style = MaterialTheme.typography.titleMedium,
            modifier = Modifier.padding(top = 8.dp).semantics { heading() },
        )
        if (!hasNoPayments(page)) SearchRow(query, vm, onFilters = { onDialog(AccountDialog.Filters) })
        page.filterErrors.values.flatten().forEach {
            Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
        }
        if (query.hasFilters) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    pluralStringResource(R.plurals.accounts_transactions_match, total, total),
                    modifier = Modifier.weight(1f),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                TextButton(onClick = { vm.applyFilters(TxQuery()) }) { Text(stringResource(R.string.accounts_clear_filters)) }
            }
        }
        if (total == 0) EmptyPayments(!hasNoPayments(page), nav, onAdd = { onDialog(AccountDialog.AddTransaction) })
    }
}

@Composable
private fun SearchRow(
    query: TxQuery,
    vm: AccountViewModel,
    onFilters: () -> Unit,
) {
    var text by remember(query.q) { mutableStateOf(query.q) }
    val others = query.filterCount
    Row(
        Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        OutlinedTextField(
            value = text,
            onValueChange = { text = it },
            modifier = Modifier.weight(1f),
            placeholder = { Text(stringResource(R.string.accounts_search_placeholder), maxLines = 1, overflow = TextOverflow.Ellipsis) },
            leadingIcon = { Icon(Icons.Outlined.Search, contentDescription = null) },
            singleLine = true,
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
            keyboardActions = KeyboardActions(onSearch = { if (text.trim() != query.q) vm.applyFilters(query.copy(q = text)) }),
        )
        IconButton(onClick = onFilters) {
            BadgedBox(badge = { if (others > 0) Badge { Text(others.toString()) } }) {
                Icon(Icons.Outlined.FilterList, contentDescription = stringResource(R.string.accounts_filters))
            }
        }
    }
}

@Composable
private fun EmptyPayments(
    filtered: Boolean,
    nav: Navigator,
    onAdd: () -> Unit,
) {
    SectionCard {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(
                stringResource(if (filtered) R.string.accounts_no_match_title else R.string.accounts_no_transactions_title),
                style = MaterialTheme.typography.titleSmall,
            )
            Text(
                stringResource(if (filtered) R.string.accounts_no_match_text else R.string.accounts_no_transactions_text),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            if (!filtered) {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Button(onClick = { nav.open(Routes.IMPORT) }) { Text(stringResource(R.string.accounts_import_statement)) }
                    OutlinedButton(onClick = onAdd) { Text(stringResource(R.string.accounts_add_by_hand_short)) }
                }
            }
        }
    }
}

@Composable
private fun DayCard(
    day: String,
    rows: List<AccountDetailTx>,
    page: AccountDetailPage,
    onOpen: (String) -> Unit,
) {
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Text(
            LocalFormats.current.date(day),
            modifier = Modifier.padding(horizontal = 16.dp).semantics { heading() },
            style = MaterialTheme.typography.labelLarge,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        SectionCard(contentPadding = false) {
            rows.forEachIndexed { index, tx ->
                if (index > 0) RowDivider()
                TransactionRow(tx, page) { onOpen(tx.id) }
            }
        }
    }
}

@Composable
private fun TransactionRow(
    tx: AccountDetailTx,
    page: AccountDetailPage,
    onClick: () -> Unit,
) {
    val title = transactionTitle(tx) ?: stringResource(R.string.accounts_no_description)
    val category = tx.categoryId?.let { id -> page.categories.firstOrNull { it.id == id } }?.name
    val transfer = tx.transfer
    val meta =
        if (transfer == null) {
            category ?: stringResource(R.string.accounts_uncategorized)
        } else {
            val peer =
                if (title == transfer.peerAccountName) {
                    stringResource(R.string.accounts_transfer)
                } else {
                    stringResource(
                        if (transfer.direction == "out") R.string.accounts_transfer_to else R.string.accounts_transfer_from,
                        transfer.peerAccountName,
                    )
                }
            listOfNotNull(peer, category).joinToString(" · ")
        }
    val splitCount = if (transfer == null) tx.splits.orEmpty().size else 0
    val receiptCount =
        page.receipts
            ?.get(tx.id)
            .orEmpty()
            .size
    val warning =
        when {
            transfer?.status == "needs_amount" -> R.string.accounts_needs_amount_pill
            tx.mirrorOf?.noBankCounterpart == true -> R.string.accounts_no_counterpart
            else -> null
        }
    Row(
        Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = 16.dp, vertical = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(
                    title,
                    style = MaterialTheme.typography.bodyLarge,
                    fontWeight = FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                if (receiptCount > 0) ReceiptClip(receiptCount)
                if (!tx.note.isNullOrBlank()) {
                    Icon(
                        Icons.AutoMirrored.Outlined.StickyNote2,
                        contentDescription = stringResource(R.string.accounts_has_note),
                        modifier = Modifier.size(14.dp),
                        tint = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
            CategoryLine(meta, splitCount)
            if (warning != null) {
                Text(stringResource(warning), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.kept.warning)
            }
        }
        AmountText(tx.amount, page.account.currency, tone = AmountTone.SIGNED, showPlus = true, style = MaterialTheme.typography.bodyLarge)
    }
}

/** Counterparty, else description: what a row is called. Null when there is neither. */
fun transactionTitle(tx: AccountDetailTx): String? =
    tx.counterpartyName?.takeIf { it.isNotBlank() } ?: tx.description?.takeIf { it.isNotBlank() }

/** From, to and the amount range of the payments. [plainAmounts] is false on a server that only knows signed limits. */
@Composable
internal fun FiltersSheet(
    initial: TxQuery,
    plainAmounts: Boolean,
    errors: Map<String, List<String>>,
    onDismiss: () -> Unit,
    onApply: (TxQuery) -> Unit,
    currency: String,
) {
    var draft by remember { mutableStateOf(initial) }
    FormSheet(
        title = stringResource(R.string.accounts_filters),
        onDismiss = onDismiss,
        onSubmit = { onApply(draft) },
        busy = false,
        submitLabel = stringResource(R.string.accounts_apply),
    ) {
        DateField(
            label = stringResource(R.string.accounts_filter_from),
            value = draft.from,
            onValueChange = { draft = draft.copy(from = it) },
            error = errors["from"]?.firstOrNull(),
            optional = true,
        )
        DateField(
            label = stringResource(R.string.accounts_filter_to),
            value = draft.to,
            onValueChange = { draft = draft.copy(to = it) },
            error = errors["to"]?.firstOrNull(),
            optional = true,
        )
        AmountField(
            label = stringResource(if (plainAmounts) R.string.accounts_filter_at_least else R.string.accounts_filter_min),
            value = if (plainAmounts) draft.atLeast else draft.min,
            onValueChange = { draft = if (plainAmounts) draft.copy(atLeast = it.replace("-", "")) else draft.copy(min = it) },
            error = errors[if (plainAmounts) "atLeast" else "min"]?.firstOrNull(),
            currency = currency,
        )
        AmountField(
            label = stringResource(if (plainAmounts) R.string.accounts_filter_at_most else R.string.accounts_filter_max),
            value = if (plainAmounts) draft.atMost else draft.max,
            onValueChange = { draft = if (plainAmounts) draft.copy(atMost = it.replace("-", "")) else draft.copy(max = it) },
            error = errors[if (plainAmounts) "atMost" else "max"]?.firstOrNull(),
            currency = currency,
        )
        TextButton(onClick = { draft = TxQuery(q = draft.q) }, enabled = draft.filterCount > 0) {
            Text(stringResource(R.string.accounts_clear_filters))
        }
    }
}
