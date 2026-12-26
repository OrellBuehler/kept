package ch.orellbuehler.kept.ui.taxes

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Tab
import androidx.compose.material3.TabRow
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import ch.orellbuehler.kept.FormBody
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.TaxCredit
import ch.orellbuehler.kept.model.TaxYearPage
import ch.orellbuehler.kept.model.load
import ch.orellbuehler.kept.ui.common.Load
import ch.orellbuehler.kept.ui.common.LocalSession
import ch.orellbuehler.kept.ui.common.PageViewModel
import ch.orellbuehler.kept.ui.common.UiEvent
import ch.orellbuehler.kept.ui.common.keptViewModel
import ch.orellbuehler.kept.ui.components.ConfirmDialog
import ch.orellbuehler.kept.ui.components.PageScaffold
import ch.orellbuehler.kept.ui.components.ScrollColumn
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes

class TaxYearViewModel(
    sdk: KeptSdk,
    private val year: String,
) : PageViewModel<TaxYearPage>(sdk, { it.load("taxes/$year") }) {
    private val path = "taxes/$year"

    private fun form(fields: List<Pair<String, String>>): FormBody = FormBody().also { body -> fields.forEach { (k, v) -> body.set(k, v) } }

    fun saveDetails(values: TaxYearFormValues) = submit(path, "saveDetails", form(values.fields()))

    fun deleteYear() = submit(path, "deleteYear", showRefusal = true, reload = false)

    fun addCredit(values: CreditFormValues) = submit(path, "addCredit", form(values.fields()))

    fun updateCredit(
        id: String,
        values: CreditFormValues,
    ) = submit(path, "updateCredit", form(listOf("creditId" to id) + values.fields()))

    fun deleteCredit(id: String) = submit(path, "deleteCredit", FormBody().set("creditId", id), showRefusal = true)

    fun tag(transactionId: String) = submit(path, "tag", FormBody().set("transactionId", transactionId), showRefusal = true)

    fun untag(transactionId: String) = submit(path, "untag", FormBody().set("transactionId", transactionId), showRefusal = true)

    fun setDeduction(
        categoryId: String,
        type: String,
    ) = submit(path, "setDeduction", FormBody().set("categoryId", categoryId).set("deductionType", type), showRefusal = true)

    fun exclude(transactionId: String) =
        submit(path, "excludeDeduction", FormBody().set("transactionId", transactionId), showRefusal = true)

    fun include(transactionId: String) =
        submit(path, "includeDeduction", FormBody().set("transactionId", transactionId), showRefusal = true)

    fun undoMoves() = submit(path, "undoDeductionMoves", showRefusal = true)

    fun dismissMoves() = submit(path, "dismissDeductionMoves", showRefusal = true)
}

/** One tax year: what you paid against what the tax office counted, and the deductions. */
@Composable
fun TaxYearScreen(
    year: String,
    nav: Navigator,
) {
    val vm = keptViewModel(key = "tax-$year") { TaxYearViewModel(it, year) }
    val state by vm.state.collectAsStateWithLifecycle()
    val busy by vm.busy.collectAsStateWithLifecycle()
    val errors by vm.formErrors.collectAsStateWithLifecycle()
    val page = (state as? Load.Ready)?.value

    var tab by rememberSaveable { mutableIntStateOf(0) }
    var detailsOpen by rememberSaveable { mutableStateOf(false) }
    var creditOpen by rememberSaveable { mutableStateOf(false) }
    var formKey by rememberSaveable { mutableIntStateOf(0) }
    var deleteYearOpen by rememberSaveable { mutableStateOf(false) }
    var deletingCredit by remember { mutableStateOf<TaxCredit?>(null) }
    var editingLine by rememberSaveable { mutableStateOf<String?>(null) }
    var lastLineDate by rememberSaveable { mutableStateOf<String?>(null) }
    var menu by remember { mutableStateOf(false) }

    fun openDetails() {
        vm.clearFormErrors()
        formKey++
        detailsOpen = true
    }

    fun openCredit(lineId: String? = null) {
        vm.clearFormErrors()
        formKey++
        editingLine = lineId
        creditOpen = true
    }

    PageScaffold(
        title = stringResource(R.string.taxes_year_title, year.toIntOrNull() ?: 0),
        state = state,
        onRefresh = vm::refresh,
        onBack = nav::back,
        events = vm.events,
        onEvent = {
            when (it) {
                UiEvent.Saved -> {
                    detailsOpen = false
                    creditOpen = false
                }
                is UiEvent.Navigate -> nav.openWebPath(it.webPath, replace = true)
                else -> Unit
            }
        },
        actions = {
            if (page != null) {
                IconButton(onClick = { menu = true }) {
                    Icon(Icons.Outlined.MoreVert, contentDescription = stringResource(R.string.more_actions))
                }
                DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                    DropdownMenuItem(
                        text = { Text(stringResource(R.string.taxes_pdf_report)) },
                        onClick = {
                            menu = false
                            nav.open(Routes.REPORTS)
                        },
                    )
                    DropdownMenuItem(
                        text = { Text(stringResource(R.string.taxes_edit_details)) },
                        onClick = {
                            menu = false
                            openDetails()
                        },
                    )
                    if (page.reconciliation.year.id != null) {
                        DropdownMenuItem(
                            text = { Text(stringResource(R.string.taxes_delete_year), color = MaterialTheme.colorScheme.error) },
                            onClick = {
                                menu = false
                                deleteYearOpen = true
                            },
                        )
                    }
                }
            }
        },
    ) { data, padding ->
        Column {
            TabRow(selectedTabIndex = tab) {
                Tab(selected = tab == 0, onClick = { tab = 0 }, text = { Text(stringResource(R.string.taxes_tab_payments)) })
                Tab(selected = tab == 1, onClick = { tab = 1 }, text = { Text(stringResource(R.string.taxes_tab_deductions)) })
            }
            ScrollColumn(padding) {
                if (data.deductionMoves > 0) {
                    MovesCard(data.deductionMoves, busy, onReview = { tab = 1 }, onUndo = vm::undoMoves, onDismiss = vm::dismissMoves)
                }
                if (tab == 0) {
                    TaxSummaryCard(data.reconciliation, onEnterTotal = ::openDetails)
                    TaxPaymentsSection(
                        data.reconciliation,
                        onTag = vm::tag,
                        onUntag = vm::untag,
                        onEditCredit = { openCredit(it.id) },
                        onDeleteCredit = { deletingCredit = it },
                        onAddCredit = { openCredit() },
                        nav = nav,
                    )
                } else {
                    DeductionsTab(data, vm, nav)
                }
            }
        }
    }

    if (page != null && detailsOpen) {
        TaxYearFormSheet(
            key = formKey,
            title = stringResource(R.string.taxes_details),
            submitLabel = stringResource(R.string.taxes_save_details),
            initial = TaxYearFormValues.of(page.reconciliation.year),
            yearEditable = false,
            busy = busy,
            errors = errors,
            onDismiss = { detailsOpen = false },
            onSubmit = vm::saveDetails,
        )
    }
    val editedLine = page?.reconciliation?.rows?.firstNotNullOfOrNull { row -> row.office?.takeIf { it.id == editingLine } }
    if (page != null && creditOpen && (editingLine == null || editedLine != null)) {
        val today =
            LocalSession.current?.today?.takeIf { it.isNotBlank() } ?: java.time.LocalDate
                .now()
                .toString()
        CreditSheet(
            key = formKey,
            initial =
                editedLine?.let { CreditFormValues.of(it, page.reconciliation.year.currency) }
                    ?: CreditFormValues(bookingDate = lastLineDate ?: today),
            editing = editedLine != null,
            busy = busy,
            errors = errors,
            onDismiss = { creditOpen = false },
            onSubmit = { values ->
                if (editedLine != null) {
                    vm.updateCredit(editedLine.id, values)
                } else {
                    lastLineDate = values.bookingDate
                    vm.addCredit(values)
                }
            },
        )
    }
    if (deleteYearOpen) {
        ConfirmDialog(
            title = stringResource(R.string.taxes_delete_year_title, year.toIntOrNull() ?: 0),
            text = stringResource(R.string.taxes_delete_year_text),
            confirmLabel = stringResource(R.string.delete),
            onConfirm = vm::deleteYear,
            onDismiss = { deleteYearOpen = false },
        )
    }
    deletingCredit?.let { credit ->
        ConfirmDialog(
            title = stringResource(R.string.taxes_delete_line_title),
            text = stringResource(R.string.taxes_delete_line_text),
            confirmLabel = stringResource(R.string.delete),
            onConfirm = { vm.deleteCredit(credit.id) },
            onDismiss = { deletingCredit = null },
        )
    }
}

@Composable
private fun MovesCard(
    count: Int,
    busy: Boolean,
    onReview: () -> Unit,
    onUndo: () -> Unit,
    onDismiss: () -> Unit,
) {
    SectionCard(title = stringResource(R.string.taxes_moves_title)) {
        Text(pluralStringResource(R.plurals.taxes_moves_text, count, count), style = MaterialTheme.typography.bodyMedium)
        Row(Modifier.padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedButton(onClick = onReview) { Text(stringResource(R.string.taxes_moves_review)) }
            OutlinedButton(onClick = onUndo, enabled = !busy) { Text(stringResource(R.string.taxes_moves_undo)) }
            TextButton(onClick = onDismiss, enabled = !busy) { Text(stringResource(R.string.taxes_moves_dismiss)) }
        }
    }
}
