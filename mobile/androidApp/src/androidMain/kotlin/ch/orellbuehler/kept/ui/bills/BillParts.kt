package ch.orellbuehler.kept.ui.bills

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.BillSuggestion
import ch.orellbuehler.kept.model.BillTransaction
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.AmountTone
import ch.orellbuehler.kept.ui.components.Pill
import ch.orellbuehler.kept.ui.theme.kept

fun statusLabel(status: String): Int =
    when (status) {
        "partially_paid" -> R.string.bills_status_partially_paid
        "paid" -> R.string.bills_status_paid
        "overpaid" -> R.string.bills_status_overpaid
        "credit_due" -> R.string.bills_status_credit_due
        "cancelled" -> R.string.bills_status_cancelled
        else -> R.string.bills_status_open
    }

@Composable
fun StatusPill(
    status: String,
    modifier: Modifier = Modifier,
) {
    val color =
        when (status) {
            "paid" -> MaterialTheme.kept.positive
            "partially_paid" -> MaterialTheme.kept.warning
            "overpaid", "credit_due" -> MaterialTheme.colorScheme.tertiary
            else -> MaterialTheme.colorScheme.onSurfaceVariant
        }
    Pill(stringResource(statusLabel(status)), modifier, color)
}

@Composable
fun dueHintText(hint: DueHint): String =
    when (hint) {
        is DueHint.Overdue -> pluralStringResource(R.plurals.bills_days_overdue, hint.days, hint.days)
        DueHint.Today -> stringResource(R.string.bills_due_today)
        DueHint.Tomorrow -> stringResource(R.string.bills_due_tomorrow)
        is DueHint.InDays -> pluralStringResource(R.plurals.bills_due_in_days, hint.days, hint.days)
    }

@Composable
fun HintText(
    text: String,
    modifier: Modifier = Modifier,
    color: Color = MaterialTheme.colorScheme.onSurfaceVariant,
) {
    Text(text, modifier = modifier, style = MaterialTheme.typography.bodySmall, color = color)
}

@Composable
fun transactionTitle(tx: BillTransaction): String = tx.counterpartyName ?: tx.description ?: stringResource(R.string.bills_transaction)

/** The payment a suggestion is about. */
@Composable
fun SuggestionPayment(tx: BillTransaction) {
    val formats = LocalFormats.current
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Column(Modifier.weight(1f)) {
            Text(transactionTitle(tx), style = MaterialTheme.typography.bodyLarge)
            HintText("${formats.date(tx.bookingDate)} · ${tx.accountName}")
        }
        AmountText(tx.amount, tx.currency, tone = AmountTone.SIGNED, style = MaterialTheme.typography.bodyLarge)
    }
}

/**
 * Why a payment is suggested and what to watch out for. [onBillPage] words it for the bill's own page, where
 * [billRemaining] also tells a part payment apart.
 */
@Composable
fun SuggestionReason(
    suggestion: BillSuggestion,
    onBillPage: Boolean,
    otherBills: Boolean,
    billRemaining: Long? = null,
) {
    val formats = LocalFormats.current
    val currency = suggestion.bill.currency
    val refund = suggestion.amount < 0
    val notes = suggestionNotes(suggestion)
    val rule =
        if (suggestion.rule == "reference") {
            if (onBillPage) R.string.bills_same_reference_bill else R.string.bills_same_reference
        } else {
            if (onBillPage) R.string.bills_same_iban_bill else R.string.bills_same_iban
        }
    val sentences = mutableListOf(stringResource(rule))
    if (suggestion.amount != Math.abs(suggestion.transaction.amount) || refund) {
        val applies = if (onBillPage) R.string.bills_applies_bill else R.string.bills_applies
        sentences += stringResource(applies, formats.money(suggestion.amount, currency))
    }
    if (refund) sentences += stringResource(R.string.bills_refund_note)
    if (billRemaining != null && suggestion.amount > 0 && suggestion.amount < billRemaining) {
        sentences += stringResource(R.string.bills_part_payment, formats.money(billRemaining - suggestion.amount, currency))
    }
    HintText(sentences.joinToString(" "))
    notes.forEach { note ->
        val text =
            when (note) {
                SuggestionNote.IBAN_MISMATCH -> R.string.bills_note_iban_mismatch
                SuggestionNote.OTHER_PAYMENTS -> R.string.bills_note_other_payments
                SuggestionNote.OTHER_BILLS -> R.string.bills_note_other_bills.takeIf { otherBills } ?: return@forEach
                SuggestionNote.SEVERAL_MATCHES -> R.string.bills_several_matches
            }
        HintText(stringResource(text), color = MaterialTheme.kept.warning)
    }
}

/** Yes or no to one suggestion. */
@Composable
fun SuggestionButtons(
    several: Boolean,
    primary: Boolean,
    busy: Boolean,
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
) {
    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        val yes = stringResource(if (several) R.string.bills_paid_this_one else R.string.bills_yes_link)
        if (primary) {
            Button(onClick = onConfirm, enabled = !busy) { Text(yes) }
        } else {
            OutlinedButton(onClick = onConfirm, enabled = !busy) { Text(yes) }
        }
        TextButton(onClick = onDismiss, enabled = !busy) {
            Text(stringResource(if (several) R.string.bills_not_this_one else R.string.bills_no))
        }
    }
}
