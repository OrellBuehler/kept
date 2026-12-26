package ch.orellbuehler.kept.ui.payments

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.FilterList
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.Checkbox
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.InputChip
import androidx.compose.material3.InputChipDefaults
import androidx.compose.material3.MaterialTheme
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
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.PaymentsPage
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.components.AmountField
import ch.orellbuehler.kept.ui.components.Choice
import ch.orellbuehler.kept.ui.components.ChoiceField
import ch.orellbuehler.kept.ui.components.DateField
import ch.orellbuehler.kept.ui.components.FormSheet

/** The search field and the button that opens the filters. */
@Composable
internal fun SearchRow(
    query: PaymentsQuery,
    onApply: (PaymentsQuery) -> Unit,
    onFilters: () -> Unit,
) {
    var text by remember(query.q) { mutableStateOf(query.q) }
    val others = query.filterCount - if (query.q.isNotBlank()) 1 else 0
    Row(
        Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        OutlinedTextField(
            value = text,
            onValueChange = { text = it },
            modifier = Modifier.weight(1f),
            placeholder = { Text(stringResource(R.string.payments_search_placeholder), maxLines = 1, overflow = TextOverflow.Ellipsis) },
            leadingIcon = { Icon(Icons.Outlined.Search, contentDescription = null) },
            singleLine = true,
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
            keyboardActions = KeyboardActions(onSearch = { if (text.trim() != query.q) onApply(query.copy(q = text.trim())) }),
        )
        IconButton(onClick = onFilters) {
            BadgedBox(badge = { if (others > 0) Badge { Text(others.toString()) } }) {
                Icon(Icons.Outlined.FilterList, contentDescription = stringResource(R.string.payments_filters))
            }
        }
    }
}

/** One chip per filter in effect, each removes its filter; "Clear" removes all of them. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun ActiveFilters(
    query: PaymentsQuery,
    page: PaymentsPage,
    onApply: (PaymentsQuery) -> Unit,
) {
    if (!query.hasFilters && query.defaultSort) return
    val formats = LocalFormats.current
    val chips = mutableListOf<Pair<String, PaymentsQuery>>()
    query.accountIds.forEach { id ->
        val name = page.accounts.firstOrNull { it.id == id }?.name ?: stringResource(R.string.payments_filter_accounts)
        chips += name to query.copy(accountIds = query.accountIds - id)
    }
    when {
        query.category.isNotBlank() -> chips += categoryLabel(query.category, page.categories) to query.withCategoryChoice("")
        query.uncategorized -> chips += stringResource(R.string.payments_category_uncategorized) to query.withCategoryChoice("")
    }
    if (query.direct) chips += stringResource(R.string.payments_chip_direct) to query.copy(direct = false)
    if (query.currency.isNotBlank()) chips += query.currency to query.copy(currency = "")
    if (!query.transfers) chips += stringResource(R.string.payments_chip_no_transfers) to query.copy(transfers = true)
    when (query.direction) {
        "in" -> chips += stringResource(R.string.payments_direction_in) to query.copy(direction = "all")
        "out" -> chips += stringResource(R.string.payments_direction_out) to query.copy(direction = "all")
    }
    if (query.from.isNotBlank()) {
        chips += stringResource(R.string.payments_chip_from, formats.date(query.from)) to query.copy(from = "")
    }
    if (query.to.isNotBlank()) chips += stringResource(R.string.payments_chip_to, formats.date(query.to)) to query.copy(to = "")
    if (query.min.isNotBlank()) chips += stringResource(R.string.payments_chip_min, query.min) to query.copy(min = "")
    if (query.max.isNotBlank()) chips += stringResource(R.string.payments_chip_max, query.max) to query.copy(max = "")
    if (query.atLeast.isNotBlank()) {
        chips += stringResource(R.string.payments_chip_at_least, query.atLeast) to query.copy(atLeast = "")
    }
    if (query.atMost.isNotBlank()) chips += stringResource(R.string.payments_chip_at_most, query.atMost) to query.copy(atMost = "")
    if (query.q.isNotBlank()) chips += stringResource(R.string.payments_chip_search, query.q) to query.copy(q = "")
    if (!query.defaultSort) {
        chips += stringResource(R.string.payments_chip_sorted, stringResource(orderOf(query).label)) to query.ordered(PaymentsOrder.NEWEST)
    }
    FlowRow(
        Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalArrangement = Arrangement.spacedBy(0.dp),
        itemVerticalAlignment = Alignment.CenterVertically,
    ) {
        chips.forEach { (label, without) ->
            InputChip(
                selected = false,
                onClick = { onApply(without) },
                label = { Text(label, maxLines = 1, overflow = TextOverflow.Ellipsis) },
                trailingIcon = {
                    Icon(
                        Icons.Outlined.Close,
                        contentDescription = stringResource(R.string.payments_remove_filter, label),
                        modifier = Modifier.size(InputChipDefaults.IconSize),
                    )
                },
            )
        }
        if (query.hasFilters) TextButton(onClick = { onApply(query.cleared()) }) { Text(stringResource(R.string.clear)) }
    }
}

/** Every filter and the sort in one place. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun FiltersSheet(
    initial: PaymentsQuery,
    page: PaymentsPage,
    onDismiss: () -> Unit,
    onApply: (PaymentsQuery) -> Unit,
) {
    var draft by remember { mutableStateOf(initial) }
    val errors = page.filterErrors
    // An older server does not know the plain amounts and keeps the signed ones.
    val plainAmounts = page.filters.atLeast != null
    FormSheet(
        title = stringResource(R.string.payments_filters),
        onDismiss = onDismiss,
        onSubmit = { onApply(draft) },
        busy = false,
        submitLabel = stringResource(R.string.payments_apply),
    ) {
        ChoiceField(
            label = stringResource(R.string.payments_filter_direction),
            options =
                listOf(
                    Choice("all", stringResource(R.string.payments_direction_all)),
                    Choice("in", stringResource(R.string.payments_direction_in)),
                    Choice("out", stringResource(R.string.payments_direction_out)),
                ),
            selected = draft.direction,
            onSelect = { draft = draft.copy(direction = it) },
        )
        Text(stringResource(R.string.payments_filter_accounts), style = MaterialTheme.typography.titleSmall)
        Text(
            stringResource(R.string.payments_filter_accounts_hint),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        page.accounts.forEach { account ->
            val checked = account.id in draft.accountIds
            Row(
                Modifier
                    .fillMaxWidth()
                    .clickable { draft = draft.copy(accountIds = draft.accountIds.toggled(account.id)) }
                    .padding(vertical = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Checkbox(checked = checked, onCheckedChange = null)
                Text(
                    if (account.archived) stringResource(R.string.payments_account_archived, account.name) else account.name,
                    modifier = Modifier.weight(1f),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(account.currency, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        ChoiceField(
            label = stringResource(R.string.payments_filter_category),
            options =
                listOf(
                    Choice("", stringResource(R.string.payments_category_all)),
                    Choice(UNCATEGORIZED, stringResource(R.string.payments_category_uncategorized)),
                ) + categoryOptions(page.categories).map { Choice(it.id, it.label) },
            selected = categoryChoice(draft),
            onSelect = { draft = draft.withCategoryChoice(it).copy(direct = initial.direct && it == initial.category) },
            error = errors["category"]?.firstOrNull(),
        )
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            DatePreset.entries.forEach { preset ->
                val range = presetRange(preset, page.today) ?: return@forEach
                FilterChip(
                    selected = draft.from == range.first && draft.to == range.second,
                    onClick = { draft = draft.copy(from = range.first, to = range.second) },
                    label = { Text(stringResource(preset.label)) },
                )
            }
        }
        DateField(
            label = stringResource(R.string.payments_filter_from),
            value = draft.from,
            onValueChange = { draft = draft.copy(from = it) },
            error = errors["from"]?.firstOrNull(),
            optional = true,
        )
        DateField(
            label = stringResource(R.string.payments_filter_to),
            value = draft.to,
            onValueChange = { draft = draft.copy(to = it) },
            error = errors["to"]?.firstOrNull(),
            optional = true,
        )
        if (plainAmounts) {
            AmountField(
                label = stringResource(R.string.payments_filter_at_least),
                value = draft.atLeast,
                onValueChange = { draft = draft.copy(atLeast = it) },
                error = errors["atLeast"]?.firstOrNull(),
            )
            AmountField(
                label = stringResource(R.string.payments_filter_at_most),
                value = draft.atMost,
                onValueChange = { draft = draft.copy(atMost = it) },
                error = errors["atMost"]?.firstOrNull(),
            )
        } else {
            AmountField(
                label = stringResource(R.string.payments_filter_min),
                value = draft.min,
                onValueChange = { draft = draft.copy(min = it) },
                error = errors["min"]?.firstOrNull(),
                hint = stringResource(R.string.payments_amount_hint),
            )
            AmountField(
                label = stringResource(R.string.payments_filter_max),
                value = draft.max,
                onValueChange = { draft = draft.copy(max = it) },
                error = errors["max"]?.firstOrNull(),
            )
        }
        ChoiceField(
            label = stringResource(R.string.payments_sort),
            options = PaymentsOrder.entries.map { Choice(it.name, stringResource(it.label)) },
            selected = orderOf(draft).name,
            onSelect = { draft = draft.ordered(PaymentsOrder.valueOf(it)) },
        )
        TextButton(onClick = { draft = draft.cleared() }, enabled = draft.hasFilters) {
            Text(stringResource(R.string.payments_clear_filters))
        }
    }
}
