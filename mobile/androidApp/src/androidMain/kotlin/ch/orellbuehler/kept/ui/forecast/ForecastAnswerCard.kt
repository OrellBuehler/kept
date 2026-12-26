package ch.orellbuehler.kept.ui.forecast

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes
import ch.orellbuehler.kept.ui.theme.kept

/** The answer first: whether the money lasts, when it runs short, and what is not counted. */
@Composable
internal fun AnswerCard(
    answer: Answer,
    to: String,
    days: Int,
    nav: Navigator,
    onChoosePayer: (accountId: String) -> Unit,
) {
    val formats = LocalFormats.current
    val (icon, tint) =
        when (answer.tone) {
            AnswerTone.DANGER -> Icons.Outlined.WarningAmber to MaterialTheme.kept.negative
            AnswerTone.WARN -> Icons.Outlined.WarningAmber to MaterialTheme.kept.warning
            AnswerTone.OK -> Icons.Outlined.CheckCircle to MaterialTheme.kept.positive
            else -> Icons.Outlined.Info to MaterialTheme.colorScheme.onSurfaceVariant
        }
    SectionCard {
        Row {
            Icon(icon, contentDescription = null, tint = tint)
            Column(Modifier.weight(1f).padding(start = 12.dp)) {
                Text(headline(answer, days), style = MaterialTheme.typography.titleLarge)
                Spacer(Modifier.height(4.dp))
                Muted(stringResource(R.string.forecast_until, formats.date(to)))
                answer.risks.forEachIndexed { index, risk -> Muted(riskLine(risk, index == 0)) }
                if (answer.risks.isEmpty() && answer.tone != AnswerTone.INCOMPLETE) {
                    Muted(
                        stringResource(
                            if (answer.tone == AnswerTone.UNKNOWN) R.string.forecast_unknown_text else R.string.forecast_ok_text,
                        ),
                    )
                }
            }
        }
        NotCountedNotes(answer, nav, onChoosePayer)
    }
}

@Composable
private fun Muted(text: String) {
    Text(text, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
}

@Composable
private fun headline(
    answer: Answer,
    days: Int,
): String {
    val risk = answer.risks.firstOrNull()
    return when {
        risk != null -> risk.account.name + " " + riskPhrase(risk)
        answer.tone == AnswerTone.UNKNOWN -> stringResource(R.string.forecast_answer_no_balances)
        answer.tone == AnswerTone.INCOMPLETE ->
            stringResource(if (answer.hasLimit) R.string.forecast_answer_nothing_limit else R.string.forecast_answer_nothing)
        else -> stringResource(R.string.forecast_answer_covered, days)
    }
}

/** "goes below zero on 3 May", "is below your limit today". */
@Composable
private fun riskPhrase(risk: Risk): String {
    if (risk.today) {
        return stringResource(
            when {
                risk.negative && risk.already -> R.string.forecast_is_negative_today
                risk.negative -> R.string.forecast_goes_negative_today
                risk.already -> R.string.forecast_is_below_today
                else -> R.string.forecast_drops_below_today
            },
        )
    }
    return stringResource(
        if (risk.negative) R.string.forecast_goes_negative_on else R.string.forecast_drops_below_on,
        LocalFormats.current.date(risk.date),
    )
}

@Composable
private fun riskLine(
    risk: Risk,
    first: Boolean,
): String {
    val formats = LocalFormats.current
    val balance = formats.money(risk.balance, risk.account.currency)
    val amount =
        if (risk.negative) {
            balance
        } else {
            stringResource(
                R.string.forecast_with_limit,
                balance,
                formats.money(risk.account.warning?.limit ?: 0, risk.account.currency),
            )
        }
    val lead =
        if (first) stringResource(R.string.forecast_balance_that_day) else risk.account.name + " " + riskPhrase(risk)
    return stringResource(R.string.forecast_labelled, lead, amount)
}

@Composable
private fun NotCountedNotes(
    answer: Answer,
    nav: Navigator,
    onChoosePayer: (accountId: String) -> Unit,
) {
    val formats = LocalFormats.current
    answer.uncounted.forEach { row ->
        val bills = if (row.bills > 0) pluralStringResource(R.plurals.forecast_count_bills, row.bills, row.bills) else null
        val planned =
            if (row.planned > 0) pluralStringResource(R.plurals.forecast_count_planned, row.planned, row.planned) else null
        val what = listOfNotNull(bills, planned).joinToString(stringResource(R.string.forecast_and))
        val sums =
            listOfNotNull(
                if (row.outflow != 0L) formats.money(row.outflow, row.currency) else null,
                if (row.outflow == 0L || row.inflow != 0L) formats.signedMoney(row.inflow, row.currency) else null,
            ).joinToString()
        val why =
            if (row.payers.isEmpty()) {
                stringResource(R.string.forecast_no_currency_account, row.currency)
            } else {
                stringResource(R.string.forecast_no_account_chosen)
            }
        Note(
            pluralStringResource(
                R.plurals.forecast_uncounted,
                row.bills + row.planned,
                what,
                sums,
                why,
            ),
        )
        when (row.payers.size) {
            0 -> Fix(R.string.forecast_add_account) { nav.open(Routes.ACCOUNTS) }
            1 -> Fix(R.string.forecast_choose_payer) { onChoosePayer(row.payers.first().accountId) }
            else -> PayerMenu(row, onChoosePayer)
        }
    }
    if (answer.suggested > 0) {
        Note(pluralStringResource(R.plurals.forecast_suggested_recurring, answer.suggested, answer.suggested))
        Fix(if (answer.suggested == 1) R.string.forecast_check_it else R.string.forecast_check_them) { nav.open(Routes.RECURRING) }
    }
    if (answer.unprojected > 0) {
        Note(pluralStringResource(R.plurals.forecast_unprojected, answer.unprojected, answer.unprojected))
        Fix(R.string.forecast_check_bills) { nav.open(Routes.BILLS) }
    }
    val unchecked = answer.withoutBalance
    if (unchecked.size == 1) {
        Note(stringResource(R.string.forecast_unchecked_one, unchecked.first().name))
        Fix(R.string.forecast_open_account) { nav.open(Routes.account(unchecked.first().accountId)) }
    } else if (unchecked.size > 1) {
        Note(stringResource(R.string.forecast_unchecked_many, unchecked.size))
        Fix(R.string.forecast_open_accounts) { nav.open(Routes.ACCOUNTS) }
    }
}

@Composable
private fun Note(text: String) {
    Text(text, modifier = Modifier.padding(top = 8.dp), style = MaterialTheme.typography.bodyMedium)
}

@Composable
private fun Fix(
    label: Int,
    onClick: () -> Unit,
) {
    TextButton(onClick = onClick, contentPadding = PaddingValues(0.dp)) { Text(stringResource(label)) }
}

@Composable
private fun PayerMenu(
    row: Uncounted,
    onChoosePayer: (accountId: String) -> Unit,
) {
    var open by remember { mutableStateOf(false) }
    Box {
        Fix(R.string.forecast_choose_payer) { open = true }
        DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
            row.payers.forEach { account ->
                DropdownMenuItem(
                    text = { Text(account.name) },
                    onClick = {
                        open = false
                        onChoosePayer(account.accountId)
                    },
                )
            }
        }
    }
}
