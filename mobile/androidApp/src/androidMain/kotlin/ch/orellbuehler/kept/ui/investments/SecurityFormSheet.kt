package ch.orellbuehler.kept.ui.investments

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.unit.dp
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.SecurityItem
import ch.orellbuehler.kept.model.SecurityMatch
import ch.orellbuehler.kept.ui.common.LocalSession
import ch.orellbuehler.kept.ui.components.Choice
import ch.orellbuehler.kept.ui.components.ChoiceField
import ch.orellbuehler.kept.ui.components.FormSheet
import ch.orellbuehler.kept.ui.components.FormTextField
import ch.orellbuehler.kept.ui.components.ListRow

@Composable
internal fun SecurityFormSheet(
    key: Int,
    security: SecurityItem?,
    market: ch.orellbuehler.kept.model.InvestmentsMarketData,
    lookup: LookupState,
    busy: Boolean,
    errors: Map<String, String>,
    onDismiss: () -> Unit,
    onSearch: (String) -> Unit,
    onSubmit: (SecurityFormValues) -> Unit,
    onMarketData: () -> Unit,
    onPicked: () -> Unit,
) {
    val defaultCurrency = LocalSession.current?.preferences?.defaultCurrency ?: "CHF"
    val initial = remember(key) { SecurityFormValues.of(security, defaultCurrency) }
    var name by rememberSaveable(key) { mutableStateOf(initial.name) }
    var kind by rememberSaveable(key) { mutableStateOf(initial.kind) }
    var isin by rememberSaveable(key) { mutableStateOf(initial.isin) }
    var symbol by rememberSaveable(key) { mutableStateOf(initial.symbol) }
    var currency by rememberSaveable(key) { mutableStateOf(initial.currency) }
    var query by rememberSaveable(key) { mutableStateOf("") }
    val kinds = securityKinds.map { Choice(it, kindLabel(it)) }
    FormSheet(
        title = stringResource(if (security == null) R.string.investments_add else R.string.investments_edit),
        onDismiss = onDismiss,
        onSubmit = { onSubmit(SecurityFormValues(name, kind, isin, symbol, currency)) },
        busy = busy,
        error = errors["form"] ?: errors["securityId"],
        submitLabel = stringResource(if (security == null) R.string.investments_add else R.string.save),
    ) {
        HintLine(stringResource(R.string.investments_form_hint))
        if (market.canLookup) {
            LookupSection(
                query = query,
                onQuery = { query = it },
                lookup = lookup,
                onSearch = { onSearch(query) },
                onPick = { match ->
                    val values = SecurityFormValues(name, kind, isin, symbol, currency).withMatch(match)
                    name = values.name
                    kind = values.kind
                    isin = values.isin
                    symbol = values.symbol
                    currency = values.currency
                    onPicked()
                },
            )
        } else if (market.enabled) {
            HintLine(stringResource(R.string.investments_lookup_unavailable))
        } else {
            TextButton(onClick = onMarketData) { Text(stringResource(R.string.investments_lookup_turn_on)) }
        }
        FormTextField(
            stringResource(R.string.investments_name),
            name,
            { name = it },
            error = errors["name"],
            capitalization = KeyboardCapitalization.Words,
        )
        ChoiceField(stringResource(R.string.investments_type), kinds, kind, { kind = it }, error = errors["kind"])
        FormTextField(
            stringResource(R.string.investments_currency),
            currency,
            { currency = it.take(3).uppercase() },
            error = errors["currency"],
            hint = stringResource(R.string.investments_currency_hint),
            capitalization = KeyboardCapitalization.Characters,
        )
        FormTextField(
            stringResource(R.string.investments_isin),
            isin,
            { isin = it.take(12).uppercase() },
            error = errors["isin"],
            capitalization = KeyboardCapitalization.Characters,
        )
        FormTextField(
            stringResource(R.string.investments_symbol),
            symbol,
            { symbol = it.take(24).uppercase() },
            error = errors["symbol"],
            hint = stringResource(R.string.investments_symbol_hint),
            capitalization = KeyboardCapitalization.Characters,
        )
    }
}

@Composable
private fun LookupSection(
    query: String,
    onQuery: (String) -> Unit,
    lookup: LookupState,
    onSearch: () -> Unit,
    onPick: (SecurityMatch) -> Unit,
) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.Top) {
            FormTextField(
                stringResource(R.string.investments_lookup_label),
                query,
                { onQuery(it.take(100)) },
                modifier = Modifier.weight(1f),
                placeholder = stringResource(R.string.investments_lookup_placeholder),
            )
            Button(
                onClick = onSearch,
                enabled = canSearch(query) && lookup != LookupState.Searching,
                modifier = Modifier.padding(top = 8.dp).height(48.dp),
            ) {
                if (lookup == LookupState.Searching) {
                    CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
                } else {
                    Icon(Icons.Outlined.Search, contentDescription = stringResource(R.string.investments_lookup_search))
                }
            }
        }
        HintLine(stringResource(R.string.investments_lookup_privacy))
        when (lookup) {
            is LookupState.Failed ->
                Text(
                    lookup.message,
                    color = MaterialTheme.colorScheme.error,
                    style = MaterialTheme.typography.bodyMedium,
                )
            is LookupState.Results ->
                if (lookup.matches.isEmpty()) {
                    HintLine(stringResource(R.string.investments_lookup_none))
                } else {
                    lookup.matches.forEach { match ->
                        ListRow(
                            title = match.name,
                            subtitle = listOfNotNull(match.symbol, match.isin, match.currency).joinToString(" · "),
                            onClick = { onPick(match) },
                        )
                    }
                }
            else -> Unit
        }
    }
}
