package ch.orellbuehler.kept.ui.taxes

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.TaxReconciliation
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.components.KeyValueRow
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.theme.kept
import kotlin.math.abs

/** The answer of a year first: what is open, whether the tax office's figures agree, and the figures behind it. */
@Composable
fun TaxSummaryCard(
    reconciliation: TaxReconciliation,
    onEnterTotal: () -> Unit,
) {
    val formats = LocalFormats.current
    val year = reconciliation.year
    val balance = reconciliation.balance
    val currency = year.currency
    val stated = reconciliation.hasStatement
    val hasPayments = reconciliation.payments.isNotEmpty()
    val differences = differenceCount(reconciliation.counts)

    fun money(value: Long) = formats.money(value, currency)

    SectionCard {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            year.authority?.let { TaxHint(it) }
            Text(
                when (headlineOf(reconciliation)) {
                    TaxHeadline.PAID -> stringResource(R.string.taxes_headline_paid, money(balance.paidByMe), year.year)
                    TaxHeadline.NO_PAYMENTS -> stringResource(R.string.taxes_no_payments, year.year)
                    TaxHeadline.LEFT -> stringResource(R.string.taxes_outcome_left_by_payments, money(balance.amountDue))
                    TaxHeadline.OVER -> stringResource(R.string.taxes_outcome_over_by_payments, money(balance.refundExpected))
                    TaxHeadline.COVERED -> stringResource(R.string.taxes_outcome_covered)
                    TaxHeadline.DUE -> stringResource(R.string.taxes_headline_due, money(balance.amountDue), year.year)
                    TaxHeadline.REFUND -> stringResource(R.string.taxes_headline_refund, money(balance.refundExpected), year.year)
                    TaxHeadline.SETTLED -> stringResource(R.string.taxes_headline_settled, year.year)
                },
                style = MaterialTheme.typography.headlineSmall,
                fontWeight = FontWeight.SemiBold,
                modifier = Modifier.semantics { heading() },
            )
            when {
                stated && differences > 0 ->
                    Text(
                        pluralStringResource(R.plurals.taxes_differences_found, differences, differences),
                        color = MaterialTheme.colorScheme.error,
                        style = MaterialTheme.typography.bodyMedium,
                    )
                reconciliation.reconciled ->
                    Text(
                        stringResource(R.string.taxes_all_counted),
                        color = MaterialTheme.kept.positive,
                        style = MaterialTheme.typography.bodyMedium,
                    )
                !stated && (hasPayments || balance.outcome != "unknown") -> TaxHint(stringResource(R.string.taxes_unconfirmed))
            }
            if (!hasPayments) TaxHint(stringResource(R.string.taxes_set_year))
            openByOwnPayments(reconciliation)?.let {
                TaxHint(stringResource(if (it < 0) R.string.taxes_own_back else R.string.taxes_own_open, money(abs(it))))
            }
            RowDivider()
            Column(Modifier.fillMaxWidth()) {
                if (balance.outcome != "unknown" || !hasPayments) {
                    KeyValueRow(stringResource(R.string.taxes_you_paid_label), money(balance.paidByMe))
                }
                KeyValueRow(
                    stringResource(R.string.taxes_counted_by_office),
                    if (stated) money(balance.creditedByOffice) else stringResource(R.string.taxes_not_entered),
                )
                KeyValueRow(
                    stringResource(R.string.taxes_final_amount),
                    balance.assessedTotal?.let(::money) ?: stringResource(R.string.taxes_not_known),
                )
            }
            year.notes?.takeIf { it.isNotBlank() }?.let { TaxHint(it) }
            if (balance.assessedTotal == null) {
                TaxHint(stringResource(R.string.taxes_final_amount_hint))
                OutlinedButton(onClick = onEnterTotal, modifier = Modifier.fillMaxWidth()) {
                    Text(stringResource(R.string.taxes_enter_final_amount))
                }
            }
        }
    }
}
