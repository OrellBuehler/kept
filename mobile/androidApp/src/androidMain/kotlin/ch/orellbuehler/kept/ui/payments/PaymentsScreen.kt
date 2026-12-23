package ch.orellbuehler.kept.ui.payments

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material3.Button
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
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.PaymentsPage
import ch.orellbuehler.kept.model.PaymentsTx
import ch.orellbuehler.kept.model.load
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.common.PageViewModel
import ch.orellbuehler.kept.ui.common.UiEvent
import ch.orellbuehler.kept.ui.common.keptViewModel
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.AmountTone
import ch.orellbuehler.kept.ui.components.ListRow
import ch.orellbuehler.kept.ui.components.PageScaffold
import ch.orellbuehler.kept.ui.components.Pill
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.ScrollColumn
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

private const val PATH = "payments"
private const val UPCOMING_PREVIEW = 5

/** The payments of every account in one list. All state is the query: changing it loads the page again. */
class PaymentsViewModel(
    sdk: KeptSdk,
    private val query: MutableStateFlow<PaymentsQuery> = MutableStateFlow(PaymentsQuery()),
) : PageViewModel<PaymentsPage>(sdk, { it.load(PATH, query.value.toParams()) }) {
    val paymentsQuery: StateFlow<PaymentsQuery> = query.asStateFlow()

    /** Applies the filters or the sort and goes back to the first page. */
    fun apply(next: PaymentsQuery) {
        query.value = next.copy(page = 1)
        refresh()
    }

    fun goToPage(page: Int) {
        query.value = query.value.copy(page = page.coerceAtLeast(1))
        refresh()
    }

    /** A message of the payment opened over the list. */
    fun show(text: String) = message(text)
}

/** Every payment of every account, newest first, with what is still expected on top. */
@Composable
fun PaymentsScreen(nav: Navigator) {
    val vm = keptViewModel { PaymentsViewModel(it) }
    val state by vm.state.collectAsStateWithLifecycle()
    val query by vm.paymentsQuery.collectAsStateWithLifecycle()
    var filtersOpen by remember { mutableStateOf(false) }
    // Account and transaction id of the payment shown over the list.
    var opened by rememberSaveable { mutableStateOf<Pair<String, String>?>(null) }

    PageScaffold(
        title = stringResource(R.string.payments_title),
        state = state,
        onRefresh = vm::refresh,
        onBack = nav::back,
        events = vm.events,
        onEvent = { if (it is UiEvent.Navigate) nav.openWebPath(it.webPath, replace = true) },
    ) { page, padding ->
        ScrollColumn(padding) {
            SearchRow(query, onApply = vm::apply, onFilters = { filtersOpen = true })
            ActiveFilters(query, page, onApply = vm::apply)
            page.filterErrors.values.flatten().forEach {
                Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
            }
            UpcomingCard(page, nav)
            TotalsCard(page)
            PaymentsCard(page, query, vm, nav) { opened = it.accountId to it.id }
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
    var open by rememberSaveable { mutableStateOf(true) }
    var all by rememberSaveable { mutableStateOf(false) }
    val shown = if (all) page.upcoming else page.upcoming.take(UPCOMING_PREVIEW)
    SectionCard(
        title = stringResource(R.string.payments_upcoming_title),
        subtitle = pluralStringResource(R.plurals.payments_upcoming_text, page.upcomingDays, page.upcomingDays),
        contentPadding = false,
        trailing = {
            IconButton(onClick = { open = !open }) {
                Icon(
                    if (open) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore,
                    contentDescription = stringResource(if (open) R.string.payments_collapse else R.string.payments_expand),
                )
            }
        },
    ) {
        if (!open) return@SectionCard
        shown.forEach { item ->
            RowDivider()
            val bill = item.ref?.takeIf { item.source == "bill" }
            ListRow(
                title = item.label,
                subtitle = "${formats.date(item.date)} · ${item.accountName ?: stringResource(R.string.payments_no_account)}",
                onClick = bill?.let { id -> { nav.open(Routes.bill(id)) } },
            ) {
                AmountText(item.amount, item.currency, tone = AmountTone.SIGNED, showPlus = item.amount != 0L)
                Pill(stringResource(if (item.source == "bill") R.string.payments_source_bill else R.string.payments_source_planned))
            }
        }
        if (page.upcoming.size > UPCOMING_PREVIEW) {
            RowDivider()
            TextButton(onClick = { all = !all }, modifier = Modifier.padding(horizontal = 8.dp)) {
                Text(
                    if (all) {
                        stringResource(
                            R.string.payments_upcoming_show_less,
                        )
                    } else {
                        stringResource(R.string.payments_upcoming_show_all, page.upcoming.size)
                    },
                )
            }
        }
    }
}

/** Money in and out of everything the filters match, one block per currency: currencies are never added up. */
@Composable
private fun TotalsCard(page: PaymentsPage) {
    if (page.totals.isEmpty()) return
    SectionCard {
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            page.totals.forEach { total ->
                Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Text(
                        pluralStringResource(R.plurals.payments_total_count, total.count, total.currency, total.count),
                        style = MaterialTheme.typography.labelLarge,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                        Column {
                            Text(
                                stringResource(R.string.payments_money_in),
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                            AmountText(
                                total.inflow,
                                total.currency,
                                tone = AmountTone.SIGNED,
                                showPlus = total.inflow != 0L,
                                style = MaterialTheme.typography.titleMedium,
                            )
                        }
                        Column(horizontalAlignment = Alignment.End) {
                            Text(
                                stringResource(R.string.payments_money_out),
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                            AmountText(
                                total.outflow,
                                total.currency,
                                tone = AmountTone.SIGNED,
                                showPlus = total.outflow != 0L,
                                style = MaterialTheme.typography.titleMedium,
                            )
                        }
                    }
                }
            }
            Text(
                stringResource(R.string.payments_totals_note),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@Composable
private fun PaymentsCard(
    page: PaymentsPage,
    query: PaymentsQuery,
    vm: PaymentsViewModel,
    nav: Navigator,
    onOpen: (PaymentsTx) -> Unit,
) {
    val list = page.transactions
    SectionCard(contentPadding = false) {
        if (list.total == 0) {
            EmptyPayments(query.hasFilters, onClear = { vm.apply(query.cleared()) }, onAccounts = { nav.open(Routes.ACCOUNTS) })
            return@SectionCard
        }
        list.items.forEachIndexed { index, tx ->
            if (index > 0) RowDivider()
            PaymentRow(tx) { onOpen(tx) }
        }
        if (list.pageCount > 1) {
            RowDivider()
            val first = (list.page - 1) * list.pageSize + 1
            val last = minOf(list.total, list.page * list.pageSize)
            Pager(list.page, list.pageCount, first, last, list.total, vm::goToPage)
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

/** Counterparty (else description), date and account, category when there is one, and the signed amount. */
@Composable
private fun PaymentRow(
    tx: PaymentsTx,
    onClick: () -> Unit,
) {
    val formats = LocalFormats.current
    Row(
        Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = 16.dp, vertical = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(
                paymentTitle(tx) ?: stringResource(R.string.payments_no_description),
                style = MaterialTheme.typography.bodyLarge,
                fontWeight = FontWeight.Medium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                "${formats.date(tx.bookingDate)} · ${tx.accountName}",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            tx.categoryName?.takeIf { it.isNotBlank() }?.let {
                Text(
                    it,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        AmountText(tx.amount, tx.currency, tone = AmountTone.SIGNED, showPlus = true, style = MaterialTheme.typography.bodyLarge)
    }
}

@Composable
private fun Pager(
    page: Int,
    pageCount: Int,
    first: Int,
    last: Int,
    total: Int,
    onPage: (Int) -> Unit,
) {
    Row(
        Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.SpaceBetween,
    ) {
        TextButton(onClick = { onPage(page - 1) }, enabled = page > 1) { Text(stringResource(R.string.payments_previous)) }
        Column(horizontalAlignment = Alignment.CenterHorizontally) {
            Text(stringResource(R.string.payments_range, first, last, total), style = MaterialTheme.typography.bodySmall)
            Text(
                stringResource(R.string.payments_page_of, page, pageCount),
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        TextButton(onClick = { onPage(page + 1) }, enabled = page < pageCount) { Text(stringResource(R.string.payments_next)) }
    }
}
