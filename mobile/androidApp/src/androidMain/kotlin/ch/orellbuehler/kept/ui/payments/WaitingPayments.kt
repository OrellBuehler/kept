package ch.orellbuehler.kept.ui.payments

import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import ch.orellbuehler.kept.Amounts
import ch.orellbuehler.kept.PaymentQueue
import ch.orellbuehler.kept.QueuedPayment
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.ui.common.Load
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.common.LocalSdk
import ch.orellbuehler.kept.ui.common.PageViewModel
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.AmountTone
import ch.orellbuehler.kept.ui.components.ListRow
import ch.orellbuehler.kept.ui.components.Pill
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.theme.kept
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch

/** For a list of payments: sends what waits once the server answers, and loads again when some of it got through. */
fun PageViewModel<*>.followPaymentQueue(queue: PaymentQueue) {
    viewModelScope.launch {
        state.collect {
            val live = it is Load.Ready && it.asOf == null && !it.refreshing
            if (live && queue.state.value.unsent) queue.send()
        }
    }
    viewModelScope.launch {
        queue.state
            .map { it.sent }
            .distinctUntilChanged()
            .drop(1)
            .collect { refresh() }
    }
}

/** The payments the server does not have yet, of [accountId] or of all accounts; nothing without any. A tap opens the form. */
@Composable
fun WaitingPayments(
    accountId: String? = null,
    onMessage: (String) -> Unit,
) {
    val queue by LocalSdk.current.paymentQueue.state
        .collectAsStateWithLifecycle()
    val payments = queue.payments.filter { accountId == null || it.accountId == accountId }
    var opened by remember { mutableStateOf<QueuedPayment?>(null) }
    val added = stringResource(R.string.payments_added)
    val kept = stringResource(R.string.payments_kept)
    if (payments.isNotEmpty()) {
        SectionCard(title = stringResource(R.string.payments_waiting_title), contentPadding = false) {
            payments.forEach { payment ->
                WaitingRow(payment, showAccount = accountId == null) { opened = payment }
                RowDivider()
            }
            Text(
                stringResource(R.string.payments_waiting_text),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(horizontal = 16.dp, vertical = 12.dp),
            )
        }
    }
    opened?.let {
        AddPaymentSheet(onDismiss = { opened = null }, waits = it) { waiting ->
            opened = null
            onMessage(if (waiting) kept else added)
        }
    }
}

@Composable
private fun WaitingRow(
    payment: QueuedPayment,
    showAccount: Boolean,
    onClick: () -> Unit,
) {
    val date = LocalFormats.current.date(payment.date)
    ListRow(
        title = payment.title.ifEmpty { stringResource(R.string.payments_no_description) },
        subtitle = if (showAccount) "$date · ${payment.accountName}" else date,
        onClick = onClick,
    ) {
        payment.minor?.let { AmountText(it, payment.currency, tone = AmountTone.SIGNED, showPlus = it > 0) }
        if (payment.problem == null) {
            Pill(stringResource(R.string.payments_waiting_waits))
        } else {
            Pill(stringResource(R.string.payments_waiting_problem), color = MaterialTheme.kept.warning)
        }
    }
}

/** A message of the server, which may name amounts. */
@Composable
internal fun maskedIfHidden(text: String): String = if (LocalFormats.current.hideAmounts) Amounts.mask(text) else text
