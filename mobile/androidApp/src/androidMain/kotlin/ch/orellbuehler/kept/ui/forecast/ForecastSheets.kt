package ch.orellbuehler.kept.ui.forecast

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.res.stringResource
import ch.orellbuehler.kept.Amounts
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.ForecastAccount
import ch.orellbuehler.kept.model.ForecastAccountSettings
import ch.orellbuehler.kept.model.ForecastPlanned
import ch.orellbuehler.kept.ui.components.AmountField
import ch.orellbuehler.kept.ui.components.Choice
import ch.orellbuehler.kept.ui.components.ChoiceField
import ch.orellbuehler.kept.ui.components.DateField
import ch.orellbuehler.kept.ui.components.FormSheet
import ch.orellbuehler.kept.ui.components.FormTextField
import ch.orellbuehler.kept.ui.components.SwitchRow

@Composable
internal fun PlannedSheet(
    item: ForecastPlanned?,
    today: String,
    accounts: List<ForecastAccount>,
    busy: Boolean,
    errors: Map<String, String>,
    onDismiss: () -> Unit,
    onSubmit: (Map<String, String?>) -> Unit,
) {
    val currencies = accounts.map { it.currency }.distinct().sorted()
    var label by rememberSaveable { mutableStateOf(item?.label.orEmpty()) }
    var date by rememberSaveable { mutableStateOf(item?.date ?: today) }
    var direction by rememberSaveable { mutableStateOf(item?.let { plannedDirection(it.amount) } ?: "expense") }
    var accountId by rememberSaveable { mutableStateOf(item?.accountId.orEmpty()) }
    var amount by rememberSaveable { mutableStateOf(item?.let { Amounts.toInput(kotlin.math.abs(it.amount), it.currency) }.orEmpty()) }
    var currency by rememberSaveable { mutableStateOf(item?.currency ?: currencies.firstOrNull().orEmpty()) }
    FormSheet(
        title = stringResource(if (item == null) R.string.forecast_add_planned else R.string.forecast_planned_edit_title),
        onDismiss = onDismiss,
        onSubmit = { onSubmit(plannedFields(item?.id, label, date, direction, amount, accountId, currency)) },
        busy = busy,
        error = errors["form"],
        submitLabel = stringResource(if (item == null) R.string.add else R.string.save),
    ) {
        Text(
            stringResource(R.string.forecast_planned_hint),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        FormTextField(
            label = stringResource(R.string.forecast_field_description),
            value = label,
            onValueChange = { label = it.take(80) },
            error = errors["label"],
            capitalization = androidx.compose.ui.text.input.KeyboardCapitalization.Sentences,
        )
        DateField(
            label = stringResource(R.string.forecast_field_date),
            value = date,
            onValueChange = { date = it },
            error = errors["date"],
        )
        ChoiceField(
            label = stringResource(R.string.forecast_field_type),
            options =
                listOf(
                    Choice("expense", stringResource(R.string.forecast_type_expense)),
                    Choice("income", stringResource(R.string.forecast_type_income)),
                ),
            selected = direction,
            onSelect = { direction = it },
            error = errors["direction"],
        )
        ChoiceField(
            label = stringResource(R.string.forecast_field_account),
            options =
                listOf(Choice("", stringResource(R.string.forecast_no_account))) +
                    accounts.map { Choice(it.accountId, "${it.name} (${it.currency})") },
            selected = accountId,
            onSelect = { accountId = it },
            error = errors["accountId"],
        )
        AmountField(
            label = stringResource(R.string.forecast_field_amount),
            value = amount,
            onValueChange = { amount = it },
            error = errors["amount"],
        )
        FormTextField(
            label = stringResource(R.string.forecast_field_currency),
            value = currency,
            onValueChange = { currency = it.uppercase().take(3) },
            error = errors["currency"],
            enabled = accountId.isEmpty(),
        )
    }
}

@Composable
internal fun SettingsSheet(
    account: ForecastAccount,
    settings: ForecastAccountSettings?,
    /** Opened from "Choose paying account": the switch starts on. */
    asPayer: Boolean,
    busy: Boolean,
    errors: Map<String, String>,
    onDismiss: () -> Unit,
    onSubmit: (Map<String, String?>) -> Unit,
) {
    var threshold by rememberSaveable { mutableStateOf(settings?.threshold?.let { Amounts.toInput(it, account.currency) }.orEmpty()) }
    var defaultPayment by rememberSaveable { mutableStateOf(asPayer || settings?.defaultPayment == true) }
    FormSheet(
        title = stringResource(R.string.forecast_settings_for, account.name),
        onDismiss = onDismiss,
        onSubmit = { onSubmit(settingsFields(account.accountId, threshold, defaultPayment)) },
        busy = busy,
        error = errors["form"],
    ) {
        Text(
            stringResource(R.string.forecast_settings_hint),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        AmountField(
            label = stringResource(R.string.forecast_settings_threshold, account.currency),
            value = threshold,
            onValueChange = { threshold = it },
            error = errors["threshold"],
        )
        SwitchRow(
            title = stringResource(R.string.forecast_settings_default, account.currency),
            checked = defaultPayment,
            onCheckedChange = { defaultPayment = it },
        )
    }
}
