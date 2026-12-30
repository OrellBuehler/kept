package ch.orellbuehler.kept.widgets

import android.content.Context
import androidx.compose.runtime.Composable
import androidx.compose.ui.unit.dp
import androidx.glance.GlanceModifier
import androidx.glance.LocalContext
import androidx.glance.LocalSize
import androidx.glance.action.clickable
import androidx.glance.layout.Alignment
import androidx.glance.layout.ColumnScope
import androidx.glance.layout.Row
import androidx.glance.layout.Spacer
import androidx.glance.layout.fillMaxWidth
import androidx.glance.layout.height
import androidx.glance.layout.padding
import androidx.glance.layout.width
import androidx.glance.text.Text
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.UpcomingBill

/** The bills that are due next: one on a small widget, a list on a wide one. */
class BillsWidget : KeptWidget() {
    @Composable
    override fun Content(figures: WidgetFigures) {
        val overview = figures.overview
        val wide = isWide()
        val first = overview?.bills?.firstOrNull()
        val target =
            when {
                overview == null -> openScreen(TARGET_OVERVIEW)
                first == null || wide -> openScreen(TARGET_BILLS)
                else -> openBill(first.id)
            }
        WidgetCard(target) {
            when {
                overview == null -> MissingHint(figures)
                wide -> BillList(figures, overview)
                else -> NextBill(figures, overview)
            }
        }
    }
}

class BillsWidgetReceiver : KeptWidgetReceiver() {
    override val glanceAppWidget = BillsWidget()
}

@Composable
private fun ColumnScope.NextBill(
    figures: WidgetFigures,
    overview: OverviewFigures,
) {
    val context = LocalContext.current
    val bill = overview.bills.firstOrNull()
    if (bill == null) {
        WidgetTitle(R.string.widget_bill_title, R.drawable.ic_widget_bills)
        NoBills(figures, overview, GlanceModifier.fillMaxWidth().defaultWeight())
        OverdueText(figures, overview)
    } else {
        // Where not everything fits, what is overdue takes the place of the title.
        val everything = fits(text = 94.dp, others = 4.dp)
        if (fits(text = 78.dp, others = 4.dp)) {
            if (everything || overview.overdueBy(figures.today) == 0) {
                WidgetTitle(R.string.widget_bill_title, R.drawable.ic_widget_bills)
            } else {
                OverdueText(figures, overview)
            }
            Spacer(GlanceModifier.height(4.dp))
        }
        Text(bill.name(context), style = strong(), maxLines = if (fits(text = 128.dp, others = 4.dp)) 2 else 1)
        BigAmount(bill.amount(context, figures), LocalSize.current.width - PADDING * 2, largest = 20f)
        if (fits(text = 62.dp, others = 0.dp)) DueText(bill, figures)
        Spacer(GlanceModifier.defaultWeight())
        if (everything) OverdueText(figures, overview)
    }
    if (fits(text = 109.dp, others = 4.dp)) WidgetAge(figures, overview.loadedAt)
}

@Composable
private fun ColumnScope.BillList(
    figures: WidgetFigures,
    overview: OverviewFigures,
) {
    Row(GlanceModifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        WidgetTitle(R.string.widget_bills, R.drawable.ic_widget_bills, GlanceModifier.defaultWeight())
        OverdueText(figures, overview)
    }
    if (overview.bills.isEmpty()) {
        NoBills(figures, overview, GlanceModifier.fillMaxWidth().defaultWeight())
    } else {
        Spacer(GlanceModifier.height(2.dp))
        overview.bills.take(rowsThatFit(height = 25.dp, others = 34.dp)).forEach { BillRow(it, figures) }
        Spacer(GlanceModifier.defaultWeight())
    }
    if (fits(text = 50.dp, others = 8.dp)) WidgetAge(figures, overview.loadedAt)
}

@Composable
private fun BillRow(
    bill: UpcomingBill,
    figures: WidgetFigures,
) {
    val context = LocalContext.current
    Row(
        GlanceModifier.fillMaxWidth().clickable(openBill(bill.id)).padding(vertical = 3.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(bill.name(context), style = strong(), maxLines = 1, modifier = GlanceModifier.defaultWeight())
        Spacer(GlanceModifier.width(8.dp))
        DueText(bill, figures)
        Spacer(GlanceModifier.width(8.dp))
        Text(bill.amount(context, figures), style = strong(), maxLines = 1)
    }
}

@Composable
private fun DueText(
    bill: UpcomingBill,
    figures: WidgetFigures,
) {
    val late = (bill.daysLeft(figures.today) ?: 0) < 0
    Text(dueText(LocalContext.current, bill, figures), style = if (late) muted().copy(color = negative) else muted(), maxLines = 1)
}

@Composable
private fun OverdueText(
    figures: WidgetFigures,
    overview: OverviewFigures,
) {
    val count = overview.overdueBy(figures.today)
    if (count == 0) return
    val text = LocalContext.current.resources.getQuantityString(R.plurals.widget_overdue, count, count)
    Text(text, style = strong(size = muted().fontSize!!, color = negative), maxLines = 1)
}

/** Nothing is due next. What is overdue stands above or below. */
@Composable
private fun NoBills(
    figures: WidgetFigures,
    overview: OverviewFigures,
    modifier: GlanceModifier,
) {
    WidgetHint(if (overview.overdueBy(figures.today) == 0) R.string.widget_no_bills else R.string.widget_no_more_bills, modifier)
}

private fun UpcomingBill.name(context: Context): String =
    creditorName ?: invoiceNumber ?: context.getString(R.string.reminder_bill_fallback)

private fun UpcomingBill.amount(
    context: Context,
    figures: WidgetFigures,
): String = remaining?.let { figures.formats.money(it, currency) } ?: context.getString(R.string.dashboard_no_amount)

/** "Overdue", "Today", "Tomorrow", "In 3 days", and the date from two weeks on. */
internal fun dueText(
    context: Context,
    bill: UpcomingBill,
    figures: WidgetFigures,
): String {
    val days = bill.daysLeft(figures.today)
    return when {
        days == null -> context.getString(R.string.widget_due_none)
        days < 0 -> context.getString(R.string.widget_due_overdue)
        days == 0 -> context.getString(R.string.widget_due_today)
        days == 1 -> context.getString(R.string.widget_due_tomorrow)
        days < 14 -> context.resources.getQuantityString(R.plurals.widget_due_in, days, days)
        else -> figures.formats.shortDate(bill.dueDate)
    }
}
