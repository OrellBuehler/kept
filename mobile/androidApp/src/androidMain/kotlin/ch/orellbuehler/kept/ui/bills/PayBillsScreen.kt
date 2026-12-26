package ch.orellbuehler.kept.ui.bills

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.selection.triStateToggleable
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ReceiptLong
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TriStateCheckbox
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
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.state.ToggleableState
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import ch.orellbuehler.kept.Amounts
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.PayBillsPage
import ch.orellbuehler.kept.model.PayableBill
import ch.orellbuehler.kept.model.PaymentFileItem
import ch.orellbuehler.kept.ui.common.Load
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.common.UiEvent
import ch.orellbuehler.kept.ui.common.keptViewModel
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.Choice
import ch.orellbuehler.kept.ui.components.ChoiceField
import ch.orellbuehler.kept.ui.components.ConfirmDialog
import ch.orellbuehler.kept.ui.components.DateField
import ch.orellbuehler.kept.ui.components.FoldRow
import ch.orellbuehler.kept.ui.components.FormSheet
import ch.orellbuehler.kept.ui.components.FormTextField
import ch.orellbuehler.kept.ui.components.MessagePane
import ch.orellbuehler.kept.ui.components.PageScaffold
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.components.SectionHeader
import ch.orellbuehler.kept.ui.imports.formatDateTime
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes
import ch.orellbuehler.kept.ui.reports.shareFile
import ch.orellbuehler.kept.ui.theme.kept

/** Chooses bills and makes the file the bank's e-banking takes. */
@Composable
fun PayBillsScreen(nav: Navigator) {
    val vm = keptViewModel { PayBillsViewModel(it) }
    val state by vm.state.collectAsStateWithLifecycle()
    val busy by vm.busy.collectAsStateWithLifecycle()
    val errors by vm.formErrors.collectAsStateWithLifecycle()
    val choice by vm.choice.collectAsStateWithLifecycle()
    val creating by vm.creating.collectAsStateWithLifecycle()
    val error by vm.error.collectAsStateWithLifecycle()
    val created by vm.created.collectAsStateWithLifecycle()
    var addressOf by remember { mutableStateOf<PayableBill?>(null) }
    var discarding by remember { mutableStateOf<PaymentFileItem?>(null) }
    var payAgain by rememberSaveable { mutableStateOf(false) }
    val context = LocalContext.current
    val shareTitle = stringResource(R.string.pay_bills_share)
    val noShare = stringResource(R.string.pay_bills_no_share)

    fun share(file: CreatedPaymentFile) {
        if (!shareFile(context, file.file, file.contentType, shareTitle)) vm.notify(noShare)
    }

    LaunchedEffect(Unit) {
        // Back from a bill that was looked at or changed.
        if (vm.state.value is Load.Ready) vm.refresh()
    }
    LaunchedEffect(vm) { vm.share.collect(::share) }

    val data = (state as? Load.Ready)?.value
    val selected = data?.let { vm.selection(choice, it) }.orEmpty()
    val chosen = data?.let { page -> payableOnes(page.bills).filter { it.id in selected } }.orEmpty()
    val accountId = data?.let { page -> payingAccount(page, choice)?.id }.orEmpty()
    val filed = chosen.count { it.lastFile != null }

    fun create() {
        data?.let { vm.create(it, chosen, accountId, context.cacheDir) }
    }

    PageScaffold(
        title = stringResource(R.string.pay_bills_title),
        state = state,
        onRefresh = vm::refresh,
        onBack = nav::back,
        events = vm.events,
        onEvent = {
            when (it) {
                UiEvent.Saved -> addressOf = null
                is UiEvent.Navigate -> nav.openWebPath(it.webPath, replace = true)
                is UiEvent.Message -> Unit
            }
        },
    ) { page, padding ->
        Column(Modifier.fillMaxSize()) {
            LazyColumn(
                Modifier.fillMaxWidth().weight(1f),
                contentPadding = padding,
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                if (page.bills.isEmpty()) {
                    item {
                        MessagePane(
                            icon = Icons.AutoMirrored.Outlined.ReceiptLong,
                            title = stringResource(R.string.pay_bills_empty_title),
                            text = stringResource(R.string.pay_bills_empty_text),
                            modifier = Modifier.padding(top = 24.dp),
                            action = stringResource(R.string.pay_bills_to_bills),
                            onAction = nav::back,
                        )
                    }
                } else {
                    item { Payable(page, selected, nav) { vm.change(choice.copy(selected = it)) } }
                    if (blockedOnes(page.bills).isNotEmpty()) {
                        item {
                            Blocked(page, busy, vm, nav) {
                                vm.clearFormErrors()
                                addressOf = it
                            }
                        }
                    }
                    item {
                        if (page.accounts.isEmpty()) {
                            NoAccount { nav.open(Routes.ACCOUNTS) }
                        } else {
                            Options(page, choice, chosen, vm::change)
                        }
                    }
                }
                if (page.recentFiles.isNotEmpty()) item { RecentFiles(page.recentFiles, busy) { discarding = it } }
            }
            val made = created
            val done = made != null && chosen.isEmpty()
            if (done || (page.bills.isNotEmpty() && page.accounts.isNotEmpty())) {
                PayBar(
                    chosen = chosen,
                    made = made.takeIf { done },
                    creating = creating,
                    error = error,
                    onShare = ::share,
                    onCreate = { if (filed > 0) payAgain = true else create() },
                )
            }
        }
        addressOf?.let { bill ->
            AddressSheet(
                bill = bill,
                busy = busy,
                errors = errors,
                onDismiss = { addressOf = null },
                onSubmit = { iban, street, number, postal, town, country ->
                    vm.saveAddress(bill, iban, street, number, postal, town, country)
                },
            )
        }
    }

    if (payAgain) {
        ConfirmDialog(
            title = stringResource(R.string.pay_bills_again_title),
            text = pluralStringResource(R.plurals.pay_bills_again_text, filed, filed),
            confirmLabel = stringResource(R.string.pay_bills_again_confirm),
            onConfirm = ::create,
            onDismiss = { payAgain = false },
        )
    }
    discarding?.let { file ->
        ConfirmDialog(
            title = stringResource(R.string.pay_bills_discard_title),
            text = stringResource(R.string.pay_bills_discard_text),
            confirmLabel = stringResource(R.string.pay_bills_discard_confirm),
            onConfirm = { vm.discardFile(file.id) },
            onDismiss = { discarding = null },
        )
    }
}

private fun payingAccount(
    page: PayBillsPage,
    choice: PayChoice,
) = page.accounts.firstOrNull { it.id == (choice.accountId ?: page.defaultAccountId) } ?: page.accounts.firstOrNull()

@Composable
private fun Note(
    text: String,
    modifier: Modifier = Modifier,
    warning: Boolean = false,
) {
    Text(
        text,
        modifier = modifier,
        style = MaterialTheme.typography.bodySmall,
        color = if (warning) MaterialTheme.kept.warning else MaterialTheme.colorScheme.onSurfaceVariant,
    )
}

@Composable
private fun billName(bill: PayableBill): String = bill.creditorName ?: stringResource(R.string.pay_bills_unnamed)

/** Who, how much, when it is due and whether it is in a file already. */
@Composable
private fun BillText(
    bill: PayableBill,
    modifier: Modifier = Modifier,
) {
    val formats = LocalFormats.current
    Column(modifier, verticalArrangement = Arrangement.spacedBy(2.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(billName(bill), Modifier.weight(1f), style = MaterialTheme.typography.bodyLarge, fontWeight = FontWeight.Medium)
            if (bill.remaining != null) AmountText(bill.remaining, bill.currency, fontWeight = FontWeight.Medium)
        }
        Text(
            bill.dueDate?.let {
                stringResource(if (bill.overdue) R.string.pay_bills_overdue_since else R.string.bills_due, formats.date(it))
            } ?: stringResource(R.string.bills_no_due_date),
            style = MaterialTheme.typography.bodySmall,
            color = if (bill.overdue) MaterialTheme.kept.negative else MaterialTheme.colorScheme.onSurfaceVariant,
        )
        bill.lastFile?.let { Note(stringResource(R.string.pay_bills_filed, formats.date(localDay(it.createdAt))), warning = true) }
    }
}

@Composable
private fun Payable(
    page: PayBillsPage,
    selected: Set<String>,
    nav: Navigator,
    onSelect: (Set<String>) -> Unit,
) {
    val payable = payableOnes(page.bills)
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        if (page.paidCheckFailed) Note(stringResource(R.string.pay_bills_check_failed))
        SectionCard(contentPadding = false) {
            if (payable.isEmpty()) {
                Note(stringResource(R.string.pay_bills_none_ready), Modifier.padding(16.dp))
                return@SectionCard
            }
            val count = payable.count { it.id in selected }
            val all =
                when (count) {
                    0 -> ToggleableState.Off
                    payable.size -> ToggleableState.On
                    else -> ToggleableState.Indeterminate
                }
            Row(
                Modifier
                    .fillMaxWidth()
                    .triStateToggleable(all, role = Role.Checkbox) {
                        val ids = payable.map { it.id }.toSet()
                        onSelect(if (all == ToggleableState.On) selected - ids else selected + ids)
                    }.padding(16.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                TriStateCheckbox(all, onClick = null)
                Text(stringResource(R.string.pay_bills_select_all), Modifier.weight(1f))
                Note(stringResource(R.string.pay_bills_selected, count, payable.size))
            }
            payable.forEach { bill ->
                RowDivider()
                Row(
                    Modifier
                        .fillMaxWidth()
                        .toggleable(bill.id in selected, role = Role.Checkbox) { on ->
                            onSelect(if (on) selected + bill.id else selected - bill.id)
                        }.padding(horizontal = 16.dp, vertical = 12.dp),
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Checkbox(bill.id in selected, onCheckedChange = null)
                    BillText(bill, Modifier.weight(1f))
                }
                if (bill.maybePaid) {
                    val label = stringResource(R.string.pay_bills_check_bill_of, billName(bill))
                    Column(Modifier.padding(start = 48.dp, end = 16.dp, bottom = 4.dp)) {
                        Note(stringResource(R.string.pay_bills_may_be_paid), warning = true)
                        TextButton(
                            onClick = { nav.open(Routes.bill(bill.id)) },
                            modifier = Modifier.semantics { contentDescription = label },
                        ) { Text(stringResource(R.string.pay_bills_check_bill)) }
                    }
                }
            }
        }
    }
}

@Composable
private fun Blocked(
    page: PayBillsPage,
    busy: Boolean,
    vm: PayBillsViewModel,
    nav: Navigator,
    onAddress: (PayableBill) -> Unit,
) {
    val blocked = blockedOnes(page.bills)
    val readable = readableAddresses(page.bills)
    val resources = LocalResources.current
    val hideAmounts = LocalFormats.current.hideAmounts
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        SectionHeader(stringResource(R.string.pay_bills_needs))
        if (blocked.any { bill -> bill.problems.any { it.code == "no_address" } }) Note(stringResource(R.string.pay_bills_need_address))
        if (readable.isNotEmpty()) {
            OutlinedButton(
                onClick = {
                    vm.fillAddresses(readable) { counts ->
                        listOfNotNull(
                            counts.filled.takeIf { it > 0 }?.let { resources.getQuantityString(R.plurals.pay_bills_filled, it, it) },
                            counts.notFound.takeIf { it > 0 }?.let { resources.getQuantityString(R.plurals.pay_bills_not_read, it, it) },
                        )
                    }
                },
                enabled = !busy,
            ) { Text(stringResource(R.string.pay_bills_read_addresses)) }
        }
        SectionCard(contentPadding = false) {
            blocked.forEachIndexed { index, bill ->
                if (index > 0) RowDivider()
                Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    BillText(bill)
                    bill.problems.forEach { problem ->
                        Note(if (hideAmounts) Amounts.mask(problem.message) else problem.message, warning = true)
                    }
                    if (bill.problems.any { it.code == "no_address" }) {
                        val label = stringResource(R.string.pay_bills_add_address_of, billName(bill))
                        OutlinedButton(
                            onClick = { onAddress(bill) },
                            modifier = Modifier.semantics { contentDescription = label },
                        ) { Text(stringResource(R.string.pay_bills_add_address)) }
                    }
                    if (bill.problems.any { it.code != "no_address" }) {
                        val label = stringResource(R.string.pay_bills_edit_bill_of, billName(bill))
                        OutlinedButton(
                            onClick = { nav.open(Routes.bill(bill.id)) },
                            modifier = Modifier.semantics { contentDescription = label },
                        ) { Text(stringResource(R.string.pay_bills_edit_bill)) }
                    }
                }
            }
        }
    }
}

@Composable
private fun NoAccount(onAccounts: () -> Unit) {
    SectionCard(title = stringResource(R.string.pay_bills_no_account_title)) {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Note(stringResource(R.string.pay_bills_no_account_text))
            Button(onClick = onAccounts) { Text(stringResource(R.string.pay_bills_to_accounts)) }
        }
    }
}

/** Pay from, when and the name: what rarely changes, folded into one row that says the current choice. */
@Composable
private fun Options(
    page: PayBillsPage,
    choice: PayChoice,
    chosen: List<PayableBill>,
    onChange: (PayChoice) -> Unit,
) {
    val formats = LocalFormats.current
    val account = payingAccount(page, choice) ?: return
    var open by rememberSaveable { mutableStateOf(false) }
    val date = choice.date ?: nextWorkingDay(page.today)
    val monday = if (choice.onOneDate) weekendMove(date) else null
    val name = choice.debtorName ?: page.debtorName
    val whenText =
        if (choice.onOneDate) {
            stringResource(R.string.pay_bills_on, formats.date(monday ?: date))
        } else {
            stringResource(R.string.pay_bills_when_due)
        }
    val converted = convertedCurrencies(chosen, account.currency)
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        SectionCard(contentPadding = false) {
            FoldRow(
                title = stringResource(R.string.pay_bills_options),
                open = open,
                onToggle = { open = !open },
                subtitle = listOf(account.name, whenText, name).filter { it.isNotBlank() }.joinToString(" · "),
            )
            if (open) {
                Column(Modifier.padding(start = 16.dp, end = 16.dp, bottom = 16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    ChoiceField(
                        label = stringResource(R.string.pay_bills_from),
                        options = page.accounts.map { Choice(it.id, "${it.name} (${it.currency})") },
                        selected = account.id,
                        onSelect = { onChange(choice.copy(accountId = it)) },
                        enabled = page.accounts.size > 1,
                    )
                    Text(stringResource(R.string.pay_bills_when), style = MaterialTheme.typography.labelLarge)
                    WhenRow(
                        stringResource(R.string.pay_bills_when_due),
                        stringResource(R.string.pay_bills_when_due_hint),
                        selected = !choice.onOneDate,
                    ) { onChange(choice.copy(onOneDate = false)) }
                    WhenRow(stringResource(R.string.pay_bills_when_date), null, selected = choice.onOneDate) {
                        onChange(choice.copy(onOneDate = true))
                    }
                    if (choice.onOneDate) {
                        DateField(
                            label = stringResource(R.string.pay_bills_date),
                            value = date,
                            onValueChange = { onChange(choice.copy(date = it)) },
                            hint = monday?.let { stringResource(R.string.pay_bills_weekend, formats.date(it)) },
                        )
                    }
                    FormTextField(
                        label = stringResource(R.string.pay_bills_name),
                        value = name,
                        onValueChange = { onChange(choice.copy(debtorName = it.take(70))) },
                        capitalization = KeyboardCapitalization.Words,
                    )
                }
            }
        }
        if (converted.isNotEmpty()) {
            Note(stringResource(R.string.pay_bills_converted, converted.joinToString(stringResource(R.string.pay_bills_and))))
        }
    }
}

@Composable
private fun WhenRow(
    title: String,
    hint: String?,
    selected: Boolean,
    onSelect: () -> Unit,
) {
    Row(
        Modifier.fillMaxWidth().selectable(selected, role = Role.RadioButton, onClick = onSelect).padding(vertical = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        RadioButton(selected, onClick = null)
        Column {
            Text(title)
            if (hint != null) Note(hint)
        }
    }
}

/** Always in view: what is chosen and the one button; after that, what to do with the file. */
@Composable
private fun PayBar(
    chosen: List<PayableBill>,
    made: CreatedPaymentFile?,
    creating: Boolean,
    error: PayError?,
    onShare: (CreatedPaymentFile) -> Unit,
    onCreate: () -> Unit,
) {
    val formats = LocalFormats.current
    Surface(Modifier.fillMaxWidth(), tonalElevation = 3.dp, shadowElevation = 3.dp) {
        Column(
            Modifier
                .heightIn(max = 320.dp)
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 16.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            if (made != null) {
                Text(stringResource(R.string.pay_bills_created), Modifier.semantics { liveRegion = LiveRegionMode.Polite })
                Button(onClick = { onShare(made) }, modifier = Modifier.fillMaxWidth()) {
                    Text(stringResource(R.string.pay_bills_share_again))
                }
                return@Column
            }
            val summary =
                if (chosen.isEmpty()) {
                    stringResource(R.string.pay_bills_none_selected)
                } else {
                    val sums = currencyTotals(chosen).map { (currency, sum) -> formats.money(sum, currency) }
                    (listOf(pluralStringResource(R.plurals.pay_bills_count, chosen.size, chosen.size)) + sums).joinToString(", ")
                }
            Text(
                summary,
                style = MaterialTheme.typography.titleMedium,
                modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
            )
            val filed = chosen.count { it.lastFile != null }
            val seemPaid = chosen.count { it.maybePaid }
            if (filed > 0) Note(stringResource(R.string.pay_bills_filed_count, filed), warning = true)
            if (seemPaid > 0) Note(stringResource(R.string.pay_bills_paid_count, seemPaid), warning = true)
            if (error != null) {
                val text = error.message ?: stringResource(R.string.pay_bills_failed)
                Text(
                    if (formats.hideAmounts) Amounts.mask(text) else text,
                    color = MaterialTheme.colorScheme.error,
                    style = MaterialTheme.typography.bodyMedium,
                    modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
                )
            }
            val creatingLabel = stringResource(R.string.pay_bills_creating)
            Button(
                onClick = onCreate,
                enabled = !creating && chosen.isNotEmpty(),
                modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp),
            ) {
                if (creating) {
                    CircularProgressIndicator(
                        Modifier.size(20.dp).semantics { contentDescription = creatingLabel },
                        strokeWidth = 2.dp,
                    )
                } else {
                    Text(stringResource(R.string.pay_bills_create))
                }
            }
        }
    }
}

@Composable
private fun RecentFiles(
    files: List<PaymentFileItem>,
    busy: Boolean,
    onDiscard: (PaymentFileItem) -> Unit,
) {
    var open by rememberSaveable { mutableStateOf(false) }
    val locale = LocalFormats.current.locale
    SectionCard(contentPadding = false) {
        FoldRow(stringResource(R.string.pay_bills_recent), open, { open = !open })
        if (open) {
            files.forEach { file ->
                RowDivider()
                Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp)) {
                    Text(formatDateTime(file.createdAt, locale), style = MaterialTheme.typography.bodyLarge)
                    Note("${file.accountName}, ${pluralStringResource(R.plurals.pay_bills_count, file.count, file.count)}")
                    TextButton(onClick = { onDiscard(file) }, enabled = !busy) {
                        Text(stringResource(R.string.pay_bills_not_uploaded))
                    }
                }
            }
        }
    }
}

@Composable
private fun AddressSheet(
    bill: PayableBill,
    busy: Boolean,
    errors: Map<String, String>,
    onDismiss: () -> Unit,
    onSubmit: (iban: String, street: String, number: String, postal: String, town: String, country: String) -> Unit,
) {
    // The IBAN the form was opened for: the address belongs to no other.
    val iban = rememberSaveable { bill.creditorIban.orEmpty() }
    var street by rememberSaveable { mutableStateOf(bill.creditorStreet.orEmpty()) }
    var number by rememberSaveable { mutableStateOf(bill.creditorHouseNumber.orEmpty()) }
    var postal by rememberSaveable { mutableStateOf(bill.creditorPostalCode.orEmpty()) }
    var town by rememberSaveable { mutableStateOf(bill.creditorTown.orEmpty()) }
    var country by rememberSaveable { mutableStateOf(bill.creditorCountry ?: iban.take(2).ifEmpty { "CH" }) }
    FormSheet(
        title = stringResource(R.string.pay_bills_address_title, billName(bill)),
        onDismiss = onDismiss,
        onSubmit = { onSubmit(iban, street, number, postal, town, country) },
        busy = busy,
        error = errors["form"],
        submitLabel = stringResource(R.string.pay_bills_save_address),
    ) {
        FormTextField(
            label = stringResource(R.string.pay_bills_street),
            value = street,
            onValueChange = { street = it.take(70) },
            error = errors["creditorStreet"],
            capitalization = KeyboardCapitalization.Words,
        )
        FormTextField(
            label = stringResource(R.string.pay_bills_number),
            value = number,
            onValueChange = { number = it.take(16) },
            error = errors["creditorHouseNumber"],
        )
        FormTextField(
            label = stringResource(R.string.pay_bills_postal),
            value = postal,
            onValueChange = { postal = it.take(16) },
            error = errors["creditorPostalCode"],
        )
        FormTextField(
            label = stringResource(R.string.pay_bills_town),
            value = town,
            onValueChange = { town = it.take(35) },
            error = errors["creditorTown"],
            capitalization = KeyboardCapitalization.Words,
        )
        FormTextField(
            label = stringResource(R.string.pay_bills_country),
            value = country,
            onValueChange = { country = it.uppercase().take(2) },
            error = errors["creditorCountry"],
            hint = stringResource(R.string.pay_bills_country_hint),
            capitalization = KeyboardCapitalization.Characters,
        )
    }
}
