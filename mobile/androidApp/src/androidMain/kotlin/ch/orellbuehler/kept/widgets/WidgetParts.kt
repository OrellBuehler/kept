package ch.orellbuehler.kept.widgets

import android.content.Context
import android.content.Intent
import android.graphics.Paint
import android.graphics.Typeface
import android.os.Build
import android.util.TypedValue
import androidx.annotation.DrawableRes
import androidx.annotation.StringRes
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.glance.ColorFilter
import androidx.glance.GlanceId
import androidx.glance.GlanceModifier
import androidx.glance.GlanceTheme
import androidx.glance.Image
import androidx.glance.ImageProvider
import androidx.glance.LocalContext
import androidx.glance.LocalSize
import androidx.glance.action.Action
import androidx.glance.action.clickable
import androidx.glance.appwidget.GlanceAppWidget
import androidx.glance.appwidget.GlanceAppWidgetReceiver
import androidx.glance.appwidget.SizeMode
import androidx.glance.appwidget.action.actionStartActivity
import androidx.glance.appwidget.appWidgetBackground
import androidx.glance.appwidget.cornerRadius
import androidx.glance.appwidget.provideContent
import androidx.glance.background
import androidx.glance.color.ColorProvider
import androidx.glance.layout.Alignment
import androidx.glance.layout.Box
import androidx.glance.layout.Column
import androidx.glance.layout.ColumnScope
import androidx.glance.layout.ContentScale
import androidx.glance.layout.Row
import androidx.glance.layout.Spacer
import androidx.glance.layout.fillMaxSize
import androidx.glance.layout.height
import androidx.glance.layout.padding
import androidx.glance.layout.size
import androidx.glance.layout.width
import androidx.glance.material3.ColorProviders
import androidx.glance.text.FontWeight
import androidx.glance.text.Text
import androidx.glance.text.TextAlign
import androidx.glance.text.TextStyle
import androidx.glance.unit.ColorProvider
import ch.orellbuehler.kept.KeptApplication
import ch.orellbuehler.kept.MainActivity
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.reminders.ReminderScheduler
import ch.orellbuehler.kept.ui.components.asOf
import ch.orellbuehler.kept.ui.nav.Routes
import ch.orellbuehler.kept.ui.theme.DarkColors
import ch.orellbuehler.kept.ui.theme.DarkKept
import ch.orellbuehler.kept.ui.theme.LightColors
import ch.orellbuehler.kept.ui.theme.LightKept
import kotlinx.coroutines.flow.map
import java.time.LocalDate
import java.time.ZoneId

private val colors = ColorProviders(light = LightColors, dark = DarkColors)
internal val negative = ColorProvider(day = LightKept.negative, night = DarkKept.negative)
private val bar = ColorProvider(day = LightKept.charts[0], night = DarkKept.charts[0])
private val card = ColorProvider(day = Color.White, night = DarkColors.surfaceContainer)

private const val EXTRA_TARGET = "kept.widget"
internal const val TARGET_OVERVIEW = "overview"
internal const val TARGET_BILLS = "bills"
internal const val TARGET_BUDGETS = "budgets"

/** The screen a tap on a widget opens. The activity is exported, so it takes a name from its intent and never a path. */
fun widgetRoute(target: String?): String? =
    when (target) {
        TARGET_OVERVIEW -> "/"
        TARGET_BILLS -> Routes.BILLS
        TARGET_BUDGETS -> Routes.BUDGETS
        else -> null
    }

fun Intent.widgetTarget(): String? = getStringExtra(EXTRA_TARGET)

private fun openApp(context: Context) =
    Intent(context, MainActivity::class.java).setFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP)

@Composable
internal fun openScreen(target: String): Action = actionStartActivity(openApp(LocalContext.current).putExtra(EXTRA_TARGET, target))

@Composable
internal fun openBill(id: String): Action = actionStartActivity(openApp(LocalContext.current).putExtra(ReminderScheduler.EXTRA_BILL_ID, id))

/** A widget that is drawn from [WidgetFigures] and again whenever they change. */
abstract class KeptWidget : GlanceAppWidget() {
    override val sizeMode = SizeMode.Exact

    override suspend fun provideGlance(
        context: Context,
        id: GlanceId,
    ) {
        val sdk = (context.applicationContext as KeptApplication).sdk

        suspend fun read() = widgetFigures(sdk, System.currentTimeMillis(), LocalDate.now())
        val first = read()
        provideContent {
            val figures by remember { WidgetUpdates.changes.map { read() } }.collectAsState(first)
            GlanceTheme(colors) { Content(figures) }
        }
    }

    @Composable
    abstract fun Content(figures: WidgetFigures)
}

abstract class KeptWidgetReceiver : GlanceAppWidgetReceiver() {
    override fun onEnabled(context: Context) {
        super.onEnabled(context)
        WidgetUpdates.start(context)
    }

    override fun onDisabled(context: Context) {
        super.onDisabled(context)
        WidgetUpdates.stop(context)
    }
}

internal val PADDING = 14.dp

/** Whether there is room for the name of a bill, when it is due and its amount next to each other. */
@Composable
internal fun isWide(): Boolean = LocalSize.current.width >= 40.dp + 200.dp * textScale()

/** How much larger text is on this phone. Android 14 enlarges small text more than large text; this is in between. */
@Composable
private fun textScale(): Float {
    val metrics = LocalContext.current.resources.displayMetrics
    return TypedValue.applyDimension(TypedValue.COMPLEX_UNIT_SP, 14f, metrics) / metrics.density / 14f
}

@Composable
internal fun WidgetCard(
    onClick: Action,
    content: @Composable ColumnScope.() -> Unit,
) {
    val shape =
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            GlanceModifier.background(card).cornerRadius(android.R.dimen.system_app_widget_background_radius)
        } else {
            GlanceModifier.background(ImageProvider(R.drawable.widget_card))
        }
    Column(
        GlanceModifier
            .fillMaxSize()
            .appWidgetBackground()
            .then(shape)
            .clickable(onClick)
            .padding(PADDING),
        content = content,
    )
}

/** How many rows of [height] fit besides [others]; text grows with the font size of the phone. */
@Composable
internal fun rowsThatFit(
    height: Dp,
    others: Dp,
): Int = maxOf(1, ((textRoom() - others) / height).toInt())

/** Whether [text] of this height fits besides [others], which do not grow with the font size. */
@Composable
internal fun fits(
    text: Dp,
    others: Dp,
): Boolean = textRoom(others) >= text

@Composable
private fun textRoom(others: Dp = 0.dp): Dp = (LocalSize.current.height - PADDING * 2 - others) / textScale()

@Composable
internal fun muted(
    size: TextUnit = 12.sp,
    weight: FontWeight = FontWeight.Normal,
    align: TextAlign? = null,
) = TextStyle(color = GlanceTheme.colors.onSurfaceVariant, fontSize = size, fontWeight = weight, textAlign = align)

@Composable
internal fun strong(
    size: TextUnit = 14.sp,
    color: ColorProvider = GlanceTheme.colors.onSurface,
) = TextStyle(color = color, fontSize = size, fontWeight = FontWeight.Medium)

@Composable
internal fun WidgetTitle(
    @StringRes title: Int,
    @DrawableRes icon: Int,
    modifier: GlanceModifier = GlanceModifier,
) {
    Row(modifier, verticalAlignment = Alignment.CenterVertically) {
        Image(
            ImageProvider(icon),
            contentDescription = null,
            modifier = GlanceModifier.size(14.dp),
            colorFilter = ColorFilter.tint(GlanceTheme.colors.onSurfaceVariant),
        )
        Spacer(GlanceModifier.width(6.dp))
        Text(LocalContext.current.getString(title), style = muted(weight = FontWeight.Medium), maxLines = 1)
    }
}

/** The figure a widget is about: as large as fits into [width], because a widget cannot shrink its text by itself. */
@Composable
internal fun BigAmount(
    text: String,
    width: Dp,
    color: ColorProvider = GlanceTheme.colors.onSurface,
    largest: Float = 22f,
) {
    val fontScale = LocalContext.current.resources.configuration.fontScale
    val fitting = width.value / (widthOf(text) * fontScale)
    Text(
        text,
        style = TextStyle(color = color, fontSize = fitting.coerceIn(11f / fontScale, largest).sp, fontWeight = FontWeight.Bold),
        maxLines = 1,
    )
}

/** In font sizes, and a little more: the home screen may round differently. */
private fun widthOf(text: String): Float {
    val paint = Paint().apply { typeface = Typeface.DEFAULT_BOLD }
    return paint.measureText(text) / paint.textSize * 1.03f
}

/** "As of 14:05": how old the figures are. */
@Composable
internal fun WidgetAge(
    figures: WidgetFigures,
    loadedAt: Long,
) {
    val time = asOf(loadedAt, figures.now, ZoneId.systemDefault(), figures.formats.locale)
    Text(LocalContext.current.getString(R.string.widget_as_of, time), style = muted(11.sp), maxLines = 1)
}

/** Fills up with what is spent and turns red over the limit. Glance's own bar is purple before Android 12. */
@Composable
internal fun WidgetBar(
    spent: Long,
    budget: Long,
    width: Dp,
) {
    val filled = width * budgetFill(spent, budget)
    Box {
        Bar(width, GlanceTheme.colors.surfaceVariant)
        if (filled > 0.dp) Bar(filled, if (spent > budget) negative else bar)
    }
}

@Composable
private fun Bar(
    width: Dp,
    color: ColorProvider,
) {
    Image(
        ImageProvider(R.drawable.widget_bar),
        contentDescription = null,
        modifier = GlanceModifier.width(width).height(6.dp),
        contentScale = ContentScale.FillBounds,
        colorFilter = ColorFilter.tint(color),
    )
}

/** A sentence in place of figures. */
@Composable
internal fun WidgetHint(
    @StringRes text: Int,
    modifier: GlanceModifier = GlanceModifier.fillMaxSize(),
) {
    Box(modifier, contentAlignment = Alignment.Center) {
        Text(LocalContext.current.getString(text), style = muted(13.sp, align = TextAlign.Center))
    }
}

/** When there is nothing for this widget yet. */
@Composable
internal fun MissingHint(figures: WidgetFigures) = WidgetHint(if (figures.signedIn) R.string.widget_update else R.string.widget_sign_in)
