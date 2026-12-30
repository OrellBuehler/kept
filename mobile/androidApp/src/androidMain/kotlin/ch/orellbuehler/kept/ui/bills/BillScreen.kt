package ch.orellbuehler.kept.ui.bills

import android.text.format.Formatter
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.LinkOff
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.OpenInNew
import androidx.compose.material.icons.outlined.PhotoCamera
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.outlined.UploadFile
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import ch.orellbuehler.kept.Amounts
import ch.orellbuehler.kept.FormBody
import ch.orellbuehler.kept.KeptException
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.ApiJson
import ch.orellbuehler.kept.model.BillAllocation
import ch.orellbuehler.kept.model.BillCandidate
import ch.orellbuehler.kept.model.BillDetailPage
import ch.orellbuehler.kept.model.BillDraft
import ch.orellbuehler.kept.model.BillItem
import ch.orellbuehler.kept.model.BillReextractResult
import ch.orellbuehler.kept.model.BillSuggestion
import ch.orellbuehler.kept.model.BillTransaction
import ch.orellbuehler.kept.model.load
import ch.orellbuehler.kept.ui.common.Load
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.common.LocalSdk
import ch.orellbuehler.kept.ui.common.LocalSession
import ch.orellbuehler.kept.ui.common.PageViewModel
import ch.orellbuehler.kept.ui.common.UiEvent
import ch.orellbuehler.kept.ui.common.keptViewModel
import ch.orellbuehler.kept.ui.components.AmountField
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.AmountTone
import ch.orellbuehler.kept.ui.components.ConfirmDialog
import ch.orellbuehler.kept.ui.components.FormSheet
import ch.orellbuehler.kept.ui.components.KeyValueRow
import ch.orellbuehler.kept.ui.components.ListRow
import ch.orellbuehler.kept.ui.components.LoadMore
import ch.orellbuehler.kept.ui.components.PageScaffold
import ch.orellbuehler.kept.ui.components.Pill
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.ScrollColumn
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes
import ch.orellbuehler.kept.ui.theme.kept
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

private const val SEARCH_DELAY_MS = 300L

/** What a re-read of the document yielded, waiting to be reviewed in the edit form. */
data class BillReview(
    val draft: BillDraft,
    val source: String,
)

class BillViewModel(
    sdk: KeptSdk,
    private val id: String,
    private val search: MutableStateFlow<String> = MutableStateFlow(""),
) : PageViewModel<BillDetailPage>(
        sdk,
        { it.load("bills/$id", candidateQuery(search.value, 1)) },
        fetchPart = { source, part -> source.load("bills/$id", candidateQuery(search.value, part)) },
    ) {
    private val path = "bills/$id"

    private val mutableReview = MutableStateFlow<BillReview?>(null)
    val review: StateFlow<BillReview?> = mutableReview.asStateFlow()

    private val mutableDone = MutableStateFlow(0)

    /** Counts the saves of forms that are open in a sheet: a change tells the screen to close it. */
    val done: StateFlow<Int> = mutableDone.asStateFlow()

    fun clearReview() {
        mutableReview.value = null
    }

    fun notify(text: String) = message(text)

    /** Searches the payments that could be linked, from the first part. */
    fun searchCandidates(q: String) {
        if (q.trim() == search.value) return
        search.value = q.trim()
        restart()
    }

    fun update(values: BillFormValues) {
        val form = FormBody()
        values.fields().forEach { (name, value) -> form.set(name, value) }
        submit(path, "update", form) { mutableDone.value++ }
    }

    fun setCancelled(cancelled: Boolean) = submit(path, if (cancelled) "cancel" else "uncancel", showRefusal = true)

    fun delete() = submit(path, "delete", showRefusal = true, reload = false)

    fun allocate(
        transactionId: String,
        amount: String,
    ) {
        submit(path, "allocate", FormBody().set("transactionId", transactionId).set("amount", amount)) { mutableDone.value++ }
    }

    fun confirm(suggestion: BillSuggestion) {
        submit(
            path,
            "allocate",
            FormBody()
                .set(
                    "transactionId",
                    suggestion.transactionId,
                ).set("amount", Amounts.toInput(suggestion.amount, suggestion.bill.currency)),
            showRefusal = true,
        )
    }

    fun dismiss(transactionId: String) =
        submit(path, "dismissSuggestion", FormBody().set("transactionId", transactionId), showRefusal = true)

    fun undismiss(transactionId: String) = submit(path, "undismiss", FormBody().set("transactionId", transactionId), showRefusal = true)

    fun removeAllocation(allocationId: String) =
        submit(path, "removeAllocation", FormBody().set("allocationId", allocationId), showRefusal = true)

    fun attachDocument(prep: UploadPrep.Ready) {
        submit(path, "attachDocument", FormBody().file("file", prep.fileName, "application/pdf", prep.base64), showRefusal = true)
    }

    fun reextract() {
        submit(path, "reextract", showRefusal = true, reload = false) { result ->
            val parsed = runCatching { ApiJson.decodeFromString<BillReextractResult>(result.json) }.getOrNull()
            val draft = parsed?.draft
            if (draft != null) mutableReview.value = BillReview(draft, parsed.extraction?.source ?: "none")
        }
    }
}

/** One bill: where it stands and the next step, how to pay it, and the rest folded away. */
@Composable
fun BillScreen(
    id: String,
    nav: Navigator,
) {
    val vm = keptViewModel(key = "bill-$id") { BillViewModel(it, id) }
    val state by vm.state.collectAsStateWithLifecycle()
    val busy by vm.busy.collectAsStateWithLifecycle()
    val errors by vm.formErrors.collectAsStateWithLifecycle()
    val review by vm.review.collectAsStateWithLifecycle()
    val done by vm.done.collectAsStateWithLifecycle()

    val page = (state as? Load.Ready)?.value
    var editOpen by rememberSaveable { mutableStateOf(false) }
    var editKey by rememberSaveable { mutableIntStateOf(0) }
    var deleteOpen by rememberSaveable { mutableStateOf(false) }
    var menuOpen by remember { mutableStateOf(false) }
    var findOpen by rememberSaveable { mutableStateOf(false) }
    var allocatingId by rememberSaveable { mutableStateOf<String?>(null) }

    fun openEdit() {
        vm.clearReview()
        vm.clearFormErrors()
        editKey++
        editOpen = true
    }

    LaunchedEffect(review) {
        if (review != null) {
            vm.clearFormErrors()
            editKey++
            editOpen = true
        }
    }
    LaunchedEffect(done) {
        if (done > 0) {
            editOpen = false
            allocatingId = null
            findOpen = false
            vm.searchCandidates("")
            vm.clearReview()
        }
    }

    PageScaffold(
        title = page?.bill?.creditorName ?: stringResource(R.string.bills_bill),
        state = state,
        onRefresh = vm::refresh,
        onBack = nav::back,
        events = vm.events,
        onEvent = { if (it is UiEvent.Navigate) nav.back() },
        actions = {
            if (page != null) {
                val bill = page.bill
                IconButton(onClick = { menuOpen = true }) {
                    Icon(Icons.Outlined.MoreVert, contentDescription = stringResource(R.string.more_actions))
                }
                DropdownMenu(expanded = menuOpen, onDismissRequest = { menuOpen = false }) {
                    fun chosen(action: () -> Unit) {
                        menuOpen = false
                        action()
                    }
                    if (!isUnsettled(bill)) {
                        MenuItem(stringResource(findText(findLabel(bill)))) { chosen { findOpen = true } }
                    }
                    MenuItem(stringResource(R.string.edit)) { chosen(::openEdit) }
                    if (bill.documentId != null) {
                        MenuItem(stringResource(R.string.bills_reread)) { chosen(vm::reextract) }
                    }
                    MenuItem(stringResource(R.string.bills_history)) {
                        chosen { nav.openInBrowser("settings/changes?type=bill&entity=$id") }
                    }
                    MenuItem(stringResource(if (bill.cancelled) R.string.bills_uncancel else R.string.bills_cancel_bill)) {
                        chosen { vm.setCancelled(!bill.cancelled) }
                    }
                    DropdownMenuItem(
                        text = { Text(stringResource(R.string.delete), color = MaterialTheme.colorScheme.error) },
                        onClick = { chosen { deleteOpen = true } },
                    )
                }
            }
        },
    ) { data, padding ->
        ScrollColumn(padding) {
            BillDetail(data, vm, busy, onFind = { findOpen = true }, onAddSlip = { nav.open(Routes.billNewFromDocument(it)) })
        }
    }

    if (page != null && editOpen) {
        val bill = page.bill
        val form =
            rememberBillFormState(editKey) {
                val base = billToFormValues(bill)
                review?.let { mergeRereadDraft(base, it.draft, it.source, bill.allocationCount > 0) } ?: base
            }
        FormSheet(
            title = stringResource(R.string.bills_edit_title),
            onDismiss = {
                editOpen = false
                vm.clearReview()
            },
            onSubmit = { vm.update(form.values) },
            busy = busy,
            error = billFormError(errors),
        ) {
            if (review != null) HintText(stringResource(R.string.bills_review_hint))
            BillFormFields(form, page.accounts, errors, lockKindAndCurrency = bill.allocationCount > 0)
        }
    }
    val allocating = page?.candidates?.items?.firstOrNull { it.id == allocatingId }
    if (page != null && allocating != null) {
        AllocateSheet(allocating, page.bill.currency, busy, errors, onDismiss = { allocatingId = null }, onSubmit = vm::allocate)
    } else if (page != null && findOpen) {
        FindPaymentSheet(
            data = page,
            vm = vm,
            onPick = {
                vm.clearFormErrors()
                allocatingId = it
            },
            onImport = {
                findOpen = false
                nav.open(Routes.IMPORT)
            },
            onDismiss = {
                findOpen = false
                vm.searchCandidates("")
            },
        )
    }
    if (deleteOpen) {
        ConfirmDialog(
            title = stringResource(R.string.bills_delete_title),
            text = stringResource(R.string.bills_delete_text),
            confirmLabel = stringResource(R.string.delete),
            onConfirm = vm::delete,
            onDismiss = { deleteOpen = false },
        )
    }
}

@Composable
private fun AllocateSheet(
    candidate: BillCandidate,
    currency: String,
    busy: Boolean,
    errors: Map<String, String>,
    onDismiss: () -> Unit,
    onSubmit: (String, String) -> Unit,
) {
    val formats = LocalFormats.current
    var amount by rememberSaveable(candidate.id) { mutableStateOf(Amounts.toInput(candidate.suggestedAmount, currency)) }
    val refund = candidate.suggestedAmount < 0
    FormSheet(
        title = stringResource(R.string.bills_allocate),
        onDismiss = onDismiss,
        onSubmit = { onSubmit(candidate.id, amount) },
        busy = busy,
        error = errors["form"] ?: errors["transactionId"],
        submitLabel = stringResource(R.string.bills_allocate),
    ) {
        TextButton(onClick = onDismiss, enabled = !busy) { Text(stringResource(R.string.bills_choose_another)) }
        Column {
            Text(transactionTitle(candidate.asTransaction()), style = MaterialTheme.typography.bodyLarge)
            HintText(
                "${candidate.accountName} · ${formats.date(
                    candidate.bookingDate,
                )} · ${formats.signedMoney(candidate.amount, candidate.currency)}",
            )
        }
        AmountField(
            label = stringResource(if (refund) R.string.bills_refund_amount else R.string.bills_amount_to_apply),
            value = amount,
            onValueChange = { amount = it },
            error = errors["amount"],
            currency = currency,
            hint = stringResource(if (refund) R.string.bills_refund_hint else R.string.bills_amount_hint),
        )
    }
}

private fun BillCandidate.asTransaction() =
    BillTransaction(id, accountId, accountName, bookingDate, amount, currency, counterpartyName, description, reference)

@Composable
private fun MenuItem(
    text: String,
    onClick: () -> Unit,
) {
    DropdownMenuItem(text = { Text(text) }, onClick = onClick)
}

private fun findText(label: FindLabel): Int =
    when (label) {
        FindLabel.REFUND -> R.string.bills_find_refund
        FindLabel.ANOTHER -> R.string.bills_find_another
        FindLabel.THE_PAYMENT -> R.string.bills_find_payment
        FindLabel.LINK_ANOTHER -> R.string.bills_link_another
        FindLabel.LINK -> R.string.bills_link_payment
    }

@Composable
private fun BillDetail(
    data: BillDetailPage,
    vm: BillViewModel,
    busy: Boolean,
    onFind: () -> Unit,
    onAddSlip: (String) -> Unit,
) {
    val bill = data.bill
    Summary(data, vm, busy, onFind)
    FromThePdf(data, onAddSlip)
    if (isToPay(bill)) {
        BillReminderOffer()
        val sharesPdf = canSharePdf(bill.status, bill.documentId)
        if (sharesPdf || hasSlip(bill, LocalSession.current?.preferences?.ibanDisplay)) {
            SectionCard(title = stringResource(R.string.bills_slip_title), contentPadding = false) {
                if (sharesPdf) BillSharePdfButton(bill.id, vm::notify)
                PaymentSlip(bill, vm)
            }
        }
    }
    PaymentsCard(data, vm)
    Details(data, vm)
    DocumentCard(data, vm, busy)
    DismissedCard(data, vm, busy)
}

/** Who, how much, where the bill stands, and the one next step. */
@Composable
private fun Summary(
    data: BillDetailPage,
    vm: BillViewModel,
    busy: Boolean,
    onFind: () -> Unit,
) {
    val formats = LocalFormats.current
    val bill = data.bill
    SectionCard(title = bill.creditorName ?: stringResource(R.string.bills_unnamed_creditor)) {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            if (bill.isCreditNote) Pill(stringResource(R.string.bills_kind_credit_note))
            if (bill.amount != null) {
                AmountText(bill.amount, bill.currency, style = MaterialTheme.typography.headlineMedium)
            } else {
                Text(stringResource(R.string.bills_open_amount), style = MaterialTheme.typography.titleMedium)
            }
            Text(
                stateText(bill),
                style = MaterialTheme.typography.titleMedium,
                color =
                    when {
                        bill.status == "paid" -> MaterialTheme.kept.positive
                        bill.status == "cancelled" -> MaterialTheme.colorScheme.onSurfaceVariant
                        bill.overdue -> MaterialTheme.colorScheme.error
                        else -> MaterialTheme.colorScheme.onSurface
                    },
            )
            HintText(
                listOfNotNull(
                    bill.dueDate?.let { stringResource(R.string.bills_due, formats.date(it)) }
                        ?: stringResource(R.string.bills_no_due_date),
                    bill.invoiceNumber?.let { stringResource(R.string.bills_number, it) },
                ).joinToString(" · "),
            )
            if (data.suggestions.isNotEmpty()) {
                RowDivider()
                Text(
                    stringResource(if (data.suggestions.size == 1) R.string.bills_did_this_pay else R.string.bills_did_one_pay),
                    style = MaterialTheme.typography.titleSmall,
                )
                data.suggestions.forEachIndexed { index, suggestion ->
                    if (index > 0) RowDivider()
                    SuggestionPayment(suggestion.transaction)
                    SuggestionReason(suggestion, onBillPage = true, otherBills = true, billRemaining = bill.remaining)
                    SuggestionButtons(
                        several = data.suggestions.size > 1,
                        primary = index == 0,
                        busy = busy,
                        onConfirm = { vm.confirm(suggestion) },
                        onDismiss = { vm.dismiss(suggestion.transactionId) },
                    )
                }
                TextButton(onClick = onFind) { Text(stringResource(R.string.bills_pick_different)) }
            } else if (isUnsettled(bill)) {
                Button(onClick = onFind, modifier = Modifier.fillMaxWidth()) { Text(stringResource(findText(findLabel(bill)))) }
                if (bill.status == "open") HintText(stringResource(R.string.bills_already_paid))
            }
        }
    }
}

@Composable
private fun stateText(bill: BillItem): String {
    val formats = LocalFormats.current
    val hint = dueHint(bill)?.let { ", " + dueHintText(it).lowercase() }.orEmpty()
    return when (val state = billState(bill)) {
        is BillState.Paid -> {
            val word = stringResource(if (state.creditNote) R.string.bills_money_received else R.string.bills_status_paid)
            state.date?.let { stringResource(R.string.bills_on_date, word, formats.date(it)) } ?: word
        }
        BillState.Cancelled -> stringResource(R.string.bills_status_cancelled)
        is BillState.RefundWaiting ->
            state.amount?.let { stringResource(R.string.bills_state_refund_left, formats.money(it, bill.currency)) }
                ?: stringResource(R.string.bills_status_credit_due)
        is BillState.Overpaid ->
            stringResource(
                if (state.creditNote) R.string.bills_state_more_back else R.string.bills_state_overpaid,
                formats.money(state.extra, bill.currency),
            )
        is BillState.PartlyPaid ->
            stringResource(R.string.bills_state_still_to_pay, formats.money(state.remaining, bill.currency)) + hint
        is BillState.Unpaid ->
            stringResource(if (state.overdue) R.string.bills_state_not_paid else R.string.bills_state_not_paid_yet) +
                hint
    }
}

private fun hasSlip(
    bill: BillItem,
    ibanDisplay: String?,
): Boolean =
    (bill.creditorIban != null && ibanDisplay != "hidden") ||
        bill.reference != null ||
        bill.message != null ||
        (isToPay(bill) && amountToPay(bill) != null)

/** What a banking app asks for when the bill is paid by hand, each with a copy button. */
@Composable
private fun PaymentSlip(
    bill: BillItem,
    vm: BillViewModel,
) {
    val context = LocalContext.current
    val ibanDisplay = LocalSession.current?.preferences?.ibanDisplay ?: "full"
    val iban = bill.creditorIban?.takeIf { ibanDisplay != "hidden" }
    val toPay = amountToPay(bill)?.takeIf { isToPay(bill) }
    val copied = stringResource(R.string.bills_copied)

    fun copy(
        label: String,
        text: String,
        sensitive: Boolean = false,
    ) {
        copyToClipboard(context, label, text, sensitive)
        vm.notify(copied)
    }
    Column {
        val rows = mutableListOf<@Composable () -> Unit>()
        if (toPay != null) {
            val label = stringResource(R.string.bills_amount_to_pay)
            rows += {
                SlipRow(
                    label,
                    LocalFormats.current.money(toPay, bill.currency),
                    false,
                ) { copy(label, Amounts.toInput(toPay, bill.currency)) }
            }
        }
        if (iban != null) {
            val label = stringResource(R.string.bills_iban)
            rows += {
                SlipRow(label, if (ibanDisplay == "masked") maskIban(iban) else formatIban(iban), true) { copy(label, compact(iban), true) }
            }
        }
        if (bill.reference != null) {
            val label = stringResource(R.string.bills_reference)
            val value = formatReference(bill.reference) + (bill.referenceType?.let { " ($it)" }.orEmpty())
            rows += { SlipRow(label, value, true) { copy(label, compact(bill.reference)) } }
        }
        if (bill.message != null) {
            val label = stringResource(R.string.bills_message)
            rows += { SlipRow(label, bill.message, false) { copy(label, bill.message) } }
        }
        rows.forEachIndexed { index, row ->
            if (index > 0) RowDivider()
            row()
        }
    }
}

@Composable
private fun SlipRow(
    label: String,
    value: String,
    mono: Boolean,
    onCopy: () -> Unit,
) {
    Row(
        Modifier.fillMaxWidth().padding(start = 16.dp, end = 4.dp, top = 4.dp, bottom = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            HintText(label)
            Text(
                value,
                style = MaterialTheme.typography.bodyLarge,
                fontFamily = if (mono) FontFamily.Monospace else null,
            )
        }
        IconButton(onClick = onCopy) {
            Icon(Icons.Outlined.ContentCopy, contentDescription = stringResource(R.string.bills_copy, label))
        }
    }
}

/** A card that shows its title until it is opened. */
@Composable
private fun FoldCard(
    title: String,
    content: @Composable ColumnScope.() -> Unit,
) {
    var open by rememberSaveable { mutableStateOf(false) }
    SectionCard(contentPadding = false) {
        ListRow(title = title, onClick = { open = !open }) {
            Icon(if (open) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore, contentDescription = null)
        }
        if (open) Column(Modifier.fillMaxWidth().padding(bottom = 8.dp), content = content)
    }
}

@Composable
private fun Details(
    data: BillDetailPage,
    vm: BillViewModel,
) {
    val formats = LocalFormats.current
    val context = LocalContext.current
    val bill = data.bill
    val account = data.accounts.firstOrNull { it.id == bill.expectedAccountId }?.name
    val externalUrl = bill.externalUrl?.takeIf(::isWebUrl)
    val links = data.links.filter { isWebUrl(it.url) }
    val slip = !isToPay(bill) && hasSlip(bill, LocalSession.current?.preferences?.ibanDisplay)
    val paidSoFar = bill.settled.takeIf { it != 0L }
    if (!slip &&
        paidSoFar == null &&
        bill.issueDate == null &&
        account == null &&
        bill.taxYear == null &&
        bill.notes == null &&
        externalUrl == null &&
        links.isEmpty()
    ) {
        return
    }
    FoldCard(stringResource(R.string.bills_details)) {
        if (slip) PaymentSlip(bill, vm)
        Column(Modifier.padding(horizontal = 16.dp)) {
            paidSoFar?.let { KeyValueRow(stringResource(R.string.bills_paid_so_far), formats.money(it, bill.currency)) }
            bill.issueDate?.let { KeyValueRow(stringResource(R.string.bills_issued), formats.date(it)) }
            account?.let { KeyValueRow(stringResource(R.string.bills_pays_from), it) }
            bill.taxYear?.let { KeyValueRow(stringResource(R.string.bills_tax_year), it.toString()) }
            bill.notes?.let { KeyValueRow(stringResource(R.string.bills_notes), it) }
            externalUrl?.let { url -> LinkButton(stringResource(R.string.bills_open_source)) { openLink(context, url) } }
            links.forEach { link -> LinkButton(link.label.ifBlank { link.url }) { openLink(context, link.url) } }
        }
    }
}

private fun isWebUrl(url: String): Boolean = url.startsWith("http://", true) || url.startsWith("https://", true)

@Composable
private fun LinkButton(
    text: String,
    onClick: () -> Unit,
) {
    TextButton(onClick = onClick) {
        Icon(Icons.Outlined.OpenInNew, contentDescription = null, modifier = Modifier.size(18.dp))
        Text(text, modifier = Modifier.padding(start = 6.dp), maxLines = 1)
    }
}

/** What the PDF reader noticed, and the way to a bill for each payment slip that has none yet. */
@Composable
private fun FromThePdf(
    data: BillDetailPage,
    onAddSlip: (String) -> Unit,
) {
    val warnings = billWarnings(data.bill)
    val moreSlips = data.bill.documentId?.takeIf { data.slipsWithoutBill > 0 && data.bill.status != "cancelled" }
    if (warnings.isEmpty() && moreSlips == null) return
    SectionCard(title = stringResource(R.string.bills_from_pdf)) {
        warnings.forEach { HintText(it) }
        if (moreSlips != null) {
            TextButton(onClick = { onAddSlip(moreSlips) }) { Text(stringResource(R.string.bills_add_slip)) }
        }
    }
}

@Composable
private fun DocumentCard(
    data: BillDetailPage,
    vm: BillViewModel,
    busy: Boolean,
) {
    val context = LocalContext.current
    val sdk = LocalSdk.current
    val scope = rememberCoroutineScope()
    var opening by remember { mutableStateOf(false) }
    val tooLarge = stringResource(R.string.bills_upload_too_large)
    val notSupported = stringResource(R.string.bills_upload_not_supported)
    val unreadable = stringResource(R.string.bills_upload_unreadable)
    val noCamera = stringResource(R.string.bills_upload_no_camera)
    val noApp = stringResource(R.string.bills_no_app)
    val openFailed = stringResource(R.string.bills_open_failed)
    val source =
        rememberDocumentSource { prep ->
            when (prep) {
                is UploadPrep.Ready -> vm.attachDocument(prep)
                UploadPrep.TooLarge -> vm.notify(tooLarge)
                UploadPrep.NotSupported -> vm.notify(notSupported)
                UploadPrep.Unreadable -> vm.notify(unreadable)
                UploadPrep.NoCamera -> vm.notify(noCamera)
            }
        }
    val document = data.document
    val working = busy || source.reading
    FoldCard(stringResource(if (document != null) R.string.bills_document else R.string.bills_attach_file)) {
        if (document != null) {
            ListRow(
                title = document.fileName,
                subtitle = Formatter.formatFileSize(context, document.size),
            ) {
                if (opening) {
                    CircularProgressIndicator(Modifier.size(24.dp), strokeWidth = 2.dp)
                } else {
                    TextButton(onClick = {
                        opening = true
                        scope.launch {
                            try {
                                if (openBillDocument(context, sdk, data.bill.id, document.fileName) == OpenResult.NoApp) vm.notify(noApp)
                            } catch (e: KeptException) {
                                vm.notify(e.message.orEmpty())
                            } catch (e: java.io.IOException) {
                                vm.notify(openFailed)
                            } finally {
                                opening = false
                            }
                        }
                    }) { Text(stringResource(R.string.bills_open_document)) }
                }
            }
        }
        FlowRow(Modifier.padding(horizontal = 16.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedButton(onClick = source.pickFile, enabled = !working) {
                Icon(Icons.Outlined.UploadFile, contentDescription = null, modifier = Modifier.size(18.dp))
                Text(
                    stringResource(if (document != null) R.string.bills_replace_file else R.string.bills_attach_file),
                    modifier = Modifier.padding(start = 6.dp),
                )
            }
            OutlinedButton(onClick = source.takePhoto, enabled = !working) {
                Icon(Icons.Outlined.PhotoCamera, contentDescription = null, modifier = Modifier.size(18.dp))
                Text(stringResource(R.string.bills_take_photo), modifier = Modifier.padding(start = 6.dp))
            }
        }
        if (source.reading || (busy && document == null)) {
            HintText(stringResource(R.string.bills_uploading), Modifier.padding(horizontal = 16.dp, vertical = 8.dp))
        }
    }
}

@Composable
private fun PaymentsCard(
    data: BillDetailPage,
    vm: BillViewModel,
) {
    var removing by rememberSaveable { mutableStateOf<String?>(null) }
    if (data.allocations.isNotEmpty()) {
        SectionCard(title = stringResource(R.string.bills_payments), contentPadding = false) {
            data.allocations.forEachIndexed { index, allocation ->
                if (index > 0) RowDivider()
                AllocationRow(allocation, data.bill.currency) { removing = allocation.id }
            }
        }
    }
    val target = data.allocations.firstOrNull { it.id == removing }
    if (target != null) {
        ConfirmDialog(
            title = stringResource(R.string.bills_remove_payment_title),
            text = stringResource(R.string.bills_remove_payment_text),
            confirmLabel = stringResource(R.string.bills_remove),
            onConfirm = { vm.removeAllocation(target.id) },
            onDismiss = { removing = null },
        )
    }
}

@Composable
private fun AllocationRow(
    allocation: BillAllocation,
    currency: String,
    onRemove: () -> Unit,
) {
    val formats = LocalFormats.current
    val tx = allocation.transaction
    ListRow(
        title = transactionTitle(tx),
        subtitle =
            listOfNotNull(
                formats.date(tx.bookingDate),
                tx.accountName,
                if (allocation.amount < 0) stringResource(R.string.bills_refund) else null,
                if (allocation.origin == "auto") stringResource(R.string.bills_origin_auto) else null,
            ).joinToString(" · "),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            AmountText(allocation.amount, currency, tone = AmountTone.SIGNED)
            IconButton(onClick = onRemove) {
                Icon(Icons.Outlined.LinkOff, contentDescription = stringResource(R.string.bills_remove_payment))
            }
        }
    }
}

@Composable
private fun DismissedCard(
    data: BillDetailPage,
    vm: BillViewModel,
    busy: Boolean,
) {
    if (data.dismissed.isEmpty()) return
    val formats = LocalFormats.current
    FoldCard(stringResource(R.string.bills_dismissed, data.dismissed.size)) {
        data.dismissed.forEach { tx ->
            RowDivider()
            ListRow(
                title = transactionTitle(tx),
                subtitle = "${formats.date(tx.bookingDate)} · ${tx.accountName} · ${formats.signedMoney(tx.amount, tx.currency)}",
            ) {
                TextButton(onClick = { vm.undismiss(tx.id) }, enabled = !busy) { Text(stringResource(R.string.bills_restore)) }
            }
        }
    }
}

/** The payments that could be linked, likely ones first, with search. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun FindPaymentSheet(
    data: BillDetailPage,
    vm: BillViewModel,
    onPick: (String) -> Unit,
    onImport: () -> Unit,
    onDismiss: () -> Unit,
) {
    val formats = LocalFormats.current
    val bill = data.bill
    var text by rememberSaveable { mutableStateOf(data.candidateQuery) }
    LaunchedEffect(text) {
        delay(SEARCH_DELAY_MS)
        vm.searchCandidates(text)
    }
    ModalBottomSheet(onDismissRequest = onDismiss, sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)) {
        LazyColumn(Modifier.fillMaxSize().imePadding()) {
            item {
                Column(Modifier.padding(start = 16.dp, end = 16.dp, bottom = 12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(stringResource(findText(findLabel(bill))), style = MaterialTheme.typography.titleLarge)
                    HintText(findHint(bill))
                    OutlinedTextField(
                        value = text,
                        onValueChange = { text = it },
                        modifier = Modifier.fillMaxWidth(),
                        placeholder = { Text(stringResource(R.string.bills_candidates_search)) },
                        leadingIcon = { Icon(Icons.Outlined.Search, contentDescription = null) },
                        singleLine = true,
                        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
                        keyboardActions = KeyboardActions(onSearch = { vm.searchCandidates(text) }),
                    )
                }
            }
            if (data.candidates.items.isEmpty()) {
                item {
                    Column(Modifier.padding(horizontal = 16.dp)) {
                        if (data.candidateQuery.isNotEmpty()) {
                            HintText(stringResource(R.string.bills_candidates_none_query, data.candidateQuery))
                        } else {
                            HintText(stringResource(R.string.bills_candidates_none, bill.currency))
                            TextButton(onClick = onImport) { Text(stringResource(R.string.bills_import_statement)) }
                        }
                    }
                }
            }
            items(data.candidates.items, key = { it.id }) { candidate ->
                RowDivider()
                ListRow(
                    title = transactionTitle(candidate.asTransaction()),
                    subtitle =
                        listOfNotNull(
                            candidate.description.takeIf { candidate.counterpartyName != null },
                            "${formats.date(candidate.bookingDate)} · ${candidate.accountName}",
                        ).joinToString("\n"),
                    onClick = { onPick(candidate.id) },
                ) {
                    AmountText(candidate.amount, candidate.currency, tone = AmountTone.SIGNED)
                    if (Math.abs(candidate.unallocated) != Math.abs(candidate.amount)) {
                        HintText(
                            stringResource(R.string.bills_unallocated, formats.money(Math.abs(candidate.unallocated), candidate.currency)),
                        )
                    }
                    candidateMatches(candidate).forEach { match ->
                        Pill(
                            stringResource(if (match == CandidateMatch.AMOUNT) R.string.bills_same_amount else R.string.bills_same_payee),
                            Modifier.padding(top = 4.dp),
                            MaterialTheme.kept.positive,
                        )
                    }
                }
            }
            item { LoadMore(vm) }
        }
    }
}

@Composable
private fun findHint(bill: BillItem): String {
    val remaining = bill.remaining
    return when {
        isToPay(bill) && remaining != null -> {
            val money = LocalFormats.current.money(remaining, bill.currency)
            bill.creditorName?.let { stringResource(R.string.bills_find_hint_to, money, it) }
                ?: stringResource(R.string.bills_find_hint, money)
        }
        bill.status == "credit_due" -> stringResource(R.string.bills_find_hint_refund)
        bill.status == "overpaid" -> stringResource(R.string.bills_find_hint_overpaid)
        else -> stringResource(R.string.bills_find_hint_any)
    }
}
