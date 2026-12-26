package ch.orellbuehler.kept.ui.imports

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.ErrorOutline
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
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
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import ch.orellbuehler.kept.Amounts
import ch.orellbuehler.kept.FormBody
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.ImportBalance
import ch.orellbuehler.kept.model.ImportBalanceWarning
import ch.orellbuehler.kept.model.ImportManualMatch
import ch.orellbuehler.kept.model.ImportPendingPage
import ch.orellbuehler.kept.model.ImportPendingRow
import ch.orellbuehler.kept.model.load
import ch.orellbuehler.kept.ui.common.Load
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.common.LocalSession
import ch.orellbuehler.kept.ui.common.PageViewModel
import ch.orellbuehler.kept.ui.common.UiEvent
import ch.orellbuehler.kept.ui.common.keptViewModel
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.AmountTone
import ch.orellbuehler.kept.ui.components.ConfirmDialog
import ch.orellbuehler.kept.ui.components.KeyValueRow
import ch.orellbuehler.kept.ui.components.ListRow
import ch.orellbuehler.kept.ui.components.LoadMore
import ch.orellbuehler.kept.ui.components.PageScaffold
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.components.SectionHeader
import ch.orellbuehler.kept.ui.components.SwitchRow
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes
import ch.orellbuehler.kept.ui.reports.ibanLabel
import ch.orellbuehler.kept.ui.theme.kept
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update

class ImportPendingViewModel(
    sdk: KeptSdk,
    private val pendingId: String,
    private val filter: MutableStateFlow<String> = MutableStateFlow("all"),
) : PageViewModel<ImportPendingPage>(
        sdk,
        { it.load("import/$pendingId", pendingQuery(filter.value, 1)) },
        fetchPart = { source, part -> source.load("import/$pendingId", pendingQuery(filter.value, part)) },
    ) {
    val selectedFilter: StateFlow<String> = filter.asStateFlow()

    private val mutableSeparated = MutableStateFlow<Set<String>>(emptySet())

    /** The hand-added payments the user says are not the same as the one in the file. */
    val separated: StateFlow<Set<String>> = mutableSeparated.asStateFlow()

    fun selectFilter(value: String) {
        if (filter.value == value) return
        filter.value = value
        restart()
    }

    fun setSame(
        manualId: String,
        same: Boolean,
    ) = mutableSeparated.update { if (same) it - manualId else it + manualId }

    /** Imports the new payments; the page answers with the account they went to. */
    fun confirm(matches: List<ImportManualMatch>) {
        val form = FormBody()
        separateIds(matches, mutableSeparated.value).forEach { form.add("separate", it) }
        submit("import/$pendingId", "confirm", form, reload = false)
    }

    /** Imports the file into the account it belongs to instead. */
    fun changeAccount(accountId: String) =
        submit("import/$pendingId", "changeAccount", FormBody().set("accountId", accountId), showRefusal = true) {
            mutableSeparated.value = emptySet()
        }

    /** Throws the uploaded file away; the page answers with the import page. */
    fun cancel() = submit("import/$pendingId", "cancel", reload = false)
}

/** What would be imported from an uploaded file, and the buttons to import it or throw it away. */
@Composable
fun ImportPendingScreen(
    pendingId: String,
    nav: Navigator,
) {
    val vm = keptViewModel(key = "import-$pendingId") { ImportPendingViewModel(it, pendingId) }
    val state by vm.state.collectAsStateWithLifecycle()
    val busy by vm.busy.collectAsStateWithLifecycle()
    val errors by vm.formErrors.collectAsStateWithLifecycle()
    val filter by vm.selectedFilter.collectAsStateWithLifecycle()
    val separated by vm.separated.collectAsStateWithLifecycle()
    var confirmCancel by remember { mutableStateOf(false) }
    var showAll by rememberSaveable { mutableStateOf(false) }
    var details by rememberSaveable { mutableStateOf(false) }
    val page = (state as? Load.Ready)?.value
    val openMapping = { nav.replace(Routes.importMapping(pendingId)) }
    PageScaffold(
        title = stringResource(R.string.imports_review_title),
        state = state,
        onRefresh = vm::refresh,
        onBack = nav::back,
        actions = {
            if (page != null && isTabular(page.format) && !page.needsMapping) MappingMenu(openMapping)
        },
        events = vm.events,
        onEvent = { event -> if (event is UiEvent.Navigate) nav.openWebPath(event.webPath, replace = true) },
    ) { data, padding ->
        Box(Modifier.fillMaxSize()) {
            LazyColumn(
                contentPadding = padding,
                verticalArrangement = Arrangement.spacedBy(12.dp),
                modifier = Modifier.fillMaxSize(),
            ) {
                item(key = "header") { Header(data) }
                item(key = "notices") { Notices(data, busy, vm::changeAccount) }
                manualMatches(data.manualMatches, separated, vm::setSame)
                if (data.counts.total > 0) {
                    if (showAll || filter != "all") {
                        item(key = "filters") {
                            FilterRow(data, filter) {
                                showAll = true
                                vm.selectFilter(it)
                            }
                        }
                        if (data.rows.isEmpty()) item(key = "empty") { EmptyRows() }
                        items(data.rows, key = { "row-${it.index}" }) { row ->
                            SectionCard(contentPadding = false) { PendingRow(row, labelNew = true) }
                        }
                        item(key = "more") { LoadMore(vm) }
                    } else {
                        item(key = "sample") { Sample(data, onShowAll = { showAll = true }, onShowNew = { vm.selectFilter("new") }) }
                    }
                }
                if (!data.needsMapping) item(key = "details") { FileDetails(data, details) { details = !details } }
            }
            ActionBar(
                step = previewStep(data),
                busy = busy,
                error = errors["form"] ?: errors["separate"],
                onCancel = { confirmCancel = true },
                onLeave = vm::cancel,
                onConfirm = { vm.confirm(data.manualMatches) },
                onMapping = openMapping,
                modifier = Modifier.align(Alignment.BottomCenter),
            )
        }
    }
    if (confirmCancel) {
        ConfirmDialog(
            title = stringResource(R.string.imports_discard_title),
            text = stringResource(R.string.imports_discard_text),
            confirmLabel = stringResource(R.string.imports_discard),
            onConfirm = vm::cancel,
            onDismiss = { confirmCancel = false },
        )
    }
}

@Composable
private fun MappingMenu(onMapping: () -> Unit) {
    var open by remember { mutableStateOf(false) }
    IconButton(onClick = { open = true }) {
        Icon(Icons.Outlined.MoreVert, contentDescription = stringResource(R.string.imports_more))
    }
    DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
        DropdownMenuItem(
            text = { Text(stringResource(R.string.imports_edit_mapping)) },
            onClick = {
                open = false
                onMapping()
            },
        )
    }
}

/** The answer first: how many payments are new, where they go, and the file they come from. */
@Composable
private fun Header(page: ImportPendingPage) {
    val formats = LocalFormats.current
    val counts = page.counts
    val heading =
        when {
            page.needsMapping -> stringResource(R.string.imports_heading_columns)
            !page.canConfirm -> stringResource(R.string.imports_heading_blocked)
            counts.total == 0 -> stringResource(R.string.imports_heading_empty)
            counts.new == 0 -> stringResource(R.string.imports_heading_nothing)
            else -> pluralStringResource(R.plurals.imports_heading_new, counts.new, counts.new)
        }
    val facts =
        listOfNotNull(
            counts.duplicate.takeIf { it > 0 }?.let { stringResource(R.string.imports_counts_there, it) },
            counts.replacesMirror.takeIf { it > 0 }?.let { pluralStringResource(R.plurals.imports_fact_mirror, it, it) },
            counts.replacesManual.takeIf { it > 0 }?.let { stringResource(R.string.imports_fact_manual, it) },
            stringResource(R.string.imports_fact_into, page.account.name),
        ).joinToString(" · ")
    val period = page.statement?.let { formatPeriod(it.fromDate, it.toDate, formats) }
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(heading, style = MaterialTheme.typography.headlineSmall)
        Text(facts, style = MaterialTheme.typography.bodyLarge)
        Text(
            listOfNotNull(page.fileName, period).joinToString(" · "),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

/** What to know before importing: an earlier import, another account, warnings and errors. */
@Composable
private fun Notices(
    page: ImportPendingPage,
    busy: Boolean,
    onChangeAccount: (String) -> Unit,
) {
    val formats = LocalFormats.current
    val step = previewStep(page)
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        page.alreadyImportedAt?.let {
            Text(
                stringResource(R.string.imports_already_text, formatDateTime(it, formats.locale)),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        page.matchingAccount?.let { match ->
            SectionCard {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(stringResource(R.string.imports_matching_text, match.name), style = MaterialTheme.typography.titleSmall)
                    OutlinedButton(onClick = { onChangeAccount(match.id) }, enabled = !busy) {
                        Text(stringResource(R.string.imports_matching_action, match.name))
                    }
                }
            }
        }
        if (page.warnings.isNotEmpty() || page.balanceWarnings.isNotEmpty()) WarningsCard(page)
        if (step == PreviewStep.SetUpColumns) {
            Text(stringResource(R.string.imports_needs_mapping), style = MaterialTheme.typography.bodyMedium)
        }
        if (step == PreviewStep.CheckColumns) {
            Text(stringResource(R.string.imports_check_mapping), style = MaterialTheme.typography.bodyMedium)
        }
        val errors = otherErrors(page.errors)
        if (errors.isNotEmpty()) {
            SectionCard {
                Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    Icon(Icons.Outlined.ErrorOutline, contentDescription = null, tint = MaterialTheme.colorScheme.error)
                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        errors.forEach { Text(it, style = MaterialTheme.typography.bodyMedium) }
                    }
                }
            }
        }
    }
}

@Composable
private fun WarningsCard(page: ImportPendingPage) {
    val formats = LocalFormats.current
    SectionCard {
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Icon(Icons.Outlined.WarningAmber, contentDescription = null, tint = MaterialTheme.kept.warning)
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(stringResource(R.string.imports_warnings_title), style = MaterialTheme.typography.titleSmall)
                page.warnings.forEach {
                    Text(if (formats.hideAmounts) Amounts.mask(it) else it, style = MaterialTheme.typography.bodyMedium)
                }
                page.balanceWarnings.forEach { Text(balanceWarningText(it), style = MaterialTheme.typography.bodyMedium) }
            }
        }
    }
}

@Composable
private fun balanceWarningText(warning: ImportBalanceWarning): String {
    val formats = LocalFormats.current
    val date = formats.date(warning.date)
    val file = formats.money(warning.fileAmount, warning.currency)
    val ledger = formats.money(warning.ledgerAmount, warning.currency)
    return if (warning.code == "opening_mismatch") {
        stringResource(R.string.imports_balance_opening, file, date, ledger)
    } else {
        stringResource(R.string.imports_balance_closing, ledger, date, file)
    }
}

/** The payments of the file that were added by hand before, each as a pair with a "Same payment" switch. */
private fun LazyListScope.manualMatches(
    matches: List<ImportManualMatch>,
    separated: Set<String>,
    onSame: (String, Boolean) -> Unit,
) {
    if (matches.isEmpty()) return
    item(key = "manual-title") { SectionHeader(stringResource(R.string.imports_manual_title)) }
    items(matches, key = { "manual-${it.manual.id}" }) { match ->
        SectionCard(contentPadding = false) {
            val manual = match.manual
            PairSide(
                stringResource(R.string.imports_manual_statement),
                rowTitle(match.tx),
                match.tx.bookingDate,
                match.tx.amount,
                match.tx.currency,
            )
            RowDivider()
            PairSide(
                stringResource(R.string.imports_manual_hand),
                manual.counterpartyName?.takeIf { it.isNotBlank() } ?: manual.description?.takeIf { it.isNotBlank() } ?: "—",
                manual.bookingDate,
                manual.amount,
                manual.currency,
            )
            RowDivider()
            SwitchRow(
                title = stringResource(R.string.imports_manual_same),
                checked = manual.id !in separated,
                onCheckedChange = { onSame(manual.id, it) },
                modifier = Modifier.padding(horizontal = 16.dp),
            )
        }
    }
}

@Composable
private fun PairSide(
    label: String,
    title: String,
    date: String,
    amount: Long,
    currency: String,
) {
    ListRow(
        title = title,
        subtitle = "$label · ${LocalFormats.current.date(date)}",
        trailing = { AmountText(amount, currency, tone = AmountTone.SIGNED, showPlus = true) },
    )
}

/** The first new payments, and the way to the whole list. */
@Composable
private fun Sample(
    page: ImportPendingPage,
    onShowAll: () -> Unit,
    onShowNew: () -> Unit,
) {
    val sample = sampleRows(page.rows)
    Column {
        if (sample.isNotEmpty()) {
            SectionCard(contentPadding = false) {
                sample.forEachIndexed { index, row ->
                    if (index > 0) RowDivider()
                    PendingRow(row, labelNew = false)
                }
            }
        }
        if (sample.isEmpty() && page.counts.new > 0) {
            TextButton(onClick = onShowNew) { Text(stringResource(R.string.imports_show_new)) }
        }
        if (page.counts.total > sample.size) {
            TextButton(onClick = onShowAll) { Text(stringResource(R.string.imports_show_all, page.counts.total)) }
        }
    }
}

@Composable
private fun FilterRow(
    page: ImportPendingPage,
    selected: String,
    onSelect: (String) -> Unit,
) {
    Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        importFilters(page.counts).forEach { filter ->
            val name =
                stringResource(
                    when (filter.value) {
                        "new" -> R.string.imports_filter_new
                        "replaces_mirror" -> R.string.imports_filter_mirror
                        "duplicate" -> R.string.imports_filter_duplicates
                        else -> R.string.imports_filter_all
                    },
                )
            FilterChip(
                selected = selected == filter.value,
                onClick = { onSelect(filter.value) },
                label = { Text(stringResource(R.string.imports_filter_count, name, filter.count), maxLines = 1) },
            )
        }
    }
}

@Composable
private fun EmptyRows() {
    Text(
        stringResource(R.string.imports_rows_none),
        style = MaterialTheme.typography.bodyMedium,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.fillMaxWidth().padding(vertical = 24.dp),
    )
}

@Composable
private fun PendingRow(
    row: ImportPendingRow,
    labelNew: Boolean,
) {
    val formats = LocalFormats.current
    val status = ImportRowStatus.fromApi(row.status)
    val extra = listOfNotNull(rowSubtitle(row.tx), row.tx.reference?.takeIf { it.isNotBlank() }).joinToString(" · ")
    val label = statusLabel(status)?.takeIf { labelNew || status != ImportRowStatus.NEW }
    val duplicate = status == ImportRowStatus.DUPLICATE || status == ImportRowStatus.DUPLICATE_IN_FILE
    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(
                rowTitle(row.tx),
                style = MaterialTheme.typography.bodyLarge,
                color = if (duplicate) MaterialTheme.colorScheme.onSurfaceVariant else Color.Unspecified,
                modifier = Modifier.weight(1f),
                maxLines = 2,
            )
            AmountText(
                row.tx.amount,
                row.tx.currency,
                tone = if (duplicate) AmountTone.PLAIN else AmountTone.SIGNED,
                showPlus = true,
                style = MaterialTheme.typography.bodyLarge,
            )
        }
        if (extra.isNotEmpty()) {
            Text(extra, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 2)
        }
        Text(
            listOfNotNull(formats.date(row.tx.bookingDate), label?.let { stringResource(it) }).joinToString(" · "),
            style = MaterialTheme.typography.labelMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        if (duplicate && row.matchedBy == "legacy_id") {
            Text(
                stringResource(R.string.imports_status_legacy_note),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

/** Null for a status this version does not know: the row shows without a label. */
private fun statusLabel(status: ImportRowStatus): Int? =
    when (status) {
        ImportRowStatus.NEW -> R.string.imports_status_new
        ImportRowStatus.REPLACES_MIRROR -> R.string.imports_status_mirror
        ImportRowStatus.REPLACES_MANUAL -> R.string.imports_status_manual
        ImportRowStatus.DUPLICATE -> R.string.imports_status_duplicate
        ImportRowStatus.DUPLICATE_IN_FILE -> R.string.imports_status_duplicate_in_file
        ImportRowStatus.UNKNOWN -> null
    }

@Composable
private fun FileDetails(
    page: ImportPendingPage,
    open: Boolean,
    onToggle: () -> Unit,
) {
    SectionCard(contentPadding = false) {
        ListRow(
            title = stringResource(R.string.imports_details),
            onClick = onToggle,
            trailing = { Icon(if (open) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore, contentDescription = null) },
        )
        if (open) {
            RowDivider()
            Column(Modifier.padding(horizontal = 16.dp, vertical = 8.dp)) {
                KeyValueRow(stringResource(R.string.imports_format), formatName(page.format))
                ibanLabel(page.account.iban, LocalSession.current?.preferences?.ibanDisplay ?: "full")?.let {
                    KeyValueRow(stringResource(R.string.imports_account_iban), it)
                }
                BalanceRow(stringResource(R.string.imports_opening), page.statement?.openingBalance)
                BalanceRow(stringResource(R.string.imports_closing), page.statement?.closingBalance)
            }
        }
    }
}

@Composable
private fun BalanceRow(
    label: String,
    balance: ImportBalance?,
) {
    val formats = LocalFormats.current
    val value =
        if (balance == null) {
            stringResource(R.string.imports_not_in_file)
        } else {
            "${formats.money(balance.amount, balance.currency)}\n${formats.date(balance.date)}"
        }
    KeyValueRow(label, value)
}

@Composable
private fun ActionBar(
    step: PreviewStep,
    busy: Boolean,
    error: String?,
    onCancel: () -> Unit,
    onLeave: () -> Unit,
    onConfirm: () -> Unit,
    onMapping: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Surface(modifier.fillMaxWidth(), tonalElevation = 3.dp, shadowElevation = 3.dp) {
        Column(
            Modifier.navigationBarsPadding().padding(horizontal = 16.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            if (!error.isNullOrBlank()) Text(error, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodyMedium)
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                // Nothing to lose when there is nothing to import: the one button leaves without asking.
                val leaving = step == PreviewStep.Done || step == PreviewStep.AnotherFile
                if (!leaving) OutlinedButton(onClick = onCancel, enabled = !busy) { Text(stringResource(R.string.cancel)) }
                val onClick =
                    when (step) {
                        is PreviewStep.Import -> onConfirm
                        PreviewStep.Done, PreviewStep.AnotherFile -> onLeave
                        PreviewStep.SetUpColumns, PreviewStep.CheckColumns -> onMapping
                    }
                Button(onClick = onClick, enabled = !busy, modifier = Modifier.weight(1f)) {
                    if (busy) {
                        CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp, color = MaterialTheme.colorScheme.onPrimary)
                    } else {
                        Text(
                            when (step) {
                                is PreviewStep.Import -> pluralStringResource(R.plurals.imports_confirm, step.count, step.count)
                                PreviewStep.Done -> stringResource(R.string.imports_done)
                                PreviewStep.AnotherFile -> stringResource(R.string.imports_another_file)
                                PreviewStep.SetUpColumns -> stringResource(R.string.imports_set_up_columns)
                                PreviewStep.CheckColumns -> stringResource(R.string.imports_check_columns)
                            },
                            maxLines = 1,
                        )
                    }
                }
            }
        }
    }
}
