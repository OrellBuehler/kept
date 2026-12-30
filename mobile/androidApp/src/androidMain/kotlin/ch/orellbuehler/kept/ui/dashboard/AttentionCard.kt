package ch.orellbuehler.kept.ui.dashboard

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.outlined.EventBusy
import androidx.compose.material.icons.outlined.FileUpload
import androidx.compose.material.icons.outlined.Link
import androidx.compose.material.icons.outlined.QrCode
import androidx.compose.material.icons.outlined.Schedule
import androidx.compose.material.icons.outlined.SwapHoriz
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.CurrencyAmount
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.AmountTone
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes
import ch.orellbuehler.kept.ui.recurring.daysAhead
import ch.orellbuehler.kept.ui.theme.kept

/** What the user should do something about; nothing at all when there is nothing. */
@Composable
internal fun AttentionCard(
    items: List<Attention>,
    nav: Navigator,
    busy: Boolean,
    onMarkChecked: (accountId: String, upToDateMessage: String) -> Unit,
) {
    if (items.isEmpty()) return
    var expanded by rememberSaveable { mutableStateOf(false) }
    val shown = attentionShown(items.size, expanded)
    SectionCard(title = stringResource(R.string.dashboard_attention), contentPadding = false) {
        items.take(shown).forEachIndexed { index, item ->
            if (index > 0) RowDivider()
            AttentionRow(item, nav, busy, onMarkChecked)
        }
        if (items.size > ATTENTION_LIMIT + 1) {
            RowDivider()
            TextButton(onClick = { expanded = !expanded }, modifier = Modifier.fillMaxWidth()) {
                Text(
                    if (expanded) {
                        stringResource(R.string.dashboard_show_less)
                    } else {
                        stringResource(R.string.dashboard_show_more, items.size - shown)
                    },
                )
            }
        }
    }
}

@Composable
private fun AttentionRow(
    item: Attention,
    nav: Navigator,
    busy: Boolean,
    onMarkChecked: (accountId: String, upToDateMessage: String) -> Unit,
) {
    val formats = LocalFormats.current
    val danger = MaterialTheme.kept.negative
    val warning = MaterialTheme.kept.warning
    val neutral = MaterialTheme.colorScheme.onSurfaceVariant
    when (item) {
        is Attention.LowBalance ->
            LinkRow(
                Icons.Outlined.WarningAmber,
                danger,
                stringResource(R.string.dashboard_alert_negative, item.alert.name, formats.date(item.alert.date)),
                amounts = listOf(CurrencyAmount(item.alert.currency, item.alert.balance)),
            ) { nav.open(Routes.FORECAST) }
        is Attention.Overdue -> {
            val count = pluralStringResource(R.plurals.dashboard_alert_overdue, item.count, item.count)
            LinkRow(
                Icons.Outlined.WarningAmber,
                danger,
                if (item.withoutAmount > 0) {
                    stringResource(R.string.dashboard_alert_overdue_open, count, item.withoutAmount)
                } else {
                    count
                },
                amounts = item.totals,
            ) { nav.open(Routes.BILLS) }
        }
        is Attention.Cancel ->
            LinkRow(
                Icons.Outlined.EventBusy,
                warning,
                stringResource(
                    R.string.dashboard_alert_cancel,
                    item.deadline.name,
                    formats.date(item.deadline.cancelBy),
                    daysAhead(item.deadline.inDays),
                ),
            ) { nav.open(Routes.RECURRING) }
        is Attention.Transfers ->
            LinkRow(
                Icons.Outlined.SwapHoriz,
                warning,
                pluralStringResource(R.plurals.dashboard_alert_transfers, item.count, item.count, item.accountName),
                action = stringResource(R.string.dashboard_action_enter),
            ) { nav.open(Routes.account(item.accountId)) }
        is Attention.Matches ->
            LinkRow(
                Icons.Outlined.Link,
                warning,
                pluralStringResource(R.plurals.dashboard_alert_matches, item.count, item.count),
                action = stringResource(R.string.dashboard_action_review),
            ) { nav.open(Routes.BILLS) }
        is Attention.Unlinked ->
            LinkRow(
                Icons.Outlined.QrCode,
                warning,
                pluralStringResource(R.plurals.dashboard_alert_unlinked, item.count, item.count),
                action = stringResource(R.string.dashboard_action_check),
            ) { nav.open(Routes.BILLS) }
        is Attention.Stale -> StaleRow(item, nav, busy, onMarkChecked)
        is Attention.Empty ->
            LinkRow(
                Icons.Outlined.FileUpload,
                neutral,
                stringResource(
                    if (item.spending) R.string.dashboard_empty_spending else R.string.dashboard_empty_balance,
                    item.account.name,
                ),
                action =
                    stringResource(
                        if (item.spending) R.string.dashboard_action_import else R.string.dashboard_action_balance,
                    ),
            ) { nav.open(if (item.spending) Routes.IMPORT else Routes.account(item.account.id)) }
    }
}

/** The sentence takes the width; the amounts or the action word sit under it, so neither is cut off. */
@Composable
private fun LinkRow(
    icon: ImageVector,
    tint: Color,
    text: String,
    amounts: List<CurrencyAmount> = emptyList(),
    action: String? = null,
    onClick: () -> Unit,
) {
    AttentionText(icon, tint, text, onClick) {
        amounts.forEach { AmountText(it.amount, it.currency, tone = AmountTone.NEGATIVE, style = MaterialTheme.typography.labelLarge) }
        if (action != null) {
            Text(action, style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.primary)
        }
    }
}

@Composable
private fun AttentionText(
    icon: ImageVector,
    tint: Color,
    text: String,
    onClick: (() -> Unit)?,
    below: @Composable () -> Unit,
) {
    Row(
        Modifier
            .fillMaxWidth()
            .then(if (onClick != null) Modifier.clickable(onClick = onClick) else Modifier)
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(icon, contentDescription = null, tint = tint)
        Column(Modifier.weight(1f).padding(horizontal = 12.dp)) {
            Text(text, style = MaterialTheme.typography.bodyMedium)
            below()
        }
        if (onClick != null) {
            Icon(
                Icons.AutoMirrored.Filled.KeyboardArrowRight,
                contentDescription = null,
                tint = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

/** An account that has gone quiet: import a statement (or enter the balance), or say there is nothing new. */
@Composable
private fun StaleRow(
    item: Attention.Stale,
    nav: Navigator,
    busy: Boolean,
    onMarkChecked: (accountId: String, upToDateMessage: String) -> Unit,
) {
    val account = item.account
    val upToDate = stringResource(R.string.dashboard_marked_checked, account.name)
    AttentionText(
        Icons.Outlined.Schedule,
        MaterialTheme.kept.warning,
        stringResource(R.string.dashboard_stale_row, account.name, staleText(item.note)),
        onClick = null,
    ) {
        // The buttons' own padding is taken back, so their text starts below the sentence.
        Row(Modifier.padding(top = 4.dp).offset(x = (-12).dp)) {
            val byBalance = item.note.kind == StaleNote.Kind.BALANCE
            TextButton(onClick = { nav.open(if (byBalance) Routes.account(account.id) else Routes.IMPORT) }) {
                Text(stringResource(if (byBalance) R.string.dashboard_action_balance else R.string.dashboard_action_import))
            }
            if (account.lastImportAt != null) {
                TextButton(onClick = { onMarkChecked(account.id, upToDate) }, enabled = !busy) {
                    Text(stringResource(R.string.accounts_no_new_transactions))
                }
            }
        }
    }
}

@Composable
private fun staleText(note: StaleNote): String {
    val plural =
        when (note.kind) {
            StaleNote.Kind.CHECKED -> R.plurals.dashboard_stale_checked
            StaleNote.Kind.IMPORT -> R.plurals.dashboard_stale_import
            StaleNote.Kind.BALANCE -> R.plurals.dashboard_stale_balance
            StaleNote.Kind.NONE -> return stringResource(R.string.dashboard_stale_none)
        }
    return pluralStringResource(plural, note.days, note.days)
}
