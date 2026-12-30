package ch.orellbuehler.kept.widgets

import androidx.compose.runtime.Composable
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.glance.GlanceModifier
import androidx.glance.GlanceTheme
import androidx.glance.LocalContext
import androidx.glance.LocalSize
import androidx.glance.layout.Alignment
import androidx.glance.layout.Column
import androidx.glance.layout.Row
import androidx.glance.layout.Spacer
import androidx.glance.layout.fillMaxHeight
import androidx.glance.layout.fillMaxSize
import androidx.glance.layout.fillMaxWidth
import androidx.glance.layout.height
import androidx.glance.layout.padding
import androidx.glance.layout.width
import androidx.glance.text.Text
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.BudgetCurrencyReport
import ch.orellbuehler.kept.model.BudgetRow

/** What is left of this month's budgets; a wide widget adds the categories closest to their limit. */
class BudgetWidget : KeptWidget() {
    @Composable
    override fun Content(figures: WidgetFigures) {
        val budgets = figures.budgets?.takeIf { it.isCurrent(figures.today) }
        val budget = budgets?.budget
        WidgetCard(openScreen(TARGET_BUDGETS)) {
            when {
                budgets == null -> MissingHint(figures)
                budget == null -> WidgetHint(R.string.widget_no_budgets)
                isWide() -> {
                    val half = (LocalSize.current.width - PADDING * 2 - 16.dp) / 2
                    Row(GlanceModifier.fillMaxSize()) {
                        Total(figures, budget, budgets.loadedAt, half, GlanceModifier.width(half).fillMaxHeight())
                        Spacer(GlanceModifier.width(16.dp))
                        Column(GlanceModifier.defaultWeight()) {
                            budget.rows
                                .take(
                                    rowsThatFit(height = 32.dp, others = 0.dp),
                                ).forEach { CategoryRow(figures, it, budget.currency, half) }
                        }
                    }
                }
                else -> Total(figures, budget, budgets.loadedAt, LocalSize.current.width - PADDING * 2, GlanceModifier.fillMaxSize())
            }
        }
    }
}

class BudgetWidgetReceiver : KeptWidgetReceiver() {
    override val glanceAppWidget = BudgetWidget()
}

@Composable
private fun Total(
    figures: WidgetFigures,
    budget: BudgetCurrencyReport,
    loadedAt: Long,
    width: Dp,
    modifier: GlanceModifier,
) {
    val left = budget.totalBudget - budget.totalSpent
    val spent = figures.formats.money(budget.totalSpent, budget.currency, whole = true)
    val limit = figures.formats.money(budget.totalBudget, budget.currency, whole = true)
    Column(modifier) {
        WidgetTitle(R.string.widget_budget, R.drawable.ic_widget_budget)
        Spacer(GlanceModifier.height(4.dp))
        BigAmount(
            figures.formats.money(left, budget.currency, whole = true),
            width,
            color = if (left < 0) negative else GlanceTheme.colors.onSurface,
            largest = if (fits(text = 45.dp, others = 4.dp)) 22f else 16f,
        )
        Spacer(GlanceModifier.height(4.dp))
        if (fits(text = 37.dp, others = 14.dp)) WidgetBar(budget.totalSpent, budget.totalBudget, width)
        Spacer(GlanceModifier.height(4.dp))
        if (fits(text = 61.dp, others = 18.dp)) {
            val lines = if (fits(text = 77.dp, others = 18.dp)) 2 else 1
            Text(LocalContext.current.getString(R.string.widget_spent, spent, limit), style = muted(), maxLines = lines)
        }
        Spacer(GlanceModifier.defaultWeight())
        if (fits(text = 92.dp, others = 18.dp)) WidgetAge(figures, loadedAt)
    }
}

@Composable
private fun CategoryRow(
    figures: WidgetFigures,
    row: BudgetRow,
    currency: String,
    width: Dp,
) {
    Column(GlanceModifier.fillMaxWidth().padding(bottom = 6.dp)) {
        Row(GlanceModifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            Text(row.categoryName, style = strong(size = muted().fontSize!!), maxLines = 1, modifier = GlanceModifier.defaultWeight())
            Spacer(GlanceModifier.width(4.dp))
            Text(figures.formats.money(row.budget - row.spent, currency, whole = true), style = muted(), maxLines = 1)
        }
        Spacer(GlanceModifier.height(2.dp))
        WidgetBar(row.spent, row.budget, width)
    }
}
