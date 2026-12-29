package ch.orellbuehler.kept.ui.accounts

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.Upload
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.AccountDetailFillResult
import ch.orellbuehler.kept.model.AccountDetailPage
import ch.orellbuehler.kept.ui.common.LocalSession
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.AmountTone
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes
import ch.orellbuehler.kept.ui.payments.WaitingPayments

/** The account page, top to bottom; the payments come last because their list has no end. */
internal fun LazyListScope.accountSections(
    page: AccountDetailPage,
    query: TxQuery,
    vm: AccountViewModel,
    nav: Navigator,
    onDialog: (AccountDialog) -> Unit,
    onOpenTransaction: (String) -> Unit,
) {
    val account = page.account
    val plansPension = account.type == "pension" && account.currency == "CHF"
    item(key = "header") {
        AccountHeader(
            page,
            onPension = if (plansPension) ({ nav.open(Routes.PENSION) }) else null,
            onImport = { nav.open(Routes.IMPORT) },
            onAdd = { onDialog(AccountDialog.AddTransaction) },
        )
    }
    val suggestion = page.transfers.fillSuggestion
    if (suggestion != null && !account.fillFromTransfers && !account.archived) {
        item(key = "fill") { FillSuggestionBanner(suggestion.count, vm) }
    }
    item(key = "news") {
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            FillResultCard(vm)
            WaitingPayments(account.id, onMessage = vm::show)
        }
    }
    if (page.transfers.needsAmount.isNotEmpty()) {
        item(key = "needs-amount") { NeedsAmountCard(page.transfers.needsAmount, vm, nav) }
    }
    if (page.value != null && page.hasHoldings) {
        item(key = "holdings") { HoldingsCard(page, onDialog) }
    }
    if (page.showPortfolios) {
        item(key = "portfolios") { PortfoliosCard(page, vm, onDialog) }
    }
    if (balancesInline(page)) {
        item(key = "snapshots") { SnapshotsCard(page, onDialog) }
    }
    paymentSections(page, query, vm, nav, onDialog, onOpenTransaction)
}

@Composable
private fun AccountHeader(
    page: AccountDetailPage,
    onPension: (() -> Unit)?,
    onImport: () -> Unit,
    onAdd: () -> Unit,
) {
    val account = page.account
    val value = page.value
    val ibanMode = LocalSession.current?.preferences?.ibanDisplay ?: "full"
    val iban = account.iban?.let { displayIban(it, ibanMode) }
    val context = LocalContext.current
    val copied = stringResource(R.string.accounts_iban_copied)
    val topUpCopied = stringResource(R.string.accounts_top_up_iban_copied)
    SectionCard {
        val subtitle =
            listOfNotNull(
                account.institution?.name,
                if (account.type == "other") null else accountTypeName(account.type),
                if (account.archived) stringResource(R.string.accounts_archived) else null,
            ).joinToString(" · ")
        if (subtitle.isNotEmpty()) Muted(subtitle)
        AmountText(
            page.balance,
            account.currency,
            tone = AmountTone.NEGATIVE,
            style = MaterialTheme.typography.headlineLarge,
            fontWeight = FontWeight.SemiBold,
        )
        if (value != null) {
            Breakdown(stringResource(R.string.accounts_cash), value.cash, account.currency)
            if (page.hasHoldings) Breakdown(stringResource(R.string.accounts_holdings), value.holdings, account.currency)
            if (page.showPortfolios) Breakdown(stringResource(R.string.accounts_portfolios), value.portfolios, account.currency)
            if (page.hasHoldings && value.estimated) Muted(stringResource(R.string.accounts_estimated))
        }
        if (account.shareBps < FULL_SHARE_BPS) {
            Breakdown(
                stringResource(R.string.accounts_my_share_of, formatShare(account.shareBps)),
                shareOf(page.balance, account.shareBps),
                account.currency,
            )
            account.sharedWith?.takeIf { it.isNotBlank() }?.let { Muted(stringResource(R.string.accounts_shared_with, it)) }
        }
        noticeText(account)?.let { Muted(it) }
        val rawIban = account.iban
        if (iban != null && rawIban != null) {
            IbanRow(iban, stringResource(R.string.accounts_copy_iban)) { copyToClipboard(context, formatIban(rawIban), copied) }
        }
        account.depositIban?.takeIf { account.type != "pillar_3a" }?.let { topUpIban ->
            displayIban(topUpIban, ibanMode)?.let { shown ->
                IbanRow(
                    stringResource(R.string.accounts_top_up_via, shown),
                    stringResource(R.string.accounts_copy_top_up_iban),
                ) { copyToClipboard(context, formatIban(topUpIban), topUpCopied) }
            }
        }
        if (onPension != null) {
            TextButton(onClick = onPension, contentPadding = PaddingValues(0.dp)) {
                Text(stringResource(R.string.accounts_pension_plan))
            }
        }
        mainAction(page)?.let { action ->
            val import = action == MainAction.IMPORT
            Button(onClick = if (import) onImport else onAdd, modifier = Modifier.fillMaxWidth().padding(top = 8.dp)) {
                Icon(if (import) Icons.Outlined.Upload else Icons.Outlined.Add, contentDescription = null, Modifier.size(18.dp))
                Text(
                    stringResource(if (import) R.string.accounts_import_statement else R.string.accounts_add_transaction),
                    Modifier.padding(start = 8.dp),
                )
            }
        }
    }
}

@Composable
private fun Muted(text: String) {
    Text(text, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
}

@Composable
private fun IbanRow(
    text: String,
    copyLabel: String,
    onCopy: () -> Unit,
) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Text(
            text,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.weight(1f, fill = false),
        )
        IconButton(onClick = onCopy, modifier = Modifier.size(36.dp)) {
            Icon(Icons.Outlined.ContentCopy, contentDescription = copyLabel, modifier = Modifier.size(18.dp))
        }
    }
}

@Composable
private fun Breakdown(
    label: String,
    amount: Long,
    currency: String,
) {
    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        Text(label, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        AmountText(amount, currency, style = MaterialTheme.typography.bodySmall)
    }
}

@Composable
internal fun FillResultCard(vm: AccountViewModel) {
    val result by vm.fillResult.collectAsStateWithLifecycle()
    val shown = result ?: return
    SectionCard(
        title = stringResource(R.string.accounts_filled_title),
        onClick = vm::dismissFillResult,
    ) {
        val lines = fillSummary(shown)
        if (lines.isEmpty()) {
            Text(stringResource(R.string.accounts_filled_nothing), style = MaterialTheme.typography.bodyMedium)
        } else {
            lines.forEach { Text(it, style = MaterialTheme.typography.bodyMedium) }
        }
    }
}

/** The lines that say what filling from transfers did: linked, filled in, waiting for an amount. */
@Composable
private fun fillSummary(result: AccountDetailFillResult): List<String> =
    buildList {
        if (result.paired > 0) add(pluralStringResource(R.plurals.accounts_filled_linked, result.paired, result.paired))
        if (result.mirrored > 0) {
            add(pluralStringResource(R.plurals.accounts_filled_mirrored, result.mirrored, result.mirrored))
        }
        if (result.needsAmount > 0) {
            add(pluralStringResource(R.plurals.accounts_filled_needs_amount, result.needsAmount, result.needsAmount))
        }
    }
