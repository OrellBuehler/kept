package ch.orellbuehler.kept.ui.payments

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.selection.toggleable
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExtendedFloatingActionButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import ch.orellbuehler.kept.DownloadedFile
import ch.orellbuehler.kept.FormBody
import ch.orellbuehler.kept.KeptException
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.PaymentsPage
import ch.orellbuehler.kept.model.PaymentsTx
import ch.orellbuehler.kept.model.load
import ch.orellbuehler.kept.ui.accounts.CategoryLine
import ch.orellbuehler.kept.ui.accounts.ReceiptClip
import ch.orellbuehler.kept.ui.common.Load
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.common.PageViewModel
import ch.orellbuehler.kept.ui.common.UiEvent
import ch.orellbuehler.kept.ui.common.keptViewModel
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.AmountTone
import ch.orellbuehler.kept.ui.components.ListRow
import ch.orellbuehler.kept.ui.components.LoadMore
import ch.orellbuehler.kept.ui.components.PageScaffold
import ch.orellbuehler.kept.ui.components.Pill
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes
import ch.orellbuehler.kept.ui.reports.export
import ch.orellbuehler.kept.ui.reports.shareExport
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import java.io.File

private const val PATH = "payments"
private const val UPCOMING_PREVIEW = 5

/** The payments of every account in one list. All state is the query: changing it loads the page again. */
class PaymentsViewModel(
    sdk: KeptSdk,
    private val query: MutableStateFlow<PaymentsQuery> = MutableStateFlow(PaymentsQuery()),
) : PageViewModel<PaymentsPage>(
        sdk,
        { it.load(PATH, query.value.toParams()) },
        fetchPart = { source, part -> source.load(PATH, query.value.toParams() + ("page" to part.toString())) },
    ) {
    val paymentsQuery: StateFlow<PaymentsQuery> = query.asStateFlow()

    init {
        followPaymentQueue(sdk.paymentQueue)
    }

    /** Applies the filters or the sort and starts the list over. */
    fun apply(next: PaymentsQuery) {
        clearSelection()
        query.value = next
        restart()
    }

    private val mutableSelected = MutableStateFlow<Set<String>>(emptySet())

    /** The rows picked to give them one category. */
    val selected: StateFlow<Set<String>> = mutableSelected.asStateFlow()

    fun toggle(id: String) = mutableSelected.update { if (id in it) it - id else it + id }

    fun select(ids: List<String>) {
        mutableSelected.value = ids.toSet()
    }

    fun clearSelection() = select(emptyList())

    /** Gives the payments the category, or none. [changed] words the number the server changed. */
    fun categorize(
        ids: List<String>,
        categoryId: String?,
        changed: (Int) -> String,
    ) {
        val form = FormBody()
        categorizeFields(ids, categoryId).forEach { (name, value) -> form.add(name, value) }
        submit(PATH, "categorize", form, showRefusal = true) { result ->
            clearSelection()
            categorizedCount(result.json)?.let { message(changed(it)) }
        }
    }

    private val mutableExporting = MutableStateFlow(false)

    /** True while the CSV is downloaded. */
    val exporting: StateFlow<Boolean> = mutableExporting.asStateFlow()

    private val exports = Channel<DownloadedFile>(Channel.BUFFERED)

    /** A downloaded CSV that is ready to be shared, once each. */
    val exported: Flow<DownloadedFile> = exports.receiveAsFlow()

    /** Downloads everything the filters match. */
    fun export(cacheDir: File) {
        if (mutableExporting.value) return
        mutableExporting.value = true
        viewModelScope.launch {
            try {
                exports.trySend(sdk.export("payments/export", query.value.toParams(), cacheDir))
            } catch (e: KeptException) {
                message(e.message.orEmpty())
            } finally {
                mutableExporting.value = false
            }
        }
    }

    private var added: Int? = null

    /** Whether a payment was added since the screen last looked; [count] is the navigator's. */
    fun sawAdded(count: Int): Boolean {
        val more = added?.let { count > it } == true
        added = count
        return more
    }

    /** A message of the payment opened over the list, or of the share sheet. */
    fun show(text: String) = message(text)
}

/** Every payment of every account, newest first, with what is still expected on top. */
@Composable
fun PaymentsScreen(
    nav: Navigator,
    initial: PaymentsQuery = PaymentsQuery(),
    onBack: (() -> Unit)? = nav::back,
) {
    val vm = keptViewModel { PaymentsViewModel(it, MutableStateFlow(initial)) }
    val state by vm.state.collectAsStateWithLifecycle()
    val query by vm.paymentsQuery.collectAsStateWithLifecycle()
    var filtersOpen by remember { mutableStateOf(false) }
    // Account and transaction id of the payment shown over the list.
    var opened by rememberSaveable { mutableStateOf<Pair<String, String>?>(null) }
    val selected by vm.selected.collectAsStateWithLifecycle()
    val shown = (state as? Load.Ready)?.value
    // Only rows on screen count: one that is gone after a reload is no longer picked.
    val picked =
        shown
            ?.transactions
            ?.items
            .orEmpty()
            .map { it.id }
            .filter { it in selected }
    BackHandler(enabled = picked.isNotEmpty(), onBack = vm::clearSelection)
    val exporting by vm.exporting.collectAsStateWithLifecycle()
    val context = LocalContext.current
    val exportTitle = stringResource(R.string.reports_export_title)
    val noExportTarget = stringResource(R.string.reports_no_export_target)
    val addedMessage = stringResource(R.string.payments_added)
    val keptMessage = stringResource(R.string.payments_kept)
    LaunchedEffect(vm, nav.paymentsAdded) {
        if (vm.sawAdded(nav.paymentsAdded)) {
            if (!nav.lastAddedWaits) vm.refresh()
            vm.show(if (nav.lastAddedWaits) keptMessage else addedMessage)
        }
    }
    LaunchedEffect(vm) {
        vm.exported.collect { if (!shareExport(context, it, exportTitle)) vm.show(noExportTarget) }
    }

    PageScaffold(
        title =
            if (picked.isEmpty()) {
                stringResource(R.string.payments_title)
            } else {
                stringResource(R.string.payments_selected, picked.size)
            },
        state = state,
        onRefresh = vm::refresh,
        onBack = if (picked.isEmpty()) onBack else vm::clearSelection,
        actions = {
            when {
                shown == null -> Unit
                picked.isNotEmpty() -> SelectionActions(shown, picked, vm)
                else -> PaymentsMenu(exporting) { vm.export(context.cacheDir) }
            }
        },
        floatingActionButton = {
            // Also without the list: adding works offline.
            if (state !is Load.Loading && picked.isEmpty()) {
                ExtendedFloatingActionButton(
                    text = { Text(stringResource(R.string.payments_add)) },
                    icon = { Icon(Icons.Outlined.Add, contentDescription = null) },
                    onClick = nav::addPayment,
                )
            }
        },
        events = vm.events,
        onEvent = { if (it is UiEvent.Navigate) nav.openWebPath(it.webPath, replace = true) },
    ) { page, padding ->
        val groups =
            remember(page.transactions.items, query.sort) { paymentGroups(page.transactions.items, query.sort == PaymentsSort.DATE) }
        LazyColumn(contentPadding = padding, verticalArrangement = Arrangement.spacedBy(12.dp)) {
            item {
                Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    if (exporting) {
                        LinearProgressIndicator(Modifier.fillMaxWidth())
                        Text(stringResource(R.string.reports_exporting), style = MaterialTheme.typography.bodySmall)
                    }
                    if (!query.hasFilters) WaitingPayments(onMessage = vm::show)
                    UpcomingCard(page, nav)
                    SearchRow(query, onApply = vm::apply, onFilters = { filtersOpen = true })
                    ActiveFilters(query, page, onApply = vm::apply)
                    page.filterErrors.values.flatten().forEach {
                        Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
                    }
                    Totals(page, query)
                    if (page.transactions.total == 0) {
                        SectionCard(contentPadding = false) {
                            EmptyPayments(
                                query.hasFilters,
                                onClear = { vm.apply(query.cleared()) },
                                onAccounts = { nav.open(Routes.ACCOUNTS) },
                            )
                        }
                    }
                }
            }
            items(groups, key = { it.items.first().id }) { group ->
                PaymentGroupCard(group, picked.toSet(), page.categories.isNotEmpty(), vm) { opened = it.accountId to it.id }
            }
            item { LoadMore(vm) }
        }
        if (filtersOpen) {
            FiltersSheet(
                initial = query,
                page = page,
                onDismiss = { filtersOpen = false },
                onApply = {
                    filtersOpen = false
                    vm.apply(it)
                },
            )
        }
    }

    opened?.let { (accountId, transactionId) ->
        PaymentSheet(accountId, transactionId, nav, onMessage = vm::show) { changed ->
            opened = null
            if (changed) vm.refresh()
        }
    }
}

@Composable
private fun UpcomingCard(
    page: PaymentsPage,
    nav: Navigator,
) {
    if (page.upcoming.isEmpty()) return
    val formats = LocalFormats.current
    var open by rememberSaveable { mutableStateOf(false) }
    var all by rememberSaveable { mutableStateOf(false) }
    val shown = if (all) page.upcoming else page.upcoming.take(UPCOMING_PREVIEW)
    val next = page.upcoming.first()
    val days = pluralStringResource(R.plurals.payments_days, page.upcomingDays, page.upcomingDays)
    SectionCard(contentPadding = false) {
        ListRow(
            title = pluralStringResource(R.plurals.payments_upcoming, page.upcoming.size, days, page.upcoming.size),
            subtitle = stringResource(R.string.payments_upcoming_next, formats.date(next.date), next.label),
            onClick = { open = !open },
        ) {
            AmountText(next.amount, next.currency, tone = AmountTone.SIGNED, showPlus = next.amount != 0L)
            Icon(if (open) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore, contentDescription = null)
        }
        if (!open) return@SectionCard
        shown.forEach { item ->
            RowDivider()
            ListRow(
                title = item.label,
                subtitle = "${formats.date(item.date)} · ${item.accountName ?: stringResource(R.string.payments_no_account)}",
                onClick = upcomingRoute(item.source, item.ref)?.let { route -> { nav.open(route) } },
            ) {
                AmountText(item.amount, item.currency, tone = AmountTone.SIGNED, showPlus = item.amount != 0L)
                Pill(stringResource(upcomingSourceLabel(item.source)))
            }
        }
        if (page.upcoming.size > UPCOMING_PREVIEW) {
            RowDivider()
            TextButton(onClick = { all = !all }, modifier = Modifier.padding(horizontal = 8.dp)) {
                Text(
                    if (all) {
                        stringResource(R.string.payments_upcoming_show_less)
                    } else {
                        stringResource(R.string.payments_upcoming_show_all, page.upcoming.size)
                    },
                )
            }
        }
    }
}

/** Money in and out of everything the filters match, one quiet line per currency: currencies are never added up. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun Totals(
    page: PaymentsPage,
    query: PaymentsQuery,
) {
    if (page.totals.isEmpty()) return
    val style = MaterialTheme.typography.bodySmall
    val muted = MaterialTheme.colorScheme.onSurfaceVariant
    Column(Modifier.padding(horizontal = 16.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
        page.totals.map(::withoutTransfers).forEach { total ->
            FlowRow(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Text(pluralStringResource(R.plurals.payments_total_count, total.count, total.count), style = style, color = muted)
                Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    Text(stringResource(R.string.payments_money_in), style = style, color = muted)
                    AmountText(total.inflow, total.currency, tone = AmountTone.SIGNED, showPlus = total.inflow != 0L, style = style)
                }
                Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    Text(stringResource(R.string.payments_money_out), style = style, color = muted)
                    AmountText(total.outflow, total.currency, style = style)
                }
            }
        }
        val leftOut = transfersLeftOut(page.totals)
        if (leftOut > 0) {
            Text(pluralStringResource(R.plurals.payments_transfers_left_out, leftOut, leftOut), style = style, color = muted)
        } else if (showsTotalsNote(page.totals, query)) {
            Text(stringResource(totalsNote(query)), style = style, color = muted)
        }
    }
}

@Composable
private fun PaymentGroupCard(
    group: PaymentGroup,
    picked: Set<String>,
    selectable: Boolean,
    vm: PaymentsViewModel,
    onOpen: (PaymentsTx) -> Unit,
) {
    val formats = LocalFormats.current
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        group.day?.let {
            Text(
                formats.date(it),
                modifier = Modifier.padding(horizontal = 16.dp).semantics { heading() },
                style = MaterialTheme.typography.labelLarge,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        SectionCard(contentPadding = false) {
            group.items.forEachIndexed { index, tx ->
                if (index > 0) RowDivider()
                val detail = if (group.day == null) "${formats.date(tx.bookingDate)} · ${tx.accountName}" else tx.accountName
                when {
                    picked.isNotEmpty() ->
                        PaymentRow(
                            tx,
                            detail,
                            Modifier.toggleable(tx.id in picked, role = Role.Checkbox) { vm.toggle(tx.id) },
                            tx.id in picked,
                        )
                    !selectable -> PaymentRow(tx, detail, Modifier.clickable { onOpen(tx) })
                    else ->
                        PaymentRow(
                            tx,
                            detail,
                            Modifier.combinedClickable(
                                onLongClickLabel = stringResource(R.string.payments_select),
                                onLongClick = { vm.toggle(tx.id) },
                                onClick = { onOpen(tx) },
                            ),
                        )
                }
            }
        }
    }
}

@Composable
private fun EmptyPayments(
    filtered: Boolean,
    onClear: () -> Unit,
    onAccounts: () -> Unit,
) {
    Column(Modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(
            stringResource(if (filtered) R.string.payments_no_match_title else R.string.payments_empty_title),
            style = MaterialTheme.typography.titleSmall,
        )
        Text(
            stringResource(if (filtered) R.string.payments_no_match_text else R.string.payments_empty_text),
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        if (filtered) {
            OutlinedButton(onClick = onClear) { Text(stringResource(R.string.payments_clear_filters)) }
        } else {
            Button(onClick = onAccounts) { Text(stringResource(R.string.nav_accounts)) }
        }
    }
}

/** Counterparty (else description), [detail] (the account), category when there is one, and the signed amount. */
@Composable
private fun PaymentRow(
    tx: PaymentsTx,
    detail: String,
    modifier: Modifier,
    checked: Boolean? = null,
) {
    Row(
        modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        if (checked != null) Checkbox(checked = checked, onCheckedChange = null)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(
                    paymentTitle(tx) ?: stringResource(R.string.payments_no_description),
                    style = MaterialTheme.typography.bodyLarge,
                    fontWeight = FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                if (tx.receipts > 0) ReceiptClip(tx.receipts)
            }
            Text(
                detail,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            val uncategorised = if (tx.splits.isEmpty()) null else stringResource(R.string.accounts_uncategorized)
            (tx.categoryName?.takeIf { it.isNotBlank() } ?: uncategorised)?.let { CategoryLine(it, tx.splits.size) }
        }
        AmountText(tx.amount, tx.currency, tone = AmountTone.SIGNED, showPlus = true, style = MaterialTheme.typography.bodyLarge)
    }
}

@Composable
private fun PaymentsMenu(
    exporting: Boolean,
    onExport: () -> Unit,
) {
    var open by remember { mutableStateOf(false) }
    Box {
        IconButton(onClick = { open = true }) {
            Icon(Icons.Outlined.MoreVert, contentDescription = stringResource(R.string.more_actions))
        }
        DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
            DropdownMenuItem(
                text = { Text(stringResource(R.string.payments_export_csv)) },
                enabled = !exporting,
                onClick = {
                    open = false
                    onExport()
                },
            )
        }
    }
}

/** "Select all" and the one category for the picked payments. */
@Composable
private fun SelectionActions(
    page: PaymentsPage,
    picked: List<String>,
    vm: PaymentsViewModel,
) {
    val busy by vm.busy.collectAsStateWithLifecycle()
    val resources = LocalResources.current
    var open by remember { mutableStateOf(false) }

    fun categorize(categoryId: String?) {
        open = false
        val message = if (categoryId == null) R.plurals.payments_category_cleared else R.plurals.payments_categorized
        vm.categorize(picked, categoryId) { resources.getQuantityString(message, it, it) }
    }

    TextButton(onClick = { vm.select(page.transactions.items.map { it.id }) }) { Text(stringResource(R.string.payments_select_all)) }
    Box {
        TextButton(onClick = { open = true }, enabled = !busy) { Text(stringResource(R.string.payments_category)) }
        DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
            categoryOptions(page.categories).forEach { option ->
                DropdownMenuItem(text = { Text(option.label) }, onClick = { categorize(option.id) })
            }
            DropdownMenuItem(text = { Text(stringResource(R.string.payments_no_category)) }, onClick = { categorize(null) })
        }
    }
}
