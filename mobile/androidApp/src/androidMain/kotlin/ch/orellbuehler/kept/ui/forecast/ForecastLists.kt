package ch.orellbuehler.kept.ui.forecast

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.ForecastAccount
import ch.orellbuehler.kept.model.ForecastPlanned
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.AmountTone
import ch.orellbuehler.kept.ui.components.LineChart
import ch.orellbuehler.kept.ui.components.ListRow
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes
import ch.orellbuehler.kept.ui.theme.kept

@Composable
internal fun ComingUpCard(
    coming: ComingUp,
    names: Map<String, String>,
    days: Int,
    to: String,
    nav: Navigator,
    onEdit: (ForecastPlanned) -> Unit,
    onDelete: (ForecastPlanned) -> Unit,
) {
    var all by rememberSaveable { mutableStateOf(false) }
    val row: @Composable (ComingRow) -> Unit = { ComingRowItem(it, names, nav, onEdit, onDelete) }
    SectionCard(
        title = stringResource(R.string.forecast_coming_title),
        subtitle = stringResource(R.string.forecast_coming_text, days),
        contentPadding = false,
    ) {
        if (coming.rows.isEmpty()) {
            Text(
                stringResource(R.string.forecast_coming_empty),
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(16.dp),
            )
        }
        (if (all) coming.rows else coming.rows.take(COMING_UP_PREVIEW)).forEachIndexed { index, item ->
            if (index > 0) RowDivider()
            row(item)
        }
        if (coming.rows.size > COMING_UP_PREVIEW) {
            TextButton(onClick = { all = !all }, modifier = Modifier.padding(horizontal = 4.dp)) {
                Text(
                    if (all) {
                        stringResource(R.string.forecast_show_fewer)
                    } else {
                        stringResource(R.string.forecast_show_all, coming.rows.size)
                    },
                )
            }
        }
        if (coming.later.isNotEmpty()) {
            val count = coming.later.size
            Folded(pluralStringResource(R.plurals.forecast_later, count, count, LocalFormats.current.date(to))) {
                coming.later.forEach { row(it) }
            }
        }
        if (coming.past.isNotEmpty()) {
            val count = coming.past.size
            Folded(pluralStringResource(R.plurals.forecast_past_count, count, count)) { coming.past.forEach { row(it) } }
        }
    }
}

/** A line that opens to the rows behind it. */
@Composable
private fun Folded(
    title: String,
    content: @Composable () -> Unit,
) {
    var open by rememberSaveable { mutableStateOf(false) }
    RowDivider()
    Row(
        Modifier.fillMaxWidth().clickable { open = !open }.padding(16.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            title,
            Modifier.weight(1f),
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        Icon(if (open) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore, contentDescription = null)
    }
    if (open) content()
}

@Composable
private fun ComingRowItem(
    row: ComingRow,
    names: Map<String, String>,
    nav: Navigator,
    onEdit: (ForecastPlanned) -> Unit,
    onDelete: (ForecastPlanned) -> Unit,
) {
    val over = row.planned?.over == true
    val account =
        row.accountId?.let { names[it] ?: stringResource(R.string.forecast_account_fallback) }
            ?: stringResource(R.string.forecast_no_account)
    val source =
        if (over) {
            stringResource(R.string.forecast_past)
        } else {
            sourceLabelRes(row.source)?.let { stringResource(it) } ?: row.source
        }
    val open: (() -> Unit)? =
        when {
            row.source == "bill" && row.ref != null -> ({ nav.open(Routes.bill(row.ref)) })
            row.source == "recurring" -> ({ nav.open(Routes.RECURRING) })
            row.planned != null -> ({ onEdit(row.planned) })
            else -> null
        }
    ListRow(
        title = row.label,
        subtitle = listOf(LocalFormats.current.date(row.date), account, source).joinToString(" · "),
        onClick = open,
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            AmountText(
                row.amount,
                row.currency,
                tone = if (over) AmountTone.PLAIN else AmountTone.SIGNED,
                showPlus = true,
            )
            row.planned?.let { PlannedMenu({ onEdit(it) }, { onDelete(it) }) }
        }
    }
}

@Composable
private fun PlannedMenu(
    onEdit: () -> Unit,
    onDelete: () -> Unit,
) {
    var open by remember { mutableStateOf(false) }
    Box {
        IconButton(onClick = { open = true }) {
            Icon(Icons.Outlined.MoreVert, contentDescription = stringResource(R.string.more_actions))
        }
        DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
            DropdownMenuItem(
                text = { Text(stringResource(R.string.edit)) },
                leadingIcon = { Icon(Icons.Outlined.Edit, contentDescription = null) },
                onClick = {
                    open = false
                    onEdit()
                },
            )
            DropdownMenuItem(
                text = { Text(stringResource(R.string.delete), color = MaterialTheme.colorScheme.error) },
                leadingIcon = { Icon(Icons.Outlined.Delete, contentDescription = null, tint = MaterialTheme.colorScheme.error) },
                onClick = {
                    open = false
                    onDelete()
                },
            )
        }
    }
}

/** The accounts as a short list; a row opens the chart and settings of one. */
@Composable
internal fun AccountsCard(
    groups: AccountGroups,
    onOpen: (accountId: String) -> Unit,
) {
    SectionCard(title = stringResource(R.string.nav_accounts), contentPadding = false) {
        groups.changing.forEachIndexed { index, account ->
            if (index > 0) RowDivider()
            AccountRow(account, onOpen)
        }
        val quiet = groups.quiet.size
        if (quiet > 0) {
            val title =
                pluralStringResource(
                    if (groups.changing.isEmpty()) R.plurals.forecast_quiet else R.plurals.forecast_quiet_other,
                    quiet,
                    quiet,
                )
            Folded(title) { groups.quiet.forEach { AccountRow(it, onOpen) } }
        }
    }
}

@Composable
private fun AccountRow(
    account: ForecastAccount,
    onOpen: (accountId: String) -> Unit,
) {
    val formats = LocalFormats.current
    val badge = badge(account)
    val lowest =
        if (account.hasBalance) {
            stringResource(
                R.string.forecast_lowest,
                formats.money(account.lowest.balance, account.currency),
                formats.date(account.lowest.date),
            )
        } else {
            stringResource(R.string.forecast_no_balance)
        }
    ListRow(
        title = account.name,
        subtitle = listOfNotNull(badge, lowest).joinToString(" · "),
        onClick = { onOpen(account.accountId) },
        showChevron = true,
    ) {
        if (account.hasBalance) AmountText(account.startBalance, account.currency, tone = AmountTone.NEGATIVE)
    }
}

@Composable
private fun badge(account: ForecastAccount): String? =
    when {
        account.negativeDate != null -> stringResource(R.string.forecast_badge_negative)
        account.warning != null -> stringResource(R.string.forecast_badge_limit)
        else -> null
    }

/** One account: its balances, the projected line, and its settings. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun AccountSheet(
    account: ForecastAccount,
    to: String,
    onDismiss: () -> Unit,
    onSettings: () -> Unit,
    onOpenAccount: () -> Unit,
) {
    val formats = LocalFormats.current
    ModalBottomSheet(onDismissRequest = onDismiss, sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)) {
        Column(Modifier.verticalScroll(rememberScrollState()).navigationBarsPadding().padding(bottom = 16.dp)) {
            Text(account.name, Modifier.padding(horizontal = 16.dp), style = MaterialTheme.typography.titleLarge)
            badge(account)?.let {
                Text(it, Modifier.padding(horizontal = 16.dp), color = MaterialTheme.kept.negative)
            }
            if (account.hasBalance) {
                Balance(stringResource(R.string.forecast_now), account.startBalance, account.currency)
                Balance(
                    stringResource(R.string.forecast_lowest_on, formats.date(account.lowest.date)),
                    account.lowest.balance,
                    account.currency,
                )
                Balance(stringResource(R.string.forecast_on, formats.date(to)), account.endBalance, account.currency)
            } else {
                Balance(stringResource(R.string.forecast_expected_change), account.endBalance, account.currency)
            }
            val values = dailyBalances(account.points)
            if (values.size >= 2) {
                val color = if (account.negativeDate != null) MaterialTheme.kept.negative else MaterialTheme.colorScheme.primary
                LineChart(values, Modifier.padding(16.dp), color = color)
            }
            OutlinedButton(onClick = onSettings, modifier = Modifier.padding(horizontal = 16.dp)) {
                Text(stringResource(R.string.forecast_settings_button))
            }
            TextButton(onClick = onOpenAccount, modifier = Modifier.padding(horizontal = 8.dp)) {
                Text(stringResource(R.string.forecast_open_account))
            }
        }
    }
}

@Composable
private fun Balance(
    label: String,
    minor: Long,
    currency: String,
) {
    ListRow(title = label) { AmountText(minor, currency, tone = AmountTone.NEGATIVE) }
}
