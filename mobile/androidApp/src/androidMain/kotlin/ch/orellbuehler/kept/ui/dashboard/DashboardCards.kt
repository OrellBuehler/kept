package ch.orellbuehler.kept.ui.dashboard

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.FilterChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.Dashboard
import ch.orellbuehler.kept.model.DashboardAccount
import ch.orellbuehler.kept.model.DashboardBills
import ch.orellbuehler.kept.model.Liquidity
import ch.orellbuehler.kept.model.MonthTotal
import ch.orellbuehler.kept.model.Spending
import ch.orellbuehler.kept.model.SpendingCurrency
import ch.orellbuehler.kept.model.UpcomingBill
import ch.orellbuehler.kept.ui.accounts.FULL_SHARE_BPS
import ch.orellbuehler.kept.ui.accounts.accountTypeIcon
import ch.orellbuehler.kept.ui.accounts.formatShare
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.AmountTone
import ch.orellbuehler.kept.ui.components.IconBadge
import ch.orellbuehler.kept.ui.components.LineChart
import ch.orellbuehler.kept.ui.components.ListRow
import ch.orellbuehler.kept.ui.components.ProgressBar
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.components.parseColor
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes
import ch.orellbuehler.kept.ui.payments.monthCategoryRoute
import ch.orellbuehler.kept.ui.payments.monthUncategorizedRoute
import ch.orellbuehler.kept.ui.theme.kept

private val ranges =
    listOf(
        "3m" to R.string.dashboard_range_3m,
        "6m" to R.string.dashboard_range_6m,
        "12m" to R.string.dashboard_range_12m,
        "all" to R.string.dashboard_range_all,
    )

@Composable
internal fun NetWorthCard(
    dashboard: Dashboard,
    basis: ShareBasis,
    range: String,
    onRange: (String) -> Unit,
    nav: Navigator,
) {
    val netWorth = dashboard.netWorth
    val series = if (basis == ShareBasis.SHARE) netWorth.shareSeries ?: netWorth.series else netWorth.series
    var about by rememberSaveable { mutableStateOf<String?>(null) }
    SectionCard(title = stringResource(R.string.dashboard_net_worth), contentPadding = false) {
        if (netWorth.totals.isEmpty()) {
            Note(stringResource(R.string.dashboard_no_accounts))
            return@SectionCard
        }
        netWorth.totals.forEachIndexed { index, total ->
            if (index > 0) RowDivider()
            val value = if (basis == ShareBasis.SHARE) total.shareBalance else total.balance
            AmountText(
                value,
                total.currency,
                modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp),
                tone = AmountTone.NEGATIVE,
                style = MaterialTheme.typography.headlineMedium,
                fontWeight = FontWeight.SemiBold,
            )
            availableNow(dashboard, total.currency, value, basis)?.let { now ->
                ListRow(
                    title = stringResource(R.string.dashboard_available_now),
                    onClick = { about = total.currency },
                    showChevron = true,
                ) { AmountText(now, total.currency) }
            }
            dashboard.invested.firstOrNull { it.currency == total.currency }?.let { invested ->
                val worth = if (basis == ShareBasis.SHARE) invested.shareValue else invested.value
                val gain = if (basis == ShareBasis.SHARE) invested.shareGain else invested.gain
                ListRow(
                    title =
                        stringResource(
                            if (invested.estimated) R.string.dashboard_invested_estimated else R.string.dashboard_invested,
                        ),
                    onClick = { nav.open(Routes.INVESTMENTS) },
                    showChevron = true,
                ) {
                    AmountText(worth, total.currency)
                    gainBasisPoints(gain, worth)?.let {
                        Text(
                            LocalFormats.current.signedPercent(it),
                            style = MaterialTheme.typography.bodySmall,
                            color =
                                when {
                                    gain > 0 -> MaterialTheme.kept.positive
                                    gain < 0 -> MaterialTheme.kept.negative
                                    else -> MaterialTheme.colorScheme.onSurfaceVariant
                                },
                        )
                    }
                }
            }
            val points = series.firstOrNull { it.currency == total.currency }?.points.orEmpty()
            if (points.size >= 2) {
                LineChart(points.map { it.amount }, Modifier.padding(horizontal = 16.dp, vertical = 8.dp))
            } else {
                Note(stringResource(R.string.dashboard_no_history))
            }
        }
        Row(Modifier.padding(horizontal = 16.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            ranges.forEach { (value, label) ->
                FilterChip(selected = range == value, onClick = { onRange(value) }, label = { Text(stringResource(label), maxLines = 1) })
            }
        }
        Spacer(Modifier.height(8.dp))
    }
    dashboard.liquidity.firstOrNull { it.currency == about }?.let { liquidity ->
        AvailableDialog(liquidity, dashboard, basis, nav) { about = null }
    }
}

@Composable
private fun Note(text: String) {
    Text(
        text,
        modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
        style = MaterialTheme.typography.bodyMedium,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
}

/** What "Available now" means: what comes free after a notice period, and what is left out. */
@Composable
private fun AvailableDialog(
    liquidity: Liquidity,
    dashboard: Dashboard,
    basis: ShareBasis,
    nav: Navigator,
    onDismiss: () -> Unit,
) {
    val formats = LocalFormats.current
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.dashboard_available_now)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(stringResource(R.string.dashboard_available_text))
                if (liquidity.ladder.isNotEmpty()) {
                    Text(stringResource(R.string.dashboard_available_later), fontWeight = FontWeight.SemiBold)
                }
                liquidity.ladder.forEach { step ->
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Column(Modifier.weight(1f)) {
                            Text(stringResource(R.string.dashboard_notice_from, formats.date(step.availableFrom)))
                            Text(
                                pluralStringResource(
                                    R.plurals.dashboard_notice_months,
                                    step.months,
                                    step.months,
                                    step.accounts.joinToString { it.name },
                                ),
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                        AmountText(
                            if (basis == ShareBasis.SHARE) step.shareBalance else step.balance,
                            liquidity.currency,
                            tone = AmountTone.SIGNED,
                            showPlus = true,
                        )
                    }
                }
                val left = notCounted(dashboard)
                if (left.isNotEmpty()) {
                    val names =
                        left.map {
                            stringResource(
                                when (it) {
                                    NotCounted.SECURITIES -> R.string.dashboard_not_counted_securities
                                    NotCounted.PENSION -> R.string.dashboard_not_counted_pension
                                    NotCounted.INVESTMENT_CASH -> R.string.dashboard_not_counted_investment_cash
                                    NotCounted.ASSETS -> R.string.dashboard_not_counted_assets
                                },
                            )
                        }
                    Text(
                        stringResource(R.string.dashboard_not_counted, names.joinToString()),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    TextButton(onClick = {
                        onDismiss()
                        nav.open(Routes.SETTINGS_PREFERENCES)
                    }) { Text(stringResource(R.string.dashboard_change_preferences)) }
                }
            }
        },
        confirmButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.ok)) } },
    )
}

@Composable
internal fun MonthCard(
    dashboard: Dashboard,
    basis: ShareBasis,
    nav: Navigator,
) {
    val formats = LocalFormats.current
    val month = if (basis == ShareBasis.SHARE) dashboard.shareMonth ?: dashboard.month else dashboard.month
    val spending = if (basis == ShareBasis.TOTAL) dashboard.spendingTotal ?: dashboard.spending else dashboard.spending
    SectionCard(
        title = stringResource(R.string.dashboard_this_month),
        subtitle = formats.month(month.month),
        trailing = { TextButton(onClick = { nav.open(Routes.BUDGETS) }) { Text(stringResource(R.string.dashboard_budgets)) } },
    ) {
        if (month.totals.isEmpty()) {
            Text(stringResource(R.string.dashboard_no_transactions), color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        month.totals.forEachIndexed { index, total ->
            if (index > 0) Spacer(Modifier.height(12.dp))
            val previous =
                month.previousTotals.firstOrNull { it.currency == total.currency }?.takeIf { it.income != 0L || it.expenses != 0L }
            MonthFigures(total, previous, formats.month(month.previousMonth), month.totals.size > 1)
        }
        SpendingList(spending, nav)
    }
}

@Composable
private fun MonthFigures(
    total: MonthTotal,
    previous: MonthTotal?,
    previousName: String,
    named: Boolean,
) {
    Figure(
        if (named) stringResource(R.string.dashboard_net_currency, total.currency) else stringResource(R.string.dashboard_net),
        total.net,
        total.currency,
        previous?.let { R.string.dashboard_previous_so_far to it.net },
        previousName,
        AmountTone.SIGNED,
        large = true,
    )
    Figure(
        stringResource(R.string.dashboard_income),
        total.income,
        total.currency,
        previous?.takeIf { it.income != total.income }?.let { R.string.dashboard_previous to it.income },
        previousName,
    )
    Figure(
        stringResource(R.string.dashboard_expenses),
        -total.expenses,
        total.currency,
        previous?.takeIf { it.expenses != total.expenses }?.let { R.string.dashboard_previous to -it.expenses },
        previousName,
        AmountTone.NEGATIVE,
    )
}

/** A label and its amount, with last month's figure underneath when there is one to compare. */
@Composable
private fun Figure(
    label: String,
    minor: Long,
    currency: String,
    before: Pair<Int, Long>?,
    previousName: String,
    tone: AmountTone = AmountTone.PLAIN,
    large: Boolean = false,
) {
    Row(Modifier.fillMaxWidth().padding(vertical = 2.dp), verticalAlignment = Alignment.CenterVertically) {
        Text(label, Modifier.weight(1f), color = MaterialTheme.colorScheme.onSurfaceVariant)
        AmountText(
            minor,
            currency,
            tone = tone,
            showPlus = tone == AmountTone.SIGNED,
            style = if (large) MaterialTheme.typography.headlineSmall else MaterialTheme.typography.bodyLarge,
        )
    }
    if (before != null) {
        Text(
            stringResource(before.first, previousName, LocalFormats.current.money(before.second, currency)),
            modifier = Modifier.fillMaxWidth(),
            textAlign = androidx.compose.ui.text.style.TextAlign.End,
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

@Composable
private fun SpendingList(
    spending: Spending,
    nav: Navigator,
) {
    if (spending.currencies.isEmpty() && spending.uncategorizedCount == 0) return
    var all by rememberSaveable { mutableStateOf(false) }
    Spacer(Modifier.height(12.dp))
    RowDivider()
    Spacer(Modifier.height(12.dp))
    Text(stringResource(R.string.dashboard_spending), style = MaterialTheme.typography.titleSmall)
    spending.currencies.forEach { currency ->
        if (spending.currencies.size > 1) {
            Text(currency.currency, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        CategoryRows(currency, spending.month, all, nav)
    }
    if (spending.currencies.isEmpty()) {
        Text(stringResource(R.string.dashboard_no_categories), color = MaterialTheme.colorScheme.onSurfaceVariant)
        TextButton(onClick = { nav.open(Routes.SETTINGS_CATEGORIES) }) { Text(stringResource(R.string.dashboard_set_up_categories)) }
    }
    if (spending.currencies.any { it.items.size > TOP_CATEGORIES }) {
        TextButton(onClick = { all = !all }) {
            Text(stringResource(if (all) R.string.dashboard_show_fewer else R.string.dashboard_show_all_categories))
        }
    }
    val uncategorized = monthUncategorizedRoute(spending.month)
    if (spending.uncategorizedCount > 0 && uncategorized != null) {
        TextButton(onClick = { nav.open(uncategorized) }) {
            Text(
                pluralStringResource(
                    R.plurals.dashboard_uncategorized_payments,
                    spending.uncategorizedCount,
                    spending.uncategorizedCount,
                ),
            )
        }
    }
}

@Composable
private fun CategoryRows(
    currency: SpendingCurrency,
    month: String,
    all: Boolean,
    nav: Navigator,
) {
    val charts = MaterialTheme.kept.charts
    val items = if (all) currency.items else currency.items.take(TOP_CATEGORIES)
    items.forEachIndexed { index, item ->
        val color = parseColor(item.color, charts[index % charts.size])
        val link = monthCategoryRoute(item.categoryId, currency.currency, month)
        Column(
            Modifier
                .fillMaxWidth()
                .then(if (link != null) Modifier.clickable { nav.open(link) } else Modifier)
                .padding(vertical = 6.dp),
        ) {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.size(10.dp).clip(CircleShape).background(color))
                Text(
                    item.name.ifBlank { stringResource(R.string.dashboard_uncategorized) },
                    modifier = Modifier.weight(1f).padding(horizontal = 8.dp),
                    style = MaterialTheme.typography.bodyMedium,
                    maxLines = 1,
                )
                AmountText(item.spent, currency.currency, style = MaterialTheme.typography.bodyMedium)
            }
            ProgressBar(barFraction(item.spent, currency.total), Modifier.padding(top = 6.dp), color = color)
        }
    }
}

/** The next bills and the refunds still expected; nothing when there are neither. */
@Composable
internal fun BillsCard(
    bills: DashboardBills,
    nav: Navigator,
) {
    val refund = bills.awaitingRefund
    if (bills.upcoming.isEmpty() && refund.count == 0) return
    SectionCard(
        title = stringResource(if (bills.upcoming.isEmpty()) R.string.nav_bills else R.string.dashboard_bills_upcoming),
        trailing = { TextButton(onClick = { nav.open(Routes.BILLS) }) { Text(stringResource(R.string.dashboard_all_bills)) } },
        contentPadding = false,
    ) {
        bills.upcoming.forEachIndexed { index, bill ->
            if (index > 0) RowDivider()
            BillRow(bill, nav)
        }
        if (refund.count > 0) {
            if (bills.upcoming.isNotEmpty()) RowDivider()
            ListRow(
                title = pluralStringResource(R.plurals.dashboard_bills_refund, refund.count, refund.count),
                onClick = { nav.open(Routes.BILLS) },
            ) { refund.totals.forEach { AmountText(it.amount, it.currency) } }
        }
    }
}

@Composable
private fun BillRow(
    bill: UpcomingBill,
    nav: Navigator,
) {
    val formats = LocalFormats.current
    val due =
        when (val due = due(bill)) {
            Due.Unknown -> stringResource(R.string.dashboard_no_due_date)
            Due.Today -> stringResource(R.string.dashboard_due_today)
            Due.Tomorrow -> stringResource(R.string.dashboard_due_tomorrow)
            is Due.In -> stringResource(R.string.dashboard_due_in, due.days, formats.date(due.date))
        }
    ListRow(
        title = bill.creditorName ?: bill.invoiceNumber ?: stringResource(R.string.dashboard_bill_unnamed),
        subtitle = due,
        onClick = { nav.open(Routes.bill(bill.id)) },
    ) {
        val amount = bill.remaining ?: bill.amount
        if (amount != null) AmountText(amount, bill.currency) else Text(stringResource(R.string.dashboard_no_amount))
    }
}

@Composable
internal fun AccountsCard(
    accounts: List<DashboardAccount>,
    basis: ShareBasis,
    nav: Navigator,
) {
    if (accounts.isEmpty()) return
    SectionCard(
        title = stringResource(R.string.nav_accounts),
        trailing = { TextButton(onClick = { nav.open(Routes.ACCOUNTS) }) { Text(stringResource(R.string.dashboard_all_accounts)) } },
        contentPadding = false,
    ) {
        sortedAccounts(accounts).forEachIndexed { index, account ->
            if (index > 0) RowDivider()
            val shared =
                if (account.shareBps < FULL_SHARE_BPS) {
                    stringResource(R.string.dashboard_shared, formatShare(account.shareBps))
                } else {
                    null
                }
            ListRow(
                title = account.name,
                subtitle = listOfNotNull(account.institution?.name, shared).joinToString(" · "),
                leading = {
                    IconBadge(
                        accountTypeIcon(account.type),
                        tint = parseColor(account.institution?.color, MaterialTheme.colorScheme.primary),
                    )
                },
                onClick = { nav.open(Routes.account(account.id)) },
            ) {
                if (account.noData && account.balance == 0L) {
                    Text(stringResource(R.string.dashboard_no_data), color = MaterialTheme.colorScheme.onSurfaceVariant)
                } else {
                    AmountText(
                        if (basis == ShareBasis.SHARE) account.shareBalance else account.balance,
                        account.currency,
                        tone = AmountTone.NEGATIVE,
                    )
                }
            }
        }
    }
}
