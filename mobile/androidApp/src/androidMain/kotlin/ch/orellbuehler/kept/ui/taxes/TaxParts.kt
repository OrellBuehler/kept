package ch.orellbuehler.kept.ui.taxes

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.TaxBalance
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.components.AmountField
import ch.orellbuehler.kept.ui.components.DateField
import ch.orellbuehler.kept.ui.components.FormSheet
import ch.orellbuehler.kept.ui.components.FormTextField
import ch.orellbuehler.kept.ui.theme.kept

/** The outcome of a year in one line: what is left to pay, what comes back, or that the final amount is not known. */
@Composable
fun OutcomeText(
    balance: TaxBalance,
    currency: String,
    modifier: Modifier = Modifier,
) {
    val formats = LocalFormats.current
    val label = outcomeText(balance)
    val text =
        when (balance.outcome) {
            "due" -> stringResource(label, formats.money(balance.amountDue, currency))
            "refund" -> stringResource(label, formats.money(balance.refundExpected, currency))
            else -> stringResource(label)
        }
    val color =
        when {
            balance.outcome == "unknown" -> MaterialTheme.colorScheme.onSurfaceVariant
            balance.outcome != "due" && !balance.byPayments -> MaterialTheme.kept.positive
            else -> Color.Unspecified
        }
    Text(text, modifier, color = color, fontWeight = FontWeight.Medium)
}

@Composable
internal fun TaxHint(
    text: String,
    modifier: Modifier = Modifier,
    color: Color = MaterialTheme.colorScheme.onSurfaceVariant,
) {
    Text(text, modifier, style = MaterialTheme.typography.bodySmall, color = color)
}

@Composable
fun deductionLabel(type: String): String =
    stringResource(
        when (type) {
            "pillar_3a" -> R.string.taxes_deduction_pillar_3a
            "donations" -> R.string.taxes_deduction_donations
            "medical" -> R.string.taxes_deduction_medical
            "childcare" -> R.string.taxes_deduction_childcare
            "commuting" -> R.string.taxes_deduction_commuting
            "education" -> R.string.taxes_deduction_education
            "debt_interest" -> R.string.taxes_deduction_debt_interest
            "alimony" -> R.string.taxes_deduction_alimony
            else -> R.string.taxes_deduction_other
        },
    )

/** The form of a tax year: its [year] can be typed when adding one and is fixed when editing. */
@Composable
fun TaxYearFormSheet(
    key: Int,
    title: String,
    submitLabel: String,
    initial: TaxYearFormValues,
    yearEditable: Boolean,
    busy: Boolean,
    errors: Map<String, String>,
    onDismiss: () -> Unit,
    onSubmit: (TaxYearFormValues) -> Unit,
) {
    var year by rememberSaveable(key) { mutableStateOf(initial.year) }
    var authority by rememberSaveable(key) { mutableStateOf(initial.authority) }
    var currency by rememberSaveable(key) { mutableStateOf(initial.currency) }
    var assessed by rememberSaveable(key) { mutableStateOf(initial.assessedTotal) }
    var notes by rememberSaveable(key) { mutableStateOf(initial.notes) }
    FormSheet(
        title = title,
        onDismiss = onDismiss,
        onSubmit = { onSubmit(TaxYearFormValues(year, authority, currency, assessed, notes)) },
        busy = busy,
        error = errors["form"],
        submitLabel = submitLabel,
    ) {
        if (yearEditable) {
            FormTextField(
                stringResource(R.string.taxes_form_year),
                year,
                { year = it.filter(Char::isDigit).take(4) },
                error = errors["year"],
                keyboardType = KeyboardType.Number,
            )
        }
        FormTextField(
            stringResource(R.string.taxes_form_authority),
            authority,
            { authority = it.take(140) },
            error = errors["authority"],
            placeholder = stringResource(R.string.taxes_form_authority_placeholder),
            capitalization = KeyboardCapitalization.Words,
        )
        FormTextField(
            stringResource(R.string.taxes_form_currency),
            currency,
            { currency = it.take(3).uppercase() },
            error = errors["currency"],
            capitalization = KeyboardCapitalization.Characters,
        )
        AmountField(
            stringResource(R.string.taxes_form_assessed),
            assessed,
            { assessed = it },
            error = errors["assessedTotal"],
            hint = stringResource(R.string.taxes_form_assessed_hint),
        )
        FormTextField(
            stringResource(R.string.taxes_form_notes),
            notes,
            { notes = it.take(2000) },
            error = errors["notes"],
            singleLine = false,
        )
    }
}

@Composable
internal fun CreditSheet(
    key: Int,
    initial: CreditFormValues,
    editing: Boolean,
    busy: Boolean,
    errors: Map<String, String>,
    onDismiss: () -> Unit,
    onSubmit: (CreditFormValues) -> Unit,
) {
    var date by rememberSaveable(key) { mutableStateOf(initial.bookingDate) }
    var amount by rememberSaveable(key) { mutableStateOf(initial.amount) }
    var reference by rememberSaveable(key) { mutableStateOf(initial.reference) }
    var description by rememberSaveable(key) { mutableStateOf(initial.description) }
    FormSheet(
        title = stringResource(if (editing) R.string.taxes_edit_line_title else R.string.taxes_add_line),
        onDismiss = onDismiss,
        onSubmit = { onSubmit(CreditFormValues(date, amount, reference, description)) },
        busy = busy,
        error = errors["form"],
        submitLabel = stringResource(if (editing) R.string.taxes_line_save else R.string.taxes_line_submit),
    ) {
        TaxHint(stringResource(R.string.taxes_add_line_hint))
        DateField(stringResource(R.string.taxes_line_date), date, { date = it }, error = errors["bookingDate"])
        AmountField(stringResource(R.string.taxes_line_amount), amount, { amount = it }, error = errors["amount"])
        FormTextField(stringResource(R.string.taxes_line_reference), reference, { reference = it.take(35) }, error = errors["reference"])
        FormTextField(
            stringResource(R.string.taxes_line_description),
            description,
            { description = it.take(500) },
            error = errors["description"],
        )
    }
}
