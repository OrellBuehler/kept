package ch.orellbuehler.kept.ui.pension

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.PensionPage
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.components.AmountField
import ch.orellbuehler.kept.ui.components.Choice
import ch.orellbuehler.kept.ui.components.ChoiceField
import ch.orellbuehler.kept.ui.components.DateField
import ch.orellbuehler.kept.ui.components.FormSheet
import ch.orellbuehler.kept.ui.components.FormTextField
import ch.orellbuehler.kept.ui.components.RowDivider
import java.time.Month
import java.time.format.TextStyle

@Composable
internal fun CertificateSheet(
    page: PensionPage,
    values: CertificateFormValues,
    onValues: (CertificateFormValues) -> Unit,
    busy: Boolean,
    errors: Map<String, String>,
    onDismiss: () -> Unit,
    onSubmit: () -> Unit,
) {
    val choices = accountChoices(page.accounts, page.certificates.firstOrNull { it.id == values.id }?.accountId)
    var more by rememberSaveable { mutableStateOf(values.homeWithdrawal.isNotEmpty() || values.early.isNotEmpty()) }
    LaunchedEffect(errors) { if (MORE_FIELDS.any { it in errors }) more = true }

    FormSheet(
        title = stringResource(if (values.id.isEmpty()) R.string.pension_form_add else R.string.pension_form_edit),
        onDismiss = onDismiss,
        onSubmit = onSubmit,
        busy = busy,
        error = formError(errors),
    ) {
        PensionHint(stringResource(R.string.pension_form_text))
        if (choices.isNotEmpty()) {
            ChoiceField(
                label = stringResource(R.string.pension_field_fund),
                options = choices.map { Choice(it.id, it.name) } + Choice("", stringResource(R.string.pension_field_fund_other)),
                selected = values.accountId,
                onSelect = { onValues(values.copy(accountId = it)) },
                error = values.accountError(errors),
                hint = stringResource(R.string.pension_field_fund_hint),
            )
        }
        if (values.newFund) {
            FormTextField(
                label = stringResource(if (choices.isEmpty()) R.string.pension_field_fund else R.string.pension_field_fund_name),
                value = values.accountName,
                onValueChange = { onValues(values.copy(accountName = it.take(80))) },
                error = values.fundNameError(errors),
                capitalization = KeyboardCapitalization.Sentences,
            )
        }
        DateField(
            label = stringResource(R.string.pension_field_as_of),
            value = values.asOf,
            onValueChange = { onValues(values.copy(asOf = it)) },
            error = errors["asOf"],
            hint = stringResource(R.string.pension_field_as_of_hint),
        )
        AmountField(
            label = stringResource(R.string.pension_savings_today),
            value = values.savings,
            onValueChange = { onValues(values.copy(savings = it)) },
            error = errors["savings"],
            hint = stringResource(R.string.pension_field_savings_hint),
            currency = PENSION_CURRENCY,
        )
        AmountField(
            label = stringResource(R.string.pension_projected),
            value = values.projected,
            onValueChange = { onValues(values.copy(projected = it)) },
            error = errors["projected"],
            hint = stringResource(R.string.pension_field_projected_hint),
            currency = PENSION_CURRENCY,
        )
        AmountField(
            label = stringResource(R.string.pension_field_interest),
            value = values.interest,
            onValueChange = { onValues(values.copy(interest = it)) },
            error = errors["interest"],
            hint = stringResource(R.string.pension_field_interest_hint),
        )
        AmountField(
            label = stringResource(R.string.pension_yearly_pension),
            value = values.yearlyPension,
            onValueChange = { onValues(values.copy(yearlyPension = it)) },
            error = errors["yearlyPension"],
            hint = stringResource(R.string.pension_field_yearly_pension_hint),
            currency = PENSION_CURRENCY,
        )
        AmountField(
            label = stringResource(R.string.pension_max_buy_in),
            value = values.maxBuyIn,
            onValueChange = { onValues(values.copy(maxBuyIn = it)) },
            error = errors["maxBuyIn"],
            hint = stringResource(R.string.pension_field_max_buy_in_hint),
            currency = PENSION_CURRENCY,
        )
        Column {
            ExpandButton(stringResource(R.string.pension_field_more), more) { more = !more }
            PensionHint(stringResource(R.string.pension_field_more_hint))
        }
        if (more) {
            AmountField(
                label = stringResource(R.string.pension_home_withdrawal),
                value = values.homeWithdrawal,
                onValueChange = { onValues(values.copy(homeWithdrawal = it)) },
                error = errors["homeWithdrawal"],
                hint = stringResource(R.string.pension_field_home_hint),
                currency = PENSION_CURRENCY,
            )
            EarlyRows(values.early, errors) { onValues(values.copy(early = it)) }
        }
    }
}

/** The rows of earlier ages. The server names a refused field, not its row, so each row shows the message. */
@Composable
private fun EarlyRows(
    rows: List<PensionEarlyRow>,
    errors: Map<String, String>,
    onRows: (List<PensionEarlyRow>) -> Unit,
) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(
            stringResource(R.string.pension_field_early),
            style = MaterialTheme.typography.titleSmall,
            modifier = Modifier.semantics { heading() },
        )
        PensionHint(stringResource(R.string.pension_field_early_hint))
        rows.forEachIndexed { index, row ->
            fun change(next: PensionEarlyRow) = onRows(rows.mapIndexed { i, old -> if (i == index) next else old })
            RowDivider()
            FormTextField(
                label = stringResource(R.string.pension_field_age),
                value = row.age,
                onValueChange = { change(row.copy(age = it.filter(Char::isDigit).take(2))) },
                error = errors["earlyAge"],
                keyboardType = KeyboardType.Number,
            )
            AmountField(
                label = stringResource(R.string.pension_field_early_savings),
                value = row.capital,
                onValueChange = { change(row.copy(capital = it)) },
                error = errors["earlyCapital"],
                currency = PENSION_CURRENCY,
            )
            AmountField(
                label = stringResource(R.string.pension_field_early_pension),
                value = row.pension,
                onValueChange = { change(row.copy(pension = it)) },
                error = errors["earlyPension"],
                currency = PENSION_CURRENCY,
            )
            TextButton(onClick = { onRows(rows.filterIndexed { i, _ -> i != index }) }) {
                Text(stringResource(R.string.pension_remove_age, row.age.ifEmpty { (index + 1).toString() }))
            }
        }
        if (rows.size < MAX_EARLY_ROWS) {
            OutlinedButton(onClick = { onRows(rows + PensionEarlyRow()) }) {
                Icon(Icons.Outlined.Add, contentDescription = null, modifier = Modifier.padding(end = 8.dp))
                Text(stringResource(R.string.pension_add_age))
            }
        }
    }
}

@Composable
internal fun ProfileSheet(
    page: PensionPage,
    values: ProfileFormValues,
    onValues: (ProfileFormValues) -> Unit,
    busy: Boolean,
    errors: Map<String, String>,
    onDismiss: () -> Unit,
    onSubmit: () -> Unit,
) {
    val formats = LocalFormats.current
    val notFilledIn = stringResource(R.string.pension_not_filled_in)
    FormSheet(
        title = stringResource(R.string.pension_you),
        onDismiss = onDismiss,
        onSubmit = onSubmit,
        busy = busy,
        error = formError(errors),
    ) {
        PensionHint(stringResource(R.string.pension_you_text))
        ChoiceField(
            label = stringResource(R.string.pension_field_month),
            options =
                listOf(Choice("", notFilledIn)) +
                    Month.entries.map {
                        Choice(it.value.toString().padStart(2, '0'), it.getDisplayName(TextStyle.FULL_STANDALONE, formats.locale))
                    },
            selected = values.month,
            onSelect = { onValues(values.copy(month = it)) },
        )
        FormTextField(
            label = stringResource(R.string.pension_field_year),
            value = values.year,
            onValueChange = { onValues(values.copy(year = it.filter(Char::isDigit).take(4))) },
            error = errors["birthMonth"],
            keyboardType = KeyboardType.Number,
        )
        ChoiceField(
            label = stringResource(R.string.pension_field_ahv),
            options =
                listOf(
                    Choice("amount", stringResource(R.string.pension_ahv_source_amount)),
                    Choice("estimate", stringResource(R.string.pension_ahv_source_estimate)),
                    Choice("none", stringResource(R.string.pension_ahv_source_none)),
                ),
            selected = values.ahvSource,
            onSelect = { onValues(values.copy(ahvSource = it)) },
            error = errors["ahvSource"],
        )
        PensionHint(stringResource(R.string.pension_field_ahv_hint))
        if (values.ahvSource == "amount") {
            AmountField(
                label = stringResource(R.string.pension_field_ahv_monthly),
                value = values.ahvMonthly,
                onValueChange = { onValues(values.copy(ahvMonthly = it)) },
                error = errors["ahvMonthly"],
                hint = stringResource(R.string.pension_field_ahv_monthly_hint),
                currency = PENSION_CURRENCY,
            )
        } else if (values.ahvSource == "estimate") {
            AmountField(
                label = stringResource(R.string.pension_field_income),
                value = values.ahvIncome,
                onValueChange = { onValues(values.copy(ahvIncome = it)) },
                error = errors["ahvIncome"],
                hint = stringResource(R.string.pension_field_income_hint),
                currency = PENSION_CURRENCY,
            )
            FormTextField(
                label = stringResource(R.string.pension_field_missing_years),
                value = values.ahvMissingYears,
                onValueChange = { onValues(values.copy(ahvMissingYears = it.filter(Char::isDigit).take(2))) },
                error = errors["ahvMissingYears"],
                hint = stringResource(R.string.pension_field_optional),
                keyboardType = KeyboardType.Number,
            )
        }
        AmountField(
            label = stringResource(R.string.pension_monthly_spending),
            value = values.monthlySpending,
            onValueChange = { onValues(values.copy(monthlySpending = it)) },
            error = errors["monthlySpending"],
            hint =
                stringResource(
                    if (page.spending == null) {
                        R.string.pension_field_spending_hint
                    } else {
                        R.string.pension_field_spending_average_hint
                    },
                ),
            currency = PENSION_CURRENCY,
            placeholder = spendingPlaceholder(page, formats.hideAmounts),
        )
    }
}
