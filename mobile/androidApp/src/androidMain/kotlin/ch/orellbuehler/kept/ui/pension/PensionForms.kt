package ch.orellbuehler.kept.ui.pension

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.PhotoCamera
import androidx.compose.material.icons.outlined.UploadFile
import androidx.compose.material3.CircularProgressIndicator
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
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.PensionPage
import ch.orellbuehler.kept.ui.bills.UploadPrep
import ch.orellbuehler.kept.ui.bills.rememberDocumentSource
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.components.AmountField
import ch.orellbuehler.kept.ui.components.Choice
import ch.orellbuehler.kept.ui.components.ChoiceField
import ch.orellbuehler.kept.ui.components.DateField
import ch.orellbuehler.kept.ui.components.FormSheet
import ch.orellbuehler.kept.ui.components.FormTextField
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.SwitchRow
import java.time.Month
import java.time.format.TextStyle

/** Fills in the form from the certificate as a file or a photo. */
@Composable
private fun CertificateDocument(
    reading: CertificateReading,
    enabled: Boolean,
    onRead: (UploadPrep.Ready) -> Unit,
    onUnusable: (String) -> Unit,
) {
    val tooLarge = stringResource(R.string.bills_upload_too_large)
    val notSupported = stringResource(R.string.bills_upload_not_supported)
    val unreadable = stringResource(R.string.bills_upload_unreadable)
    val noCamera = stringResource(R.string.bills_upload_no_camera)
    val source =
        rememberDocumentSource { prep ->
            when (prep) {
                is UploadPrep.Ready -> onRead(prep)
                UploadPrep.TooLarge -> onUnusable(tooLarge)
                UploadPrep.NotSupported -> onUnusable(notSupported)
                UploadPrep.Unreadable -> onUnusable(unreadable)
                UploadPrep.NoCamera -> onUnusable(noCamera)
            }
        }
    val working = source.reading || reading == CertificateReading.Running
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        OutlinedButton(onClick = source.pickFile, enabled = enabled && !working, modifier = Modifier.fillMaxWidth()) {
            Icon(Icons.Outlined.UploadFile, contentDescription = null, modifier = Modifier.size(18.dp))
            Text(stringResource(R.string.pension_read_file), Modifier.padding(start = 8.dp))
        }
        OutlinedButton(onClick = source.takePhoto, enabled = enabled && !working, modifier = Modifier.fillMaxWidth()) {
            Icon(Icons.Outlined.PhotoCamera, contentDescription = null, modifier = Modifier.size(18.dp))
            Text(stringResource(R.string.pension_read_photo), Modifier.padding(start = 8.dp))
        }
        Column(Modifier.semantics { liveRegion = LiveRegionMode.Polite }) {
            when {
                working ->
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
                        Text(stringResource(R.string.pension_reading), style = MaterialTheme.typography.bodyMedium)
                    }
                reading is CertificateReading.Failed ->
                    Text(reading.message, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.error)
                reading is CertificateReading.Done -> {
                    val missing = notFound(reading.found).map { stringResource(it) }.joinToString(", ")
                    Text(
                        listOfNotNull(
                            stringResource(R.string.pension_read_done),
                            missing.takeIf { it.isNotEmpty() }?.let { stringResource(R.string.pension_read_missing, it) },
                        ).joinToString(" "),
                        style = MaterialTheme.typography.bodyMedium,
                    )
                }
                else -> PensionHint(stringResource(R.string.pension_read_hint))
            }
        }
    }
}

@Composable
internal fun CertificateSheet(
    page: PensionPage,
    values: CertificateFormValues,
    onValues: (CertificateFormValues) -> Unit,
    reading: CertificateReading,
    onRead: (UploadPrep.Ready) -> Unit,
    onUnusable: (String) -> Unit,
    busy: Boolean,
    errors: Map<String, String>,
    onDismiss: () -> Unit,
    onSubmit: () -> Unit,
) {
    val choices = accountChoices(page.accounts, page.certificates.firstOrNull { it.id == values.id }?.accountId)
    var more by rememberSaveable { mutableStateOf(values.homeWithdrawal.isNotEmpty() || values.early.isNotEmpty()) }
    LaunchedEffect(errors) { if (MORE_FIELDS.any { it in errors }) more = true }
    LaunchedEffect(reading) {
        if (reading is CertificateReading.Done && (reading.found.homeWithdrawal != null || reading.found.early.isNotEmpty())) more = true
    }

    FormSheet(
        title = stringResource(if (values.id.isEmpty()) R.string.pension_form_add else R.string.pension_form_edit),
        onDismiss = onDismiss,
        onSubmit = onSubmit,
        busy = busy,
        error = formError(errors),
    ) {
        PensionHint(stringResource(R.string.pension_form_text))
        if (knowsTax(page)) CertificateDocument(reading, enabled = !busy, onRead, onUnusable)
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
        if (knowsTax(page)) {
            ChoiceField(
                label = stringResource(R.string.pension_canton),
                options = listOf(Choice("", notFilledIn)) + page.cantons.map { Choice(it.code, it.name) },
                selected = values.canton,
                onSelect = { onValues(values.copy(canton = it)) },
                error = errors["canton"],
                hint = stringResource(R.string.pension_field_canton_hint),
            )
            SwitchRow(
                title = stringResource(R.string.pension_field_married),
                checked = values.married == true,
                onCheckedChange = { onValues(values.copy(married = it)) },
            )
        }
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
