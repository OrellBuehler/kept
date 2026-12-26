package ch.orellbuehler.kept.ui.pillar3a

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.Pillar3aPage
import ch.orellbuehler.kept.model.Pillar3aPortfolio
import ch.orellbuehler.kept.model.Pillar3aYear
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.AmountTone
import ch.orellbuehler.kept.ui.components.FoldRow
import ch.orellbuehler.kept.ui.components.KeyValueRow
import ch.orellbuehler.kept.ui.components.LineChart
import ch.orellbuehler.kept.ui.components.ListRow
import ch.orellbuehler.kept.ui.components.ProgressBar
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes
import ch.orellbuehler.kept.ui.theme.kept

@Composable
internal fun Pillar3aHint(
    text: String,
    modifier: Modifier = Modifier,
    color: Color = MaterialTheme.colorScheme.onSurfaceVariant,
) {
    Text(text, modifier, style = MaterialTheme.typography.bodySmall, color = color)
}

@Composable
internal fun deductionLabel(deduction: String): String =
    stringResource(
        when (deduction) {
            "large" -> R.string.pillar3a_deduction_large
            "none" -> R.string.pillar3a_deduction_none
            else -> R.string.pillar3a_deduction_small
        },
    )

/** The answer for this year: what still fits, what is paid in, and the limit behind it. */
@Composable
internal fun ThisYearCard(
    row: Pillar3aYear,
    today: String,
    buyIn: List<Pillar3aYear>,
    onLimit: () -> Unit,
) {
    val formats = LocalFormats.current

    fun francs(value: Long) = formats.money(value, PILLAR_3A_CURRENCY)

    val none = row.deduction == "none"
    SectionCard(contentPadding = false) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            val headline =
                when {
                    none -> stringResource(R.string.pillar3a_no_deduction_in, row.year)
                    row.overLimit > 0 -> stringResource(R.string.pillar3a_too_much, francs(row.overLimit))
                    row.gap > 0 -> francs(row.gap)
                    else -> stringResource(R.string.pillar3a_paid_in_full, row.year)
                }
            if (!none && row.overLimit <= 0 && row.gap > 0) Pillar3aHint(stringResource(R.string.pillar3a_can_still_pay, row.year))
            Text(
                headline,
                style = MaterialTheme.typography.headlineMedium,
                fontWeight = FontWeight.SemiBold,
                color = if (!none && row.overLimit > 0) MaterialTheme.colorScheme.error else Color.Unspecified,
                modifier = Modifier.semantics { heading() },
            )
            if (!none && row.overLimit > 0) Pillar3aHint(stringResource(R.string.pillar3a_over_limit_text, row.year))
            if (!none && row.overLimit <= 0 && row.gap > 0) {
                Pillar3aHint(stringResource(R.string.pillar3a_until, formats.date("${row.year}-12-31")))
            }
            if (!none) {
                ProgressBar(
                    limitFraction(row),
                    color = if (row.overLimit > 0) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.primary,
                )
            }
            val paid =
                if (none) {
                    stringResource(R.string.pillar3a_paid_in, francs(row.ordinary))
                } else {
                    stringResource(R.string.pillar3a_paid_in_of, francs(row.ordinary), francs(row.limit))
                }
            val extra = if (row.buyIn > 0) stringResource(R.string.pillar3a_plus_buy_in, francs(row.buyIn)) else ""
            Text(paid + extra, style = MaterialTheme.typography.bodyMedium)
            if (isLate(row, today)) Pillar3aHint(stringResource(R.string.pillar3a_late), color = MaterialTheme.kept.warning)
            if (row.limitUnconfirmed) Pillar3aHint(limitHint(row))
            buyIn.forEach {
                Text(
                    stringResource(R.string.pillar3a_buy_in_possible, it.year, francs(it.gap)),
                    style = MaterialTheme.typography.bodyMedium,
                )
            }
        }
        RowDivider()
        ListRow(title = deductionLabel(row.deduction), onClick = onLimit, showChevron = true)
    }
}

@Composable
private fun limitHint(row: Pillar3aYear): String =
    stringResource(
        if (row.deduction == "large" && row.earnedIncome == null) {
            R.string.pillar3a_limit_hint_income
        } else {
            R.string.pillar3a_limit_hint_estimate
        },
    )

/** What it is all worth, and the portfolios in short; a portfolio opens to its figures. */
@Composable
internal fun ValueCard(
    page: Pillar3aPage,
    nav: Navigator,
) {
    val formats = LocalFormats.current
    val portfolios = page.overview.portfolios
    if (portfolios.isEmpty()) {
        SectionCard(title = stringResource(R.string.pillar3a_no_portfolios_title)) {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Pillar3aHint(stringResource(R.string.pillar3a_no_portfolios_text))
                page.accounts.forEach { account ->
                    OutlinedButton(onClick = { nav.open(Routes.account(account.id)) }) {
                        Text(stringResource(R.string.pillar3a_open, account.name))
                    }
                }
            }
        }
        return
    }
    val totals = page.overview.totals
    val (open, closed) = portfolios.partition { it.closedOn == null }
    var closedOpen by rememberSaveable { mutableStateOf(false) }
    var expanded by rememberSaveable { mutableStateOf<String?>(null) }

    val row: @Composable (Pillar3aPortfolio, Boolean) -> Unit = { portfolio, showValue ->
        RowDivider()
        PortfolioRow(
            portfolio,
            showValue,
            open = expanded == portfolio.portfolioId,
            onToggle = { expanded = portfolio.portfolioId.takeIf { it != expanded } },
            onAccount = { nav.open(Routes.account(portfolio.accountId)) },
        )
    }
    SectionCard(contentPadding = false) {
        Column(Modifier.padding(16.dp)) {
            Pillar3aHint(stringResource(R.string.pillar3a_value))
            AmountText(totals.value, PILLAR_3A_CURRENCY, style = MaterialTheme.typography.headlineMedium)
            Pillar3aHint(
                stringResource(
                    R.string.pillar3a_paid_in_gain,
                    formats.money(totals.contributed, PILLAR_3A_CURRENCY),
                    formats.signedMoney(totals.gain, PILLAR_3A_CURRENCY),
                ),
            )
        }
        open.forEach { row(it, open.size > 1) }
        if (closed.isNotEmpty()) {
            RowDivider()
            FoldRow(
                pluralStringResource(R.plurals.pillar3a_closed_portfolios, closed.size, closed.size),
                closedOpen,
                { closedOpen = !closedOpen },
            )
            if (closedOpen) closed.forEach { row(it, true) }
        }
        RowDivider()
        Pillar3aHint(stringResource(R.string.pillar3a_locked_hint), Modifier.padding(16.dp))
    }
}

@Composable
private fun PortfolioRow(
    portfolio: Pillar3aPortfolio,
    showValue: Boolean,
    open: Boolean,
    onToggle: () -> Unit,
    onAccount: () -> Unit,
) {
    val formats = LocalFormats.current
    FoldRow(
        portfolio.name,
        open,
        onToggle,
        subtitle = portfolio.closedOn?.let { stringResource(R.string.pillar3a_closed_on, formats.date(it)) } ?: portfolio.strategy,
        trailing = {
            Column(horizontalAlignment = Alignment.End) {
                val value = portfolio.latestValue
                if (value == null) {
                    Pillar3aHint(stringResource(R.string.pillar3a_no_value))
                } else if (showValue) {
                    AmountText(value, PILLAR_3A_CURRENCY)
                }
                portfolio.returnBps?.let { Pillar3aHint(formats.signedPercent(it)) }
            }
        },
    )
    if (!open) return
    Column(Modifier.padding(horizontal = 16.dp).padding(bottom = 12.dp)) {
        KeyValueRow(stringResource(R.string.pillar3a_account), portfolio.accountName)
        portfolio.latestValue?.let { value ->
            val date = portfolio.latestValueDate
            KeyValueRow(
                if (date == null) {
                    stringResource(R.string.pillar3a_value)
                } else {
                    stringResource(R.string.pillar3a_value_on, formats.date(date))
                },
                formats.money(value, PILLAR_3A_CURRENCY),
            )
        }
        KeyValueRow(stringResource(R.string.pillar3a_paid_in_label), formats.money(portfolio.contributed, PILLAR_3A_CURRENCY))
        if (portfolio.reportedGain != null) {
            KeyValueRow(stringResource(R.string.pillar3a_reported_gain), formats.signedMoney(portfolio.reportedGain, PILLAR_3A_CURRENCY))
        } else if (portfolio.gain != null) {
            KeyValueRow(stringResource(R.string.pillar3a_gain), formats.signedMoney(portfolio.gain, PILLAR_3A_CURRENCY))
        }
        Pillar3aHint(stringResource(R.string.pillar3a_values_by_hand))
        TextButton(onClick = onAccount, contentPadding = PaddingValues(0.dp)) { Text(stringResource(R.string.pillar3a_open_account)) }
    }
}

/** The reported return of each portfolio: its latest figure, and its course when it was reported on two dates or more. */
@Composable
internal fun PerformanceCard(page: Pillar3aPage) {
    val formats = LocalFormats.current
    val rows = performanceRows(page.overview.portfolios, page.performance)
    if (rows.isEmpty()) return
    var open by rememberSaveable { mutableStateOf(false) }
    SectionCard(contentPadding = false) {
        FoldRow(stringResource(R.string.pillar3a_performance), open, { open = !open })
        if (!open) return@SectionCard
        Pillar3aHint(stringResource(R.string.pillar3a_performance_hint), Modifier.padding(horizontal = 16.dp))
        rows.forEachIndexed { index, row ->
            if (index > 0) RowDivider()
            Column(Modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    Column(Modifier.weight(1f)) {
                        Text(row.portfolio.name, style = MaterialTheme.typography.bodyLarge)
                        row.portfolio.strategy?.let { Pillar3aHint(it) }
                        Pillar3aHint(stringResource(R.string.pillar3a_as_of, formats.date(row.last.date)))
                    }
                    Column(horizontalAlignment = Alignment.End) {
                        Text(formats.signedPercent(row.last.gainBps), style = MaterialTheme.typography.titleMedium)
                        row.last.gain?.let {
                            AmountText(
                                it,
                                PILLAR_3A_CURRENCY,
                                tone = AmountTone.SIGNED,
                                showPlus = true,
                                style = MaterialTheme.typography.bodySmall,
                            )
                        }
                    }
                }
                if (row.points.size >= 2) LineChart(row.points.map { it.gainBps.toLong() }, height = 64.dp)
            }
        }
    }
}

/** Each earlier year in one line; opened, its figures and its limit. */
@Composable
internal fun PastYearsCard(
    years: List<Pillar3aYear>,
    onLimit: (Int) -> Unit,
) {
    if (years.isEmpty()) return
    var expanded by rememberSaveable { mutableStateOf<Int?>(null) }
    SectionCard(title = stringResource(R.string.pillar3a_earlier_years), contentPadding = false) {
        years.forEachIndexed { index, row ->
            if (index > 0) RowDivider()
            val open = expanded == row.year
            PastYearRow(row, open, onToggle = { expanded = row.year.takeIf { !open } }, onLimit = { onLimit(row.year) })
        }
    }
}

@Composable
private fun PastYearRow(
    row: Pillar3aYear,
    open: Boolean,
    onToggle: () -> Unit,
    onLimit: () -> Unit,
) {
    val formats = LocalFormats.current

    fun francs(value: Long) = formats.money(value, PILLAR_3A_CURRENCY)

    val status = yearStatus(row)
    FoldRow(
        row.year.toString(),
        open,
        onToggle,
        subtitle =
            when (status) {
                YearStatus.NO_DEDUCTION ->
                    if (row.ordinary > 0) {
                        stringResource(R.string.pillar3a_no_deduction_paid, francs(row.ordinary))
                    } else {
                        stringResource(R.string.pillar3a_deduction_none)
                    }
                YearStatus.OVER_LIMIT -> stringResource(R.string.pillar3a_over_limit)
                YearStatus.BOUGHT_IN -> stringResource(R.string.pillar3a_bought_in)
                YearStatus.GAP -> stringResource(R.string.pillar3a_not_paid_in, francs(row.gap))
                YearStatus.FULL -> stringResource(R.string.pillar3a_full)
            },
    )
    if (!open) return
    Column(Modifier.padding(horizontal = 16.dp).padding(bottom = 12.dp)) {
        KeyValueRow(
            stringResource(R.string.pillar3a_paid_in_label),
            if (status == YearStatus.NO_DEDUCTION) {
                francs(row.ordinary)
            } else {
                stringResource(R.string.pillar3a_of, francs(row.ordinary), francs(row.limit))
            },
        )
        if (row.buyIn > 0) KeyValueRow(stringResource(R.string.pillar3a_buy_in_made), francs(row.buyIn))
        if (status == YearStatus.OVER_LIMIT) KeyValueRow(stringResource(R.string.pillar3a_not_deductible), francs(row.overLimit))
        if (row.settingInherited) Pillar3aHint(stringResource(R.string.pillar3a_inherited))
        ListRow(title = deductionLabel(row.deduction), onClick = onLimit, showChevron = true)
    }
}
