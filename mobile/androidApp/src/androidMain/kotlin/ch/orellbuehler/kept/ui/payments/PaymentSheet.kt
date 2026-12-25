package ch.orellbuehler.kept.ui.payments

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.ui.accounts.AccountDialog
import ch.orellbuehler.kept.ui.accounts.AccountDialogs
import ch.orellbuehler.kept.ui.accounts.AccountViewModel
import ch.orellbuehler.kept.ui.accounts.TransactionContent
import ch.orellbuehler.kept.ui.accounts.TxQuery
import ch.orellbuehler.kept.ui.common.Load
import ch.orellbuehler.kept.ui.common.UiEvent
import ch.orellbuehler.kept.ui.common.keptViewModel
import ch.orellbuehler.kept.ui.components.AsOfBanner
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes
import kotlinx.coroutines.flow.MutableStateFlow

/**
 * The details of one payment over the list. They come from its account's page with `?tx=`, which
 * carries the payment wherever it sits in that account. [onDismiss] says whether something was saved.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun PaymentSheet(
    accountId: String,
    transactionId: String,
    nav: Navigator,
    onMessage: (String) -> Unit,
    onDismiss: (changed: Boolean) -> Unit,
) {
    val vm =
        keptViewModel(key = "payment-$transactionId") {
            AccountViewModel(it, accountId, MutableStateFlow(TxQuery(tx = transactionId)))
        }
    val state by vm.state.collectAsStateWithLifecycle()
    val busy by vm.busy.collectAsStateWithLifecycle()
    val errors by vm.formErrors.collectAsStateWithLifecycle()
    var dialog by remember { mutableStateOf<AccountDialog?>(null) }
    var changed by rememberSaveable { mutableStateOf(false) }
    var found by rememberSaveable { mutableStateOf(false) }
    val page = (state as? Load.Ready)?.value
    val tx = page?.transaction(transactionId)

    fun close() {
        vm.clearCandidates()
        vm.clearCategoryRule()
        onDismiss(changed || busy)
    }

    // A view model kept from an earlier opening holds old data.
    LaunchedEffect(vm) { if (vm.state.value is Load.Ready) vm.refresh() }
    LaunchedEffect(vm) {
        vm.events.collect { event ->
            when (event) {
                UiEvent.Saved -> {
                    changed = true
                    dialog = null
                }
                is UiEvent.Navigate -> {
                    close()
                    nav.openWebPath(event.webPath)
                }
                is UiEvent.Message -> onMessage(event.text)
            }
        }
    }
    // Gone after it was shown: it was deleted.
    LaunchedEffect(page) {
        if (tx != null) {
            found = true
        } else if (page != null && found) {
            close()
        }
    }

    ModalBottomSheet(onDismissRequest = ::close, sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)) {
        val failed = state as? Load.Failed
        (state as? Load.Ready)?.let { ready -> ready.asOf?.let { AsOfBanner(it, ready.refreshing) } }
        when {
            page != null && tx != null ->
                TransactionContent(
                    page = page,
                    tx = tx,
                    vm = vm,
                    nav = nav,
                    onDismiss = ::close,
                    onEdit = {
                        vm.clearFormErrors()
                        dialog = AccountDialog.EditTransaction(tx)
                    },
                    onDelete = { dialog = AccountDialog.DeleteTransaction(tx) },
                )
            failed != null -> PaymentNotice(failed.message, stringResource(R.string.retry), vm::refresh)
            page != null && !found ->
                PaymentNotice(stringResource(R.string.payments_not_found), stringResource(R.string.payments_open_account)) {
                    close()
                    nav.open(Routes.account(accountId))
                }
            else ->
                Column(Modifier.fillMaxWidth().padding(48.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                    CircularProgressIndicator()
                }
        }
    }

    if (page != null) {
        AccountDialogs(page, dialog, vm, busy, errors, nav, onClose = { dialog = null }, onOpen = { dialog = it }, onTransactionGone = {})
    }
}

@Composable
private fun PaymentNotice(
    text: String,
    action: String,
    onAction: () -> Unit,
) {
    Column(
        Modifier.fillMaxWidth().navigationBarsPadding().padding(20.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Text(text, style = MaterialTheme.typography.bodyMedium)
        Button(onClick = onAction) { Text(action) }
    }
}
