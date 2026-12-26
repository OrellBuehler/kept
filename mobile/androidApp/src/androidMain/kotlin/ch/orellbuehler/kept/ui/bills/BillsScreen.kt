package ch.orellbuehler.kept.ui.bills

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ReceiptLong
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExtendedFloatingActionButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import ch.orellbuehler.kept.FormBody
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.ApiJson
import ch.orellbuehler.kept.model.BillItem
import ch.orellbuehler.kept.model.BillMatchResult
import ch.orellbuehler.kept.model.BillSuggestion
import ch.orellbuehler.kept.model.BillsPage
import ch.orellbuehler.kept.model.load
import ch.orellbuehler.kept.ui.common.Load
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.common.PageViewModel
import ch.orellbuehler.kept.ui.common.UiEvent
import ch.orellbuehler.kept.ui.common.keptViewModel
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.Choice
import ch.orellbuehler.kept.ui.components.ChoiceField
import ch.orellbuehler.kept.ui.components.IconBadge
import ch.orellbuehler.kept.ui.components.ListRow
import ch.orellbuehler.kept.ui.components.LoadMore
import ch.orellbuehler.kept.ui.components.MessagePane
import ch.orellbuehler.kept.ui.components.PageScaffold
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.components.SectionHeader
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes
import ch.orellbuehler.kept.ui.theme.kept
import kotlinx.coroutines.flow.MutableStateFlow

data class BillsFilter(
    val q: String = "",
    val status: String = "all",
)

class BillsViewModel(
    sdk: KeptSdk,
    private val filter: MutableStateFlow<BillsFilter> = MutableStateFlow(BillsFilter()),
) : PageViewModel<BillsPage>(
        sdk,
        { it.load("bills", billListQuery(filter.value.q, filter.value.status, 1)) },
        fetchPart = { source, part -> source.load("bills", billListQuery(filter.value.q, filter.value.status, part)) },
    ) {
    fun search(
        q: String,
        status: String,
    ) {
        filter.value = BillsFilter(q.trim(), status)
        restart()
    }

    fun matchNow(matchedMessage: (Int) -> String) {
        submit("bills", "matchNow", showRefusal = true) { result ->
            val matched = runCatching { ApiJson.decodeFromString<BillMatchResult>(result.json).matched }.getOrDefault(0)
            message(matchedMessage(matched))
        }
    }

    fun confirm(suggestion: BillSuggestion) {
        submit(
            "bills",
            "confirmSuggestion",
            FormBody()
                .set("billId", suggestion.billId)
                .set("transactionId", suggestion.transactionId)
                .set(
                    "amount",
                    ch.orellbuehler.kept.Amounts
                        .toInput(suggestion.amount, suggestion.bill.currency),
                ),
            showRefusal = true,
        )
    }

    fun dismiss(suggestion: BillSuggestion) {
        submit(
            "bills",
            "dismissSuggestion",
            FormBody().set("billId", suggestion.billId).set("transactionId", suggestion.transactionId),
            showRefusal = true,
        )
    }
}

/** The bills tab: what is still to pay, or every bill with search and filter. */
@Composable
fun BillsScreen(nav: Navigator) {
    val vm = keptViewModel { BillsViewModel(it) }
    val state by vm.state.collectAsStateWithLifecycle()
    val busy by vm.busy.collectAsStateWithLifecycle()
    var showAll by rememberSaveable { mutableStateOf(false) }
    val empty = (state as? Load.Ready)?.value?.counts?.total == 0
    PageScaffold(
        title = stringResource(R.string.nav_bills),
        state = state,
        onRefresh = vm::refresh,
        events = vm.events,
        onEvent = { if (it is UiEvent.Navigate) nav.openWebPath(it.webPath) },
        floatingActionButton = {
            if (!empty) {
                ExtendedFloatingActionButton(
                    onClick = { nav.open(Routes.BILL_NEW) },
                    icon = { Icon(Icons.Outlined.Add, contentDescription = null) },
                    text = { Text(stringResource(R.string.bills_add)) },
                )
            }
        },
    ) { page, padding ->
        LazyColumn(Modifier.fillMaxSize(), contentPadding = padding, verticalArrangement = Arrangement.spacedBy(12.dp)) {
            item { MatchingNotices(page, busy, vm) }
            if (page.counts.total == 0) {
                item {
                    MessagePane(
                        icon = Icons.AutoMirrored.Outlined.ReceiptLong,
                        title = stringResource(R.string.bills_empty_title),
                        text = stringResource(R.string.bills_empty_text),
                        modifier = Modifier.padding(top = 24.dp),
                        action = stringResource(R.string.bills_add),
                        onAction = { nav.open(Routes.BILL_NEW) },
                    )
                }
            } else {
                item { ViewChoice(page, showAll) { showAll = it } }
                if (showAll) allBills(page, vm, nav) else toPay(page, busy, vm, nav)
            }
        }
    }
}

/** Automatic matching: what it could link, or that it did not run. */
@Composable
private fun MatchingNotices(
    page: BillsPage,
    busy: Boolean,
    vm: BillsViewModel,
) {
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        if (page.autoMatchPending > 0) {
            val resources = LocalContext.current.resources
            SectionCard {
                Text(pluralStringResource(R.plurals.bills_auto_match, page.autoMatchPending, page.autoMatchPending))
                Button(
                    onClick = { vm.matchNow { n -> resources.getQuantityString(R.plurals.bills_matched, n, n) } },
                    enabled = !busy,
                    modifier = Modifier.padding(top = 8.dp),
                ) { Text(stringResource(R.string.bills_match_now)) }
            }
        }
        if (page.matchingFailed) {
            SectionCard { Text(stringResource(R.string.bills_matching_failed), color = MaterialTheme.colorScheme.error) }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ViewChoice(
    page: BillsPage,
    showAll: Boolean,
    onSelect: (Boolean) -> Unit,
) {
    val labels =
        listOf(
            stringResource(R.string.bills_view_to_pay, billsToPay(page).size),
            stringResource(R.string.bills_view_all, page.counts.total),
        )
    SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth()) {
        labels.forEachIndexed { index, label ->
            SegmentedButton(
                selected = showAll == (index == 1),
                onClick = { onSelect(index == 1) },
                shape = SegmentedButtonDefaults.itemShape(index, labels.size),
            ) { Text(label) }
        }
    }
}

private fun LazyListScope.toPay(
    page: BillsPage,
    busy: Boolean,
    vm: BillsViewModel,
    nav: Navigator,
) {
    val bills = billsToPay(page)
    val suggested = page.suggestions.map { it.billId }.toSet()
    if (bills.any { !it.isCreditNote }) {
        item {
            OutlinedButton(onClick = { nav.open(Routes.BILLS_PAY) }, modifier = Modifier.fillMaxWidth()) {
                Text(stringResource(R.string.pay_bills_title))
            }
        }
    }
    item {
        if (bills.isEmpty()) {
            SectionCard { HintText(stringResource(R.string.bills_nothing_to_pay)) }
        } else {
            BillList(bills, nav, suggested)
        }
    }
    if (page.suggestions.isNotEmpty()) {
        item { SectionHeader(stringResource(R.string.bills_suggestions)) }
        items(suggestionGroups(page.suggestions), key = { it.first().transactionId }) { group ->
            SuggestionCard(group, busy, vm, nav)
        }
    }
    if (page.suggestionsTruncated && !page.matchingFailed) {
        item { HintText(stringResource(R.string.bills_matching_truncated)) }
    }
    if (page.groups.awaitingRefund.isNotEmpty()) {
        item { SectionHeader(stringResource(R.string.bills_group_refund)) }
        item { BillList(page.groups.awaitingRefund, nav) }
    }
}

private fun LazyListScope.allBills(
    page: BillsPage,
    vm: BillsViewModel,
    nav: Navigator,
) {
    item { SearchBar(page, vm) }
    if (page.list.total == 0) {
        item {
            val filtered = page.query.q.isNotEmpty() || page.query.status != "all"
            MessagePane(
                icon = Icons.Outlined.Search,
                title = stringResource(R.string.bills_no_match_title),
                text = stringResource(R.string.bills_no_match_text),
                modifier = Modifier.padding(top = 16.dp),
                action = if (filtered) stringResource(R.string.bills_clear_filter) else null,
                onAction = { vm.search("", "all") },
            )
        }
    }
    items(page.list.items, key = { it.id }) { bill -> BillList(listOf(bill), nav) }
    item { LoadMore(vm) }
}

@Composable
private fun BillList(
    bills: List<BillItem>,
    nav: Navigator,
    suggested: Set<String> = emptySet(),
) {
    SectionCard(contentPadding = false) {
        bills.forEachIndexed { index, bill ->
            if (index > 0) RowDivider()
            BillRow(bill, nav, paymentFound = bill.id in suggested)
        }
    }
}

/** One payment and every bill it could have paid, each with a yes and a no. */
@Composable
private fun SuggestionCard(
    group: List<BillSuggestion>,
    busy: Boolean,
    vm: BillsViewModel,
    nav: Navigator,
) {
    val formats = LocalFormats.current
    val several = group.size > 1
    SectionCard {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            SuggestionPayment(group.first().transaction)
            if (several) HintText(stringResource(R.string.bills_fits_several, group.size))
            if (sameBillTwice(group)) {
                HintText(stringResource(R.string.bills_entered_twice), color = MaterialTheme.kept.warning)
            }
            group.forEach { suggestion ->
                val bill = suggestion.bill
                RowDivider()
                Column(Modifier.fillMaxWidth().clickable { nav.open(Routes.bill(bill.id)) }) {
                    Text(
                        bill.creditorName ?: stringResource(R.string.bills_unnamed_creditor),
                        style = MaterialTheme.typography.titleSmall,
                        color = MaterialTheme.colorScheme.primary,
                    )
                    val parts =
                        listOfNotNull(
                            bill.amount?.let { formats.money(it, bill.currency) } ?: stringResource(R.string.bills_open_amount),
                            bill.dueDate?.let { stringResource(R.string.bills_due, formats.date(it)) }
                                ?: stringResource(R.string.bills_no_due_date),
                            bill.invoiceNumber?.let { stringResource(R.string.bills_number, it) },
                        )
                    HintText(parts.joinToString(" · "))
                }
                SuggestionReason(suggestion, onBillPage = false, otherBills = !several)
                SuggestionButtons(
                    several = several,
                    primary = false,
                    busy = busy,
                    onConfirm = { vm.confirm(suggestion) },
                    onDismiss = { vm.dismiss(suggestion) },
                )
            }
        }
    }
}

@Composable
private fun SearchBar(
    page: BillsPage,
    vm: BillsViewModel,
) {
    var text by rememberSaveable { mutableStateOf(page.query.q) }
    val status = page.query.status
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        OutlinedTextField(
            value = text,
            onValueChange = { text = it },
            modifier = Modifier.fillMaxWidth(),
            placeholder = { Text(stringResource(R.string.bills_search_placeholder)) },
            leadingIcon = { Icon(Icons.Outlined.Search, contentDescription = null) },
            trailingIcon = {
                if (text.isNotEmpty()) {
                    IconButton(onClick = {
                        text = ""
                        vm.search("", status)
                    }) { Icon(Icons.Outlined.Close, contentDescription = stringResource(R.string.clear)) }
                }
            },
            singleLine = true,
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
            keyboardActions = KeyboardActions(onSearch = { vm.search(text, status) }),
        )
        ChoiceField(
            label = stringResource(R.string.bills_filter_status),
            options = billStatusFilters.map { Choice(it, stringResource(filterLabel(it))) },
            selected = status,
            onSelect = { vm.search(text, it) },
            modifier = Modifier.fillMaxWidth(),
        )
    }
}

private fun filterLabel(status: String): Int =
    when (status) {
        "open" -> R.string.bills_status_open
        "overdue" -> R.string.bills_filter_overdue
        "paid" -> R.string.bills_status_paid
        "refund" -> R.string.bills_status_credit_due
        "cancelled" -> R.string.bills_status_cancelled
        else -> R.string.bills_filter_all
    }

/** A bill in a list: who, when it is due in words, and how much. */
@Composable
private fun BillRow(
    bill: BillItem,
    nav: Navigator,
    paymentFound: Boolean,
) {
    val formats = LocalFormats.current
    val hint = dueHint(bill)
    val parts =
        buildList {
            add(bill.dueDate?.let { stringResource(R.string.bills_due, formats.date(it)) } ?: stringResource(R.string.bills_no_due_date))
            hint?.let { add(dueHintText(it)) }
            if (bill.isCreditNote) add(stringResource(R.string.bills_kind_credit_note))
            bill.invoiceNumber?.let { add(stringResource(R.string.bills_number, it)) }
        }
    ListRow(
        title = bill.creditorName ?: stringResource(R.string.bills_unnamed_creditor),
        subtitle = parts.joinToString(" · "),
        leading = {
            IconBadge(
                Icons.AutoMirrored.Outlined.ReceiptLong,
                tint = if (bill.overdue) MaterialTheme.kept.negative else MaterialTheme.colorScheme.primary,
            )
        },
        onClick = { nav.open(Routes.bill(bill.id)) },
    ) {
        if (bill.amount != null) {
            AmountText(bill.amount, bill.currency, style = MaterialTheme.typography.bodyLarge)
        } else {
            Text(stringResource(R.string.bills_open_amount), style = MaterialTheme.typography.bodySmall)
        }
        if (showsRemaining(bill) && bill.remaining != null) {
            HintText(stringResource(R.string.bills_remaining, formats.money(bill.remaining, bill.currency)))
        }
        if (paymentFound) HintText(stringResource(R.string.bills_payment_found), color = MaterialTheme.kept.positive)
        if (bill.status != "open") StatusPill(bill.status, Modifier.padding(top = 4.dp))
    }
}
