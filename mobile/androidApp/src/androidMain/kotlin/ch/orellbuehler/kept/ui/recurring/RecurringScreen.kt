package ch.orellbuehler.kept.ui.recurring

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.Repeat
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import ch.orellbuehler.kept.Amounts
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.RecurringPage
import ch.orellbuehler.kept.model.RecurringSeries
import ch.orellbuehler.kept.model.RecurringTotal
import ch.orellbuehler.kept.model.load
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.common.PageViewModel
import ch.orellbuehler.kept.ui.common.UiEvent
import ch.orellbuehler.kept.ui.common.keptViewModel
import ch.orellbuehler.kept.ui.components.AmountField
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.AmountTone
import ch.orellbuehler.kept.ui.components.Choice
import ch.orellbuehler.kept.ui.components.ChoiceField
import ch.orellbuehler.kept.ui.components.DateField
import ch.orellbuehler.kept.ui.components.FormSheet
import ch.orellbuehler.kept.ui.components.FormTextField
import ch.orellbuehler.kept.ui.components.MessagePane
import ch.orellbuehler.kept.ui.components.PageScaffold
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.ScrollColumn
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes
import ch.orellbuehler.kept.ui.theme.kept
import kotlin.math.abs

private const val PATH = "recurring"

class RecurringViewModel(
    sdk: KeptSdk,
) : PageViewModel<RecurringPage>(sdk, { it.load(PATH) }) {
    fun confirm(id: String) = submit(PATH, "confirm", idFields(id).toFormBody(), showRefusal = true)

    fun dismiss(id: String) = submit(PATH, "dismiss", idFields(id).toFormBody(), showRefusal = true)

    fun restore(id: String) = submit(PATH, "restore", idFields(id).toFormBody(), showRefusal = true)

    fun edit(
        id: String,
        name: String,
        cadence: String,
        amount: String,
        cancelBy: String?,
    ) = submit(PATH, "edit", editFields(id, name, cadence, amount, cancelBy).toFormBody())
}

/** Payments and income that repeat, detected from the transactions. */
@Composable
fun RecurringScreen(nav: Navigator) {
    val vm = keptViewModel { RecurringViewModel(it) }
    val state by vm.state.collectAsStateWithLifecycle()
    val busy by vm.busy.collectAsStateWithLifecycle()
    val errors by vm.formErrors.collectAsStateWithLifecycle()
    var editing by remember { mutableStateOf<RecurringSeries?>(null) }

    PageScaffold(
        title = stringResource(R.string.recurring_title),
        state = state,
        onRefresh = vm::refresh,
        onBack = nav::back,
        events = vm.events,
        onEvent = {
            when (it) {
                UiEvent.Saved -> editing = null
                is UiEvent.Navigate -> nav.openWebPath(it.webPath, replace = true)
                is UiEvent.Message -> Unit
            }
        },
    ) { page, padding ->
        if (page.series.isEmpty()) {
            MessagePane(
                icon = Icons.Outlined.Repeat,
                title = stringResource(R.string.recurring_empty_title),
                text = stringResource(R.string.recurring_empty_text),
                action = stringResource(R.string.recurring_import),
                onAction = { nav.open(Routes.IMPORT) },
                modifier = Modifier.padding(padding),
            )
            return@PageScaffold
        }
        val groups = groupSeries(page.series)
        var dismissedOpen by rememberSaveable { mutableStateOf(false) }

        fun edit(series: RecurringSeries) {
            vm.clearFormErrors()
            editing = series
        }
        ScrollColumn(padding) {
            if (groups.confirmed.isNotEmpty()) {
                page.totals.forEach { TotalsCard(it) }
                val both = groups.moneyOut.isNotEmpty() && groups.moneyIn.isNotEmpty()
                SeriesCard(
                    if (both) stringResource(R.string.recurring_money_out) else null,
                    groups.moneyOut,
                    busy,
                    page.cancelByDays,
                    vm,
                    ::edit,
                )
                SeriesCard(
                    if (both) stringResource(R.string.recurring_money_in) else null,
                    groups.moneyIn,
                    busy,
                    page.cancelByDays,
                    vm,
                    ::edit,
                )
            }
            val found = groups.suggested.size
            SeriesCard(
                pluralStringResource(R.plurals.recurring_to_check, found, found),
                groups.suggested,
                busy,
                page.cancelByDays,
                vm,
                ::edit,
            )
            if (groups.dismissed.isNotEmpty()) {
                TextButton(onClick = { dismissedOpen = !dismissedOpen }) {
                    Icon(if (dismissedOpen) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore, contentDescription = null)
                    Text(stringResource(R.string.recurring_dismissed, groups.dismissed.size), Modifier.padding(start = 8.dp))
                }
                if (dismissedOpen) SeriesCard(null, groups.dismissed, busy, page.cancelByDays, vm, ::edit)
            }
        }
        editing?.let { series ->
            EditSheet(series, asksCancelBy(series, page.cancelByDays), busy, errors, onDismiss = { editing = null }) {
                name,
                cadence,
                amount,
                cancelBy,
                ->
                vm.edit(series.id, name, cadence, amount, cancelBy)
            }
        }
    }
}

/** What the confirmed payments come to, per month first. */
@Composable
private fun TotalsCard(total: RecurringTotal) {
    val formats = LocalFormats.current
    SectionCard {
        Muted(stringResource(R.string.recurring_per_month))
        AmountText(
            total.outflowMonthly,
            total.currency,
            style = MaterialTheme.typography.headlineMedium,
            fontWeight = FontWeight.SemiBold,
        )
        Muted(stringResource(R.string.recurring_per_year, formats.money(total.outflowAnnual, total.currency)))
        if (total.inflowAnnual > 0) {
            Muted(stringResource(R.string.recurring_income, formats.money(total.inflowAnnual, total.currency)))
        }
    }
}

@Composable
private fun Muted(
    text: String,
    color: Color = MaterialTheme.colorScheme.onSurfaceVariant,
) {
    Text(text, style = MaterialTheme.typography.bodySmall, color = color)
}

@Composable
private fun SeriesCard(
    title: String?,
    series: List<RecurringSeries>,
    busy: Boolean,
    cancelByDays: Int?,
    vm: RecurringViewModel,
    onEdit: (RecurringSeries) -> Unit,
) {
    if (series.isEmpty()) return
    SectionCard(title = title, contentPadding = false) {
        series.forEachIndexed { index, item ->
            if (index > 0) RowDivider()
            SeriesRow(item, busy, cancelByDays, vm, onEdit)
        }
    }
}

@Composable
private fun cadenceLabel(cadence: String): String =
    when (cadence) {
        "weekly" -> stringResource(R.string.recurring_cadence_weekly)
        "monthly" -> stringResource(R.string.recurring_cadence_monthly)
        "quarterly" -> stringResource(R.string.recurring_cadence_quarterly)
        "yearly" -> stringResource(R.string.recurring_cadence_yearly)
        else -> cadence
    }

@Composable
private fun SeriesRow(
    series: RecurringSeries,
    busy: Boolean,
    cancelByDays: Int?,
    vm: RecurringViewModel,
    onEdit: (RecurringSeries) -> Unit,
) {
    val formats = LocalFormats.current
    val next =
        when {
            series.status == "dismissed" -> null
            !series.accountClosed -> stringResource(R.string.recurring_next, formats.date(series.nextExpected))
            series.status == "confirmed" -> stringResource(R.string.recurring_archived_not_counted)
            else -> stringResource(R.string.recurring_archived)
        }
    Column(
        Modifier.fillMaxWidth().clickable { onEdit(series) }.padding(start = 16.dp, end = 4.dp, top = 8.dp, bottom = 8.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(series.name, style = MaterialTheme.typography.bodyLarge)
                Muted(listOfNotNull(cadenceLabel(series.cadence), next).joinToString(" · "))
                val change = series.priceChange?.takeIf { series.status != "dismissed" }
                if (change != null) {
                    Muted(
                        stringResource(
                            R.string.recurring_price_changed,
                            formats.money(abs(change.previous), series.currency),
                            formats.money(abs(change.latest), series.currency),
                        ),
                        MaterialTheme.kept.warning,
                    )
                }
                CancelLine(series, cancelByDays)
                if (series.overdue && series.status == "confirmed") {
                    Muted(stringResource(R.string.recurring_overdue), MaterialTheme.kept.warning)
                }
            }
            AmountText(series.amount, series.currency, Modifier.padding(start = 12.dp), tone = AmountTone.SIGNED)
            SeriesMenu(series, busy, vm, onEdit)
        }
        when (series.status) {
            "suggested" ->
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedButton(onClick = { vm.confirm(series.id) }, enabled = !busy) {
                        Text(stringResource(R.string.recurring_confirm))
                    }
                    TextButton(onClick = { vm.dismiss(series.id) }, enabled = !busy) {
                        Text(stringResource(R.string.recurring_dismiss))
                    }
                }
            "dismissed" ->
                OutlinedButton(onClick = { vm.restore(series.id) }, enabled = !busy) {
                    Text(stringResource(R.string.recurring_restore))
                }
        }
    }
}

/** "today", "tomorrow" or "in 5 days". */
@Composable
internal fun daysAhead(days: Int): String =
    when (days) {
        0 -> stringResource(R.string.recurring_today)
        1 -> stringResource(R.string.recurring_tomorrow)
        else -> pluralStringResource(R.plurals.recurring_in_days, days, days)
    }

@Composable
private fun CancelLine(
    series: RecurringSeries,
    cancelByDays: Int?,
) {
    val cancelBy = series.cancelBy
    val days = series.cancelInDays
    if (cancelBy == null || days == null || series.status == "dismissed") return
    val date = LocalFormats.current.date(cancelBy)
    Muted(
        if (days < 0) {
            stringResource(R.string.recurring_cancel_passed, date)
        } else {
            stringResource(R.string.recurring_cancel_by, date, daysAhead(days))
        },
        if (cancelSoon(series, cancelByDays)) MaterialTheme.kept.warning else MaterialTheme.colorScheme.onSurfaceVariant,
    )
}

/** When it was last seen and what it costs a year, and the rare actions. */
@Composable
private fun SeriesMenu(
    series: RecurringSeries,
    busy: Boolean,
    vm: RecurringViewModel,
    onEdit: (RecurringSeries) -> Unit,
) {
    val formats = LocalFormats.current
    var open by remember { mutableStateOf(false) }
    Box {
        IconButton(onClick = { open = true }) {
            Icon(Icons.Outlined.MoreVert, contentDescription = stringResource(R.string.more_actions))
        }
        DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
            Column(Modifier.padding(horizontal = 16.dp, vertical = 8.dp)) {
                Muted(
                    pluralStringResource(
                        R.plurals.recurring_last_seen,
                        series.occurrences,
                        formats.date(series.lastDate),
                        series.occurrences,
                    ),
                )
                Muted(stringResource(R.string.recurring_per_year, formats.money(series.annualCost, series.currency)))
            }
            HorizontalDivider()
            DropdownMenuItem(
                text = { Text(stringResource(R.string.edit)) },
                leadingIcon = { Icon(Icons.Outlined.Edit, contentDescription = null) },
                onClick = {
                    open = false
                    onEdit(series)
                },
            )
            if (series.status == "confirmed") {
                DropdownMenuItem(
                    text = { Text(stringResource(R.string.recurring_dismiss)) },
                    leadingIcon = { Icon(Icons.Outlined.Close, contentDescription = null) },
                    enabled = !busy,
                    onClick = {
                        open = false
                        vm.dismiss(series.id)
                    },
                )
            }
        }
    }
}

@Composable
private fun EditSheet(
    series: RecurringSeries,
    askCancelBy: Boolean,
    busy: Boolean,
    errors: Map<String, String>,
    onDismiss: () -> Unit,
    onSubmit: (name: String, cadence: String, amount: String, cancelBy: String?) -> Unit,
) {
    var name by rememberSaveable { mutableStateOf(series.name) }
    var cadence by rememberSaveable { mutableStateOf(series.cadence) }
    var amount by rememberSaveable { mutableStateOf(Amounts.toInput(abs(series.amount), series.currency)) }
    var cancelBy by rememberSaveable { mutableStateOf(series.cancelBy.orEmpty()) }
    FormSheet(
        title = stringResource(R.string.recurring_edit_title),
        onDismiss = onDismiss,
        onSubmit = { onSubmit(name, cadence, amount, if (askCancelBy) cancelBy else null) },
        busy = busy,
        error = errors["form"],
    ) {
        Text(
            stringResource(R.string.recurring_edit_text),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        FormTextField(
            label = stringResource(R.string.recurring_field_name),
            value = name,
            onValueChange = { name = it.take(100) },
            error = errors["name"],
        )
        ChoiceField(
            label = stringResource(R.string.recurring_field_repeats),
            options = cadences.map { Choice(it, cadenceLabel(it)) },
            selected = cadence,
            onSelect = { cadence = it },
            error = errors["cadence"],
        )
        AmountField(
            label = stringResource(R.string.recurring_field_amount),
            value = amount,
            onValueChange = { amount = it },
            error = errors["amount"],
            currency = series.currency,
        )
        if (askCancelBy) {
            DateField(
                label = stringResource(R.string.recurring_field_cancel_by),
                value = cancelBy,
                onValueChange = { cancelBy = it },
                error = errors["cancelBy"],
                optional = true,
                hint = stringResource(R.string.recurring_cancel_by_hint),
            )
        }
    }
}
