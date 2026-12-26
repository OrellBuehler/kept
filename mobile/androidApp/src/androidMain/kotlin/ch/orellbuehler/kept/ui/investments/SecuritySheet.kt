package ch.orellbuehler.kept.ui.investments

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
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
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.InvestmentGroup
import ch.orellbuehler.kept.model.InvestmentPosition
import ch.orellbuehler.kept.model.PriceHistory
import ch.orellbuehler.kept.model.SecurityItem
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.common.LocalSession
import ch.orellbuehler.kept.ui.components.AmountField
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.ConfirmDialog
import ch.orellbuehler.kept.ui.components.DateField
import ch.orellbuehler.kept.ui.components.ListRow
import ch.orellbuehler.kept.ui.components.Pill

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun SecuritySheet(
    securityId: String,
    history: PriceHistory?,
    holding: InvestmentGroup?,
    busy: Boolean,
    errors: Map<String, String>,
    priceSaved: Int,
    onDismiss: () -> Unit,
    onSetPrice: (String, String, String) -> Unit,
    onShowAll: () -> Unit,
    onDeletePrice: (String) -> Unit,
    onEdit: () -> Unit,
    onDelete: (SecurityItem) -> Unit,
    onAccount: (String) -> Unit,
) {
    val formats = LocalFormats.current
    val today =
        LocalSession.current?.today?.takeIf { it.isNotBlank() } ?: java.time.LocalDate
            .now()
            .toString()
    var date by rememberSaveable(securityId) { mutableStateOf(today) }
    var price by rememberSaveable(securityId) { mutableStateOf("") }
    var deleting by remember { mutableStateOf<ch.orellbuehler.kept.model.PricePoint?>(null) }
    LaunchedEffect(priceSaved) { if (priceSaved > 0) price = "" }
    ModalBottomSheet(onDismissRequest = onDismiss, sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)) {
        if (history == null) {
            Box(Modifier.fillMaxWidth().padding(32.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
            return@ModalBottomSheet
        }
        androidx.compose.foundation.lazy.LazyColumn(
            modifier = Modifier.fillMaxWidth(),
            contentPadding =
                androidx.compose.foundation.layout
                    .PaddingValues(start = 20.dp, end = 20.dp, bottom = 32.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            item { SecurityHeader(history.security, holding, onEdit, onDelete) }
            holding?.positions?.let { positions ->
                items(positions.size) { PositionRow(positions[it], onAccount) }
            }
            item {
                Text(
                    stringResource(R.string.investments_history_title, history.security.currency),
                    style = MaterialTheme.typography.titleMedium,
                )
                HintLine(stringResource(R.string.investments_history_hint))
            }
            item {
                Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    DateField(stringResource(R.string.investments_price_date), date, { date = it }, error = errors["date"])
                    AmountField(
                        stringResource(R.string.investments_price_label, history.security.currency),
                        price,
                        { price = it },
                        error = errors["price"],
                    )
                    val formError = errors["form"] ?: errors["securityId"]
                    if (formError != null) Text(formError, color = MaterialTheme.colorScheme.error)
                    Button(onClick = { onSetPrice(history.security.id, date, price) }, enabled = !busy) {
                        Text(stringResource(R.string.investments_set_price))
                    }
                }
            }
            if (history.prices.isEmpty()) {
                item {
                    Text(stringResource(R.string.investments_no_prices_title), style = MaterialTheme.typography.titleSmall)
                    HintLine(
                        stringResource(
                            if (history.security.symbol !=
                                null
                            ) {
                                R.string.investments_no_prices_text_symbol
                            } else {
                                R.string.investments_no_prices_text
                            },
                        ),
                    )
                }
            } else {
                items(history.prices.size) { index ->
                    val point = history.prices[index]
                    ListRow(
                        title = formatFixed(point.price, formats.locale, 2) + " " + history.security.currency,
                        subtitle = formats.date(point.date),
                        trailing = {
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                Pill(sourceLabel(point.source))
                                if (point.source == "manual") {
                                    IconButton(onClick = { deleting = point }) {
                                        Icon(
                                            Icons.Outlined.Delete,
                                            contentDescription =
                                                stringResource(
                                                    R.string.investments_delete_price,
                                                    formats.date(point.date),
                                                ),
                                        )
                                    }
                                }
                            }
                        },
                    )
                }
                if (history.total > history.prices.size) {
                    item {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(
                                stringResource(R.string.investments_showing, history.prices.size, history.total),
                                Modifier.weight(1f),
                                style = MaterialTheme.typography.bodySmall,
                            )
                            TextButton(onClick = onShowAll) { Text(stringResource(R.string.investments_show_all)) }
                        }
                    }
                }
            }
        }
    }
    deleting?.let { point ->
        ConfirmDialog(
            title = stringResource(R.string.investments_delete_price_title),
            text = stringResource(R.string.investments_delete_price_text, formats.date(point.date)),
            confirmLabel = stringResource(R.string.delete),
            onConfirm = { onDeletePrice(point.id) },
            onDismiss = { deleting = null },
        )
    }
}

/** What the security is, where its price comes from, and editing it. */
@Composable
private fun SecurityHeader(
    security: SecurityItem,
    holding: InvestmentGroup?,
    onEdit: () -> Unit,
    onDelete: (SecurityItem) -> Unit,
) {
    val formats = LocalFormats.current
    Column {
        Text(security.name, style = MaterialTheme.typography.titleLarge)
        HintLine(kindLabel(security.kind) + " · " + security.currency)
        security.isin?.let { HintLine(it) }
        security.symbol?.let { HintLine(it) }
        if (holding != null) {
            HintLine(stringResource(R.string.investments_price_meta, formats.date(holding.priceDate), sourceLabel(holding.priceSource)))
        }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedButton(onClick = onEdit) { Text(stringResource(R.string.edit)) }
            // A security with trades cannot be deleted.
            if (holding == null) {
                TextButton(onClick = { onDelete(security) }) {
                    Text(stringResource(R.string.delete), color = MaterialTheme.colorScheme.error)
                }
            }
        }
    }
}

/** What one account holds of it; opens the account and its trades. */
@Composable
private fun PositionRow(
    position: InvestmentPosition,
    onAccount: (String) -> Unit,
) {
    val formats = LocalFormats.current
    ListRow(
        title = stringResource(R.string.investments_trades_in, position.accountName),
        subtitle = listOfNotNull(position.institutionName, formatFixed(position.quantity, formats.locale)).joinToString(" · "),
        onClick = { onAccount(position.accountId) },
        trailing = {
            AmountText(position.value, position.accountCurrency, style = MaterialTheme.typography.bodyMedium)
            GainText(position.gain, position.accountCurrency, position.estimated)
        },
    )
}
