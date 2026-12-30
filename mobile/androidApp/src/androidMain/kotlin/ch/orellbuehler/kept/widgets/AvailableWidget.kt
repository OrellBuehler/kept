package ch.orellbuehler.kept.widgets

import androidx.compose.runtime.Composable
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.glance.GlanceModifier
import androidx.glance.LocalSize
import androidx.glance.layout.Spacer
import androidx.glance.layout.height
import androidx.glance.text.Text
import ch.orellbuehler.kept.R

/** What can be spent now, per currency. */
class AvailableWidget : KeptWidget() {
    @Composable
    override fun Content(figures: WidgetFigures) {
        val overview = figures.overview
        WidgetCard(openScreen(TARGET_OVERVIEW)) {
            if (overview == null) {
                MissingHint(figures)
                return@WidgetCard
            }
            val main = overview.available.firstOrNull()
            if (main == null) {
                WidgetHint(R.string.widget_no_accounts)
                return@WidgetCard
            }
            WidgetTitle(R.string.widget_available_title, R.drawable.ic_widget_available)
            Spacer(GlanceModifier.height(4.dp))
            BigAmount(figures.formats.money(main.amount, main.currency, whole = true), LocalSize.current.width - PADDING * 2)
            val room = if (fits(text = 64.dp, others = 4.dp)) rowsThatFit(height = 19.dp, others = 64.dp) else 0
            val others = overview.available.drop(1).take(room)
            others.forEach {
                Text(figures.formats.money(it.amount, it.currency, whole = true), style = muted(14.sp), maxLines = 1)
            }
            Spacer(GlanceModifier.defaultWeight())
            if (fits(text = 60.dp + 19.dp * others.size, others = 4.dp)) WidgetAge(figures, overview.loadedAt)
        }
    }
}

class AvailableWidgetReceiver : KeptWidgetReceiver() {
    override val glanceAppWidget = AvailableWidget()
}
