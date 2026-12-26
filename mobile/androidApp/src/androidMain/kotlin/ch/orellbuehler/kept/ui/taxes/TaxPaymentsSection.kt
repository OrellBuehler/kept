package ch.orellbuehler.kept.ui.taxes

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.TaxCredit
import ch.orellbuehler.kept.model.TaxPayment
import ch.orellbuehler.kept.model.TaxReconciliation
import ch.orellbuehler.kept.model.TaxRow
import ch.orellbuehler.kept.model.TaxSuggestion
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.FoldRow
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes

/** Your payments and the tax office's statement lines; the lines that match are folded away. */
@Composable
fun TaxPaymentsSection(
    rec: TaxReconciliation,
    onTag: (String) -> Unit,
    onUntag: (String) -> Unit,
    onEditCredit: (TaxCredit) -> Unit,
    onDeleteCredit: (TaxCredit) -> Unit,
    onAddCredit: () -> Unit,
    nav: Navigator,
) {
    val currency = rec.year.currency
    if (rec.otherCurrencyLines > 0) {
        TaxHint(pluralStringResource(R.plurals.taxes_other_currency, rec.otherCurrencyLines, rec.otherCurrencyLines, currency))
    }
    if (!rec.hasStatement) {
        SectionCard(title = stringResource(R.string.taxes_your_payments), contentPadding = false) {
            val payments = rec.payments
            if (payments.isEmpty()) TaxHint(stringResource(R.string.taxes_no_payments, rec.year.year), Modifier.padding(16.dp))
            payments.forEachIndexed { index, payment ->
                if (index > 0) RowDivider()
                Box(Modifier.padding(16.dp)) { PaymentBlock(payment, currency, false, onUntag, nav) }
            }
        }
        SectionCard(title = stringResource(R.string.taxes_statement), subtitle = stringResource(R.string.taxes_statement_text)) {
            OutlinedButton(onClick = onAddCredit) { Text(stringResource(R.string.taxes_add_line)) }
        }
        return
    }
    var showMatched by rememberSaveable { mutableStateOf(false) }
    val (matched, different) = rec.rows.partition { it.kind == "matched" }
    val row: @Composable (TaxRow) -> Unit = {
        ReconciliationRow(
            it,
            currency,
            suggestions = it.office?.let { office -> suggestionsFor(rec, office) }.orEmpty(),
            onTag = onTag,
            onUntag = onUntag,
            onEditCredit = onEditCredit,
            onDeleteCredit = onDeleteCredit,
            nav = nav,
        )
    }
    SectionCard(title = stringResource(R.string.taxes_both), contentPadding = false) {
        different.forEachIndexed { index, item ->
            if (index > 0) RowDivider()
            row(item)
        }
        if (matched.isNotEmpty()) {
            if (different.isNotEmpty()) RowDivider()
            FoldRow(
                pluralStringResource(R.plurals.taxes_matching, matched.size, matched.size),
                showMatched,
                { showMatched = !showMatched },
            )
            if (showMatched) {
                matched.forEach {
                    RowDivider()
                    row(it)
                }
            }
        }
        Box(Modifier.padding(16.dp)) {
            Button(onClick = onAddCredit) { Text(stringResource(R.string.taxes_add_line)) }
        }
    }
}

@Composable
private fun ReconciliationRow(
    row: TaxRow,
    currency: String,
    suggestions: List<TaxSuggestion>,
    onTag: (String) -> Unit,
    onUntag: (String) -> Unit,
    onEditCredit: (TaxCredit) -> Unit,
    onDeleteCredit: (TaxCredit) -> Unit,
    nav: Navigator,
) {
    val formats = LocalFormats.current
    val problem = row.kind != "matched"
    Column(Modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (row.kind == "amount_mismatch") {
            Problem(stringResource(R.string.taxes_differ_by, formats.money(row.difference, currency)))
        }
        TaxHint(stringResource(R.string.taxes_you))
        val mine = row.mine
        if (mine == null) {
            Problem(stringResource(R.string.taxes_no_payment_of_yours))
        } else {
            PaymentBlock(mine, currency, problem, onUntag, nav)
        }
        TaxHint(stringResource(R.string.taxes_tax_office))
        val office = row.office
        if (office == null) {
            Problem(stringResource(R.string.taxes_not_on_statement))
        } else {
            LineBlock(
                date = office.date,
                title = office.description ?: stringResource(R.string.taxes_payment_received),
                reference = office.reference.takeIf { problem },
                amount = office.amount,
                currency = currency,
                action = {
                    Row {
                        IconButton(onClick = { onEditCredit(office) }) {
                            Icon(Icons.Outlined.Edit, contentDescription = stringResource(R.string.taxes_edit_line))
                        }
                        IconButton(onClick = { onDeleteCredit(office) }) {
                            Icon(Icons.Outlined.Delete, contentDescription = stringResource(R.string.taxes_delete_line))
                        }
                    }
                },
            )
        }
        if (row.kind == "missing_mine") {
            suggestions.forEach { suggestion ->
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text(
                            stringResource(R.string.taxes_possible_payment, formats.date(suggestion.bookingDate)),
                            style = MaterialTheme.typography.bodyMedium,
                        )
                        TaxHint(listOfNotNull(suggestion.label, formats.money(suggestion.amount, currency)).joinToString(" · "))
                    }
                    OutlinedButton(onClick = { onTag(suggestion.transactionId) }) { Text(stringResource(R.string.taxes_count_as_payment)) }
                }
            }
        }
    }
}

@Composable
private fun Problem(text: String) {
    Text(text, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodyMedium)
}

@Composable
private fun PaymentBlock(
    payment: TaxPayment,
    currency: String,
    showReference: Boolean,
    onUntag: (String) -> Unit,
    nav: Navigator,
) {
    val bill = payment.billIds.firstOrNull()?.takeIf { payment.via == "bill" }
    LineBlock(
        date = payment.date,
        title = payment.label ?: stringResource(R.string.taxes_payment),
        reference = payment.reference.takeIf { showReference },
        amount = payment.amount,
        currency = currency,
        origin = stringResource(if (payment.via == "bill") R.string.taxes_via_bill else R.string.taxes_via_tagged),
        onOrigin = { nav.open(bill?.let(Routes::bill) ?: Routes.account(payment.accountId)) },
        action =
            if (payment.via == "tagged") {
                {
                    IconButton(onClick = { onUntag(payment.transactionId) }) {
                        Icon(Icons.Outlined.Close, contentDescription = stringResource(R.string.taxes_untag))
                    }
                }
            } else {
                null
            },
    )
}

@Composable
private fun LineBlock(
    date: String,
    title: String,
    reference: String?,
    amount: Long,
    currency: String,
    origin: String? = null,
    onOrigin: () -> Unit = {},
    action: (@Composable () -> Unit)?,
) {
    val formats = LocalFormats.current
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Text(title, style = MaterialTheme.typography.bodyMedium, maxLines = 2, overflow = TextOverflow.Ellipsis)
            TaxHint(formats.date(date))
            if (!reference.isNullOrBlank()) {
                Text(
                    reference,
                    style = MaterialTheme.typography.bodySmall,
                    fontFamily = FontFamily.Monospace,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            if (origin != null) {
                Text(
                    origin,
                    Modifier.clickable(onClick = onOrigin).padding(vertical = 4.dp),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.primary,
                )
            }
        }
        AmountText(amount, currency, fontWeight = FontWeight.Medium)
        action?.invoke()
    }
}
