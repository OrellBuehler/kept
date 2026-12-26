package ch.orellbuehler.kept.ui.accounts

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.History
import androidx.compose.material.icons.outlined.Upload
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import ch.orellbuehler.kept.Amounts
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.AccountImportImpact
import ch.orellbuehler.kept.model.AccountImportRow
import ch.orellbuehler.kept.model.AccountImportsPage
import ch.orellbuehler.kept.model.ApiJson
import ch.orellbuehler.kept.model.load
import ch.orellbuehler.kept.ui.common.Load
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.common.PageViewModel
import ch.orellbuehler.kept.ui.common.UiEvent
import ch.orellbuehler.kept.ui.common.keptViewModel
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.MessagePane
import ch.orellbuehler.kept.ui.components.PageScaffold
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.imports.formatDateTime
import ch.orellbuehler.kept.ui.imports.formatName
import ch.orellbuehler.kept.ui.imports.formatPeriod
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes
import ch.orellbuehler.kept.ui.theme.kept
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.serialization.Serializable
import kotlinx.serialization.SerializationException

@Serializable
internal data class UndoResult(
    val removedTransactions: Int = 0,
    val restoredManual: Int = 0,
)

class AccountImportsViewModel(
    sdk: KeptSdk,
    private val id: String,
) : PageViewModel<AccountImportsPage>(sdk, { it.load("accounts/$id/imports") }) {
    private val mutableUndone = MutableStateFlow<UndoResult?>(null)

    /** What the last undo did, until the notice is dismissed. */
    internal val undone: StateFlow<UndoResult?> = mutableUndone.asStateFlow()

    fun undo(importId: String) =
        submit("accounts/$id/imports", "undo", idForm("importId" to importId), showRefusal = true) { result ->
            mutableUndone.value =
                try {
                    ApiJson.decodeFromString<UndoResult>(result.json)
                } catch (e: SerializationException) {
                    UndoResult()
                }
        }

    fun dismissUndone() {
        mutableUndone.value = null
    }
}

/** The statements imported into an account, newest first, each with an undo. */
@Composable
fun AccountImportsScreen(
    id: String,
    nav: Navigator,
) {
    val vm = keptViewModel(key = "account-imports-$id") { AccountImportsViewModel(it, id) }
    val state by vm.state.collectAsStateWithLifecycle()
    val undone by vm.undone.collectAsStateWithLifecycle()
    var target by remember { mutableStateOf<AccountImportRow?>(null) }

    PageScaffold(
        title = stringResource(R.string.accounts_import_history),
        state = state,
        onRefresh = vm::refresh,
        onBack = nav::back,
        events = vm.events,
        onEvent = { event ->
            if (event is UiEvent.Navigate) nav.openWebPath(event.webPath, replace = true)
        },
    ) { page, padding ->
        if (page.imports.isEmpty()) {
            MessagePane(
                icon = Icons.Outlined.History,
                title = stringResource(R.string.accounts_imports_empty_title),
                text = stringResource(R.string.accounts_imports_empty_text, page.account.name),
                action = stringResource(R.string.accounts_import_statement),
                onAction = { nav.open(Routes.IMPORT) },
            )
        } else {
            LazyColumn(contentPadding = padding, verticalArrangement = Arrangement.spacedBy(12.dp)) {
                item(key = "head") {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(page.account.name, style = MaterialTheme.typography.titleMedium, modifier = Modifier.weight(1f))
                        Button(onClick = { nav.open(Routes.IMPORT) }) {
                            Icon(Icons.Outlined.Upload, contentDescription = null, modifier = Modifier.size(18.dp))
                            Text(stringResource(R.string.accounts_import_statement), Modifier.padding(start = 6.dp))
                        }
                    }
                }
                undone?.let { result ->
                    item(key = "undone") {
                        SectionCard(onClick = vm::dismissUndone) {
                            val removed = result.removedTransactions
                            Text(
                                pluralStringResource(R.plurals.accounts_import_undone, removed, removed),
                                style = MaterialTheme.typography.bodyMedium,
                            )
                            val restored = result.restoredManual
                            if (restored > 0) {
                                Text(
                                    pluralStringResource(R.plurals.accounts_import_restored, restored, restored),
                                    style = MaterialTheme.typography.bodyMedium,
                                )
                            }
                        }
                    }
                }
                items(page.imports, key = { it.id }) { row -> ImportCard(row) { target = row } }
            }
        }
    }

    target?.let { row ->
        val page = (state as? Load.Ready)?.value
        UndoDialog(
            row = row,
            impact = page?.impacts?.get(row.id) ?: AccountImportImpact(),
            onConfirm = { vm.undo(row.id) },
            onDismiss = { target = null },
        )
    }
}

@Composable
private fun ImportCard(
    row: AccountImportRow,
    onUndo: () -> Unit,
) {
    val formats = LocalFormats.current
    var expanded by remember(row.id) { mutableStateOf(false) }
    val new = pluralStringResource(R.plurals.accounts_import_new, row.newCount, row.newCount)
    val counts =
        if (row.duplicateCount > 0) "$new, ${stringResource(R.string.accounts_import_there, row.duplicateCount)}" else new
    SectionCard {
        Row(verticalAlignment = Alignment.Top, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(
                    formatPeriod(row.statementFrom, row.statementTo, formats) ?: stringResource(R.string.accounts_no_period),
                    style = MaterialTheme.typography.bodyLarge,
                    fontWeight = FontWeight.Medium,
                )
                Text(counts, style = MaterialTheme.typography.bodyMedium)
                Text(
                    stringResource(
                        R.string.accounts_imported_line,
                        formatDateTime(row.createdAt, formats.locale),
                        row.fileName,
                        formatName(row.format),
                    ),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                if (row.openingBalance != null || row.closingBalance != null) {
                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                        Text(
                            stringResource(R.string.accounts_import_balance),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        BalanceOrDash(row.openingBalance, row.currency)
                        Text("→", color = MaterialTheme.colorScheme.onSurfaceVariant)
                        BalanceOrDash(row.closingBalance, row.currency)
                    }
                }
            }
            TextButton(onClick = onUndo) { Text(stringResource(R.string.accounts_undo)) }
        }
        if (row.warnings.isNotEmpty()) {
            TextButton(onClick = { expanded = !expanded }) {
                Icon(
                    Icons.Outlined.WarningAmber,
                    contentDescription = null,
                    tint = MaterialTheme.kept.warning,
                    modifier = Modifier.size(16.dp),
                )
                Text(
                    pluralStringResource(R.plurals.accounts_import_warnings, row.warnings.size, row.warnings.size),
                    Modifier.padding(start = 6.dp),
                    color = MaterialTheme.kept.warning,
                )
            }
            if (expanded) {
                val hideAmounts = LocalFormats.current.hideAmounts
                row.warnings.forEach {
                    Text(
                        "• " + if (hideAmounts) Amounts.mask(it) else it,
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        }
    }
}

@Composable
private fun BalanceOrDash(
    amount: Long?,
    currency: String,
) {
    if (amount != null) {
        AmountText(amount, currency, style = MaterialTheme.typography.bodyMedium)
    } else {
        Text("—", color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@Composable
private fun UndoDialog(
    row: AccountImportRow,
    impact: AccountImportImpact,
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
) {
    val lost = describeImpact(impact)
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.accounts_undo_title)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(pluralStringResource(R.plurals.accounts_undo_text, row.newCount, row.newCount))
                if (impact.restored > 0) {
                    Text(pluralStringResource(R.plurals.accounts_undo_restored, impact.restored, impact.restored))
                }
                Text(row.fileName, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                if (lost.isNotEmpty()) {
                    Text(
                        stringResource(R.string.accounts_undo_lost),
                        style = MaterialTheme.typography.titleSmall,
                        color = MaterialTheme.colorScheme.error,
                    )
                    lost.forEach { Text("• " + impactText(it), style = MaterialTheme.typography.bodyMedium) }
                }
            }
        },
        confirmButton = {
            TextButton(
                onClick = {
                    onDismiss()
                    onConfirm()
                },
                colors = ButtonDefaults.textButtonColors(contentColor = MaterialTheme.colorScheme.error),
            ) { Text(stringResource(R.string.accounts_undo_confirm)) }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.cancel)) } },
    )
}

@Composable
private fun impactText(line: ImpactLine): String {
    val plural =
        when (line.kind) {
            ImpactKind.CATEGORIZED -> R.plurals.accounts_impact_categorized
            ImpactKind.NOTES -> R.plurals.accounts_impact_notes
            ImpactKind.TAX_YEARS -> R.plurals.accounts_impact_tax_years
            ImpactKind.DEDUCTION_YEARS -> R.plurals.accounts_impact_deduction_years
            ImpactKind.BILL_ALLOCATIONS -> R.plurals.accounts_impact_bills
            ImpactKind.PILLAR_3A -> R.plurals.accounts_impact_pillar3a
            ImpactKind.TRANSFER_LINKS -> R.plurals.accounts_impact_links
            ImpactKind.MIRRORS -> R.plurals.accounts_impact_mirrors
        }
    return pluralStringResource(plural, line.count, line.count)
}
