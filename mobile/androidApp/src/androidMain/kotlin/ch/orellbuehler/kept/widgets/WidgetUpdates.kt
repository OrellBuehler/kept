package ch.orellbuehler.kept.widgets

import android.appwidget.AppWidgetManager
import android.content.ComponentName
import android.content.Context
import androidx.glance.appwidget.updateAll
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import ch.orellbuehler.kept.KeptApplication
import ch.orellbuehler.kept.KeptErrorKind
import ch.orellbuehler.kept.KeptException
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.SessionState
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.update
import java.time.Duration
import java.time.LocalDate
import java.time.ZonedDateTime
import java.util.concurrent.TimeUnit

/**
 * Keeps the widgets up to date without a push service: they are drawn again when the user leaves the app and at
 * midnight, and their pages are loaded every few hours, or right away when the user saved something.
 */
object WidgetUpdates {
    private const val PERIODIC = "kept-widgets"
    private const val NOW = "kept-widgets-now"
    private const val MIDNIGHT = "kept-widgets-midnight"
    private const val REFRESH_HOURS = 6L
    private const val MAX_AGE_MILLIS = 60 * 60 * 1000L

    private val receivers = listOf(BillsWidgetReceiver::class.java, BudgetWidgetReceiver::class.java, AvailableWidgetReceiver::class.java)
    private val widgets = listOf(BillsWidget(), BudgetWidget(), AvailableWidget())
    private val online = Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build()

    /** Goes up whenever the figures have to be read again. A widget that is being drawn does not start over on its own. */
    internal val changes = MutableStateFlow(0)

    /** The actions the figures on the widgets already contain. */
    private var savesShown = 0

    fun hasWidgets(context: Context): Boolean {
        val manager = AppWidgetManager.getInstance(context) ?: return false
        return receivers.any { manager.getAppWidgetIds(ComponentName(context, it)).isNotEmpty() }
    }

    suspend fun redraw(context: Context) {
        changes.update { it + 1 }
        widgets.forEach { it.updateAll(context) }
    }

    /** The first widget of a kind was put on the home screen. */
    internal fun start(context: Context) {
        WorkManager.getInstance(context).enqueueUniquePeriodicWork(
            PERIODIC,
            ExistingPeriodicWorkPolicy.KEEP,
            PeriodicWorkRequestBuilder<WidgetRefreshWorker>(REFRESH_HOURS, TimeUnit.HOURS).setConstraints(online).build(),
        )
        redrawAtMidnight(context, ExistingWorkPolicy.KEEP)
    }

    /** The last widget of a kind was taken off the home screen. */
    internal fun stop(context: Context) {
        if (hasWidgets(context)) return
        val work = WorkManager.getInstance(context)
        listOf(PERIODIC, NOW, MIDNIGHT).forEach(work::cancelUniqueWork)
    }

    /** "Tomorrow" is "Today" from then on, and a new month has new budgets. */
    internal fun redrawAtMidnight(
        context: Context,
        whenPlanned: ExistingWorkPolicy,
    ) {
        WorkManager.getInstance(context).enqueueUniqueWork(
            MIDNIGHT,
            whenPlanned,
            OneTimeWorkRequestBuilder<WidgetMidnightWorker>()
                .setInitialDelay(untilMidnight(ZonedDateTime.now()).toMillis(), TimeUnit.MILLISECONDS)
                .build(),
        )
    }

    /** The app was left or sent something: the widgets show what it loaded, and new figures when those are old or something was saved. */
    suspend fun update(
        context: Context,
        sdk: KeptSdk,
    ) {
        if (!hasWidgets(context)) return
        redraw(context)
        if (sdk.state.value !is SessionState.SignedIn) return
        if (sdk.saves == savesShown && !widgetFigures(sdk, System.currentTimeMillis(), LocalDate.now()).isOld(MAX_AGE_MILLIS)) return
        WorkManager.getInstance(context).enqueueUniqueWork(
            NOW,
            ExistingWorkPolicy.REPLACE,
            OneTimeWorkRequestBuilder<WidgetRefreshWorker>().setConstraints(online).build(),
        )
    }

    /** Loads the pages of the widgets; the SDK keeps the copies the widgets are drawn from. */
    internal suspend fun refresh(
        context: Context,
        sdk: KeptSdk,
    ) {
        val saves = sdk.saves
        try {
            sdk.page(OVERVIEW_PAGE, OVERVIEW_QUERY)
            sdk.page(BUDGETS_PAGE)
            savesShown = saves
        } finally {
            redraw(context)
        }
    }
}

/** A little after midnight, so that no clock says that it is still the day before. */
internal fun untilMidnight(now: ZonedDateTime): Duration =
    Duration.between(now, now.toLocalDate().plusDays(1).atStartOfDay(now.zone)).plusMinutes(1)

class WidgetRefreshWorker(
    context: Context,
    params: WorkerParameters,
) : CoroutineWorker(context, params) {
    override suspend fun doWork(): Result {
        val sdk = (applicationContext as KeptApplication).sdk
        if (sdk.state.value !is SessionState.SignedIn || !WidgetUpdates.hasWidgets(applicationContext)) return Result.success()
        return try {
            WidgetUpdates.refresh(applicationContext, sdk)
            Result.success()
        } catch (e: KeptException) {
            // The widgets say how old their figures are.
            if (e.kind == KeptErrorKind.NETWORK || e.kind == KeptErrorKind.SERVER) Result.retry() else Result.success()
        }
    }
}

class WidgetMidnightWorker(
    context: Context,
    params: WorkerParameters,
) : CoroutineWorker(context, params) {
    override suspend fun doWork(): Result {
        if (!WidgetUpdates.hasWidgets(applicationContext)) return Result.success()
        WidgetUpdates.redraw(applicationContext)
        WidgetUpdates.redrawAtMidnight(applicationContext, ExistingWorkPolicy.APPEND_OR_REPLACE)
        return Result.success()
    }
}
