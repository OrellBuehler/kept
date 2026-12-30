package ch.orellbuehler.kept.reminders

import android.Manifest
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.Operation
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import androidx.work.workDataOf
import ch.orellbuehler.kept.KeptApplication
import ch.orellbuehler.kept.KeptErrorKind
import ch.orellbuehler.kept.KeptException
import ch.orellbuehler.kept.MainActivity
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.ScheduledReminder
import ch.orellbuehler.kept.ui.common.Formats
import ch.orellbuehler.kept.ui.nav.Routes
import kotlinx.coroutines.flow.first
import java.util.Locale
import java.util.TimeZone
import java.util.concurrent.TimeUnit

/**
 * The screen a tap on a notice of [kind] opens, besides the bill a bill notice names. The activity is exported,
 * so it takes a kind from its intent and never a path.
 */
fun reminderRoute(kind: String?): String? =
    when (kind) {
        "budget" -> Routes.BUDGETS
        "stale-import" -> Routes.IMPORT
        "low-balance" -> Routes.FORECAST
        "pillar3a" -> Routes.PILLAR_3A
        "cancel-by" -> Routes.RECURRING
        else -> null
    }

/** The snoozes of bills that are not open any more, from the tags of the waiting jobs. */
internal fun isStaleSnooze(
    tags: Set<String>,
    openBillIds: List<String>,
): Boolean = openBillIds.none { snoozeTag(it) in tags }

internal fun snoozeTag(billId: String) = "snooze:$billId"

/**
 * Reminders without a push service: a periodic job asks the server what is due, shows what is
 * new, and schedules one delayed job per upcoming due date so those fire even when the server
 * cannot be reached at that moment.
 */
object ReminderScheduler {
    const val EXTRA_BILL_ID = "kept.billId"
    const val EXTRA_KIND = "kept.kind"
    private const val CHANNEL = "reminders"
    private const val PERIODIC = "kept-reminders"
    private const val NOW = "kept-reminders-now"
    private const val SCHEDULED_TAG = "kept-reminder-scheduled"
    private const val SNOOZED_TAG = "kept-reminder-snoozed"
    private const val SYNC_HOURS = 6L

    fun ensureChannel(context: Context) {
        val channel =
            NotificationChannel(CHANNEL, context.getString(R.string.reminders_channel), NotificationManager.IMPORTANCE_DEFAULT).apply {
                description = context.getString(R.string.reminders_channel_text)
            }
        context.getSystemService(NotificationManager::class.java).createNotificationChannel(channel)
    }

    fun canNotify(context: Context): Boolean =
        NotificationManagerCompat.from(context).areNotificationsEnabled() &&
            (
                Build.VERSION.SDK_INT < 33 ||
                    ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED
            )

    private val online = Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build()

    /** Starts or stops the background check to match the setting. */
    fun apply(
        context: Context,
        enabled: Boolean,
    ) {
        val work = WorkManager.getInstance(context)
        if (enabled) {
            work.enqueueUniquePeriodicWork(
                PERIODIC,
                ExistingPeriodicWorkPolicy.KEEP,
                PeriodicWorkRequestBuilder<ReminderSyncWorker>(SYNC_HOURS, TimeUnit.HOURS).setConstraints(online).build(),
            )
        } else {
            work.cancelUniqueWork(PERIODIC)
            work.cancelUniqueWork(NOW)
            work.cancelAllWorkByTag(SCHEDULED_TAG)
            work.cancelAllWorkByTag(SNOOZED_TAG)
            (context.applicationContext as KeptApplication).sdk.reminders.forgetPending(System.currentTimeMillis() / 1000)
        }
    }

    /** Checks once, soon: when the app comes to the front or the settings changed. */
    fun syncNow(context: Context) {
        val sdk = (context.applicationContext as KeptApplication).sdk
        if (!sdk.reminders.settings.enabled) return
        WorkManager.getInstance(context).enqueueUniqueWork(
            NOW,
            ExistingWorkPolicy.REPLACE,
            OneTimeWorkRequestBuilder<ReminderSyncWorker>().setConstraints(online).build(),
        )
    }

    private fun idTag(id: String) = "kept-reminder:$id"

    internal suspend fun schedule(
        context: Context,
        reminders: List<ScheduledReminder>,
        due: List<String>,
        nowEpochSeconds: Long,
    ) {
        val work = WorkManager.getInstance(context)
        // A reminder whose time has come may still wait for the system to run it: cancelling it would lose it.
        val keep = due.map(::idTag).toSet()
        work
            .getWorkInfosByTagFlow(SCHEDULED_TAG)
            .first()
            .filter { !it.state.isFinished && it.tags.none(keep::contains) }
            .forEach { work.cancelWorkById(it.id) }
        val formats = Formats(Locale.getDefault().toLanguageTag())
        reminders.forEach { reminder ->
            val bill = reminder.bill
            val who = bill.creditorName ?: bill.invoiceNumber ?: context.getString(R.string.reminder_bill_fallback)
            val label = bill.remaining?.let { "$who (${formats.money(it, bill.currency)})" } ?: who
            val today = reminder.daysBefore == 0

            fun body(label: String) =
                if (today) {
                    context.getString(R.string.reminder_due_today_body, label)
                } else {
                    context.getString(R.string.reminder_due_in_body, label, formats.date(bill.dueDate))
                }
            work.enqueue(
                OneTimeWorkRequestBuilder<ReminderNotifyWorker>()
                    .setInitialDelay((reminder.fireAtEpochSeconds - nowEpochSeconds).coerceAtLeast(0), TimeUnit.SECONDS)
                    .addTag(SCHEDULED_TAG)
                    .addTag(idTag(reminder.id))
                    .setInputData(
                        workDataOf(
                            KEY_ID to reminder.id,
                            KEY_TITLE to
                                context.getString(if (today) R.string.reminder_due_today_title else R.string.reminder_due_soon_title),
                            KEY_BODY to body(label),
                            // Shown instead when amounts were hidden after this was scheduled.
                            KEY_PLAIN_BODY to body(who),
                            KEY_BILL to bill.id,
                            KEY_NAME to (bill.creditorName ?: bill.invoiceNumber),
                            KEY_IBAN to bill.creditorIban,
                        ),
                    ).build(),
            )
        }
    }

    /** Shows the bill again at [fireAtEpochSeconds]; doing it again replaces it. */
    internal fun snooze(
        context: Context,
        billId: String,
        billName: String?,
        iban: String?,
        fireAtEpochSeconds: Long,
    ): Operation {
        val id = snoozeTag(billId)
        val who = billName ?: context.getString(R.string.reminder_bill_fallback_lower)
        val body = context.getString(R.string.reminder_snoozed_body, who)
        val delay = (fireAtEpochSeconds - System.currentTimeMillis() / 1000).coerceAtLeast(0)
        return WorkManager.getInstance(context).enqueueUniqueWork(
            id,
            ExistingWorkPolicy.REPLACE,
            OneTimeWorkRequestBuilder<ReminderNotifyWorker>()
                .setInitialDelay(delay, TimeUnit.SECONDS)
                .addTag(SNOOZED_TAG)
                .addTag(id)
                .setInputData(
                    workDataOf(
                        KEY_ID to id,
                        KEY_TITLE to context.getString(R.string.reminder_snoozed_title),
                        KEY_BODY to body,
                        KEY_PLAIN_BODY to body,
                        KEY_BILL to billId,
                        KEY_NAME to billName,
                        KEY_IBAN to iban,
                    ),
                ).build(),
        )
    }

    internal suspend fun dropSnoozes(
        context: Context,
        openBillIds: List<String>,
    ) {
        val work = WorkManager.getInstance(context)
        work
            .getWorkInfosByTagFlow(SNOOZED_TAG)
            .first()
            .filter { !it.state.isFinished && isStaleSnooze(it.tags, openBillIds) }
            .forEach { work.cancelWorkById(it.id) }
    }

    /** False when the system does not let the app show it. */
    internal fun post(
        context: Context,
        id: String,
        title: String,
        body: String,
        billId: String?,
        kind: String? = null,
        billName: String? = null,
        iban: String? = null,
    ): Boolean {
        if (!canNotify(context)) return false
        val intent =
            Intent(context, MainActivity::class.java).apply {
                flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
                if (billId != null) putExtra(EXTRA_BILL_ID, billId)
                if (kind != null) putExtra(EXTRA_KIND, kind)
            }
        val pending =
            PendingIntent.getActivity(context, id.hashCode(), intent, PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)
        val builder =
            NotificationCompat
                .Builder(context, CHANNEL)
                .setSmallIcon(R.drawable.ic_notification)
                .setColor(ContextCompat.getColor(context, R.color.notification))
                .setContentTitle(title)
                .setContentText(body)
                .setStyle(NotificationCompat.BigTextStyle().bigText(body))
                .setContentIntent(pending)
                .setAutoCancel(true)
        if (billId != null) {
            if (iban != null) {
                builder.addAction(
                    NotificationCompat.Action
                        .Builder(
                            0,
                            context.getString(R.string.reminder_copy_iban),
                            ReminderActionReceiver.copyIban(context, id, iban),
                        ).setAuthenticationRequired(true)
                        .build(),
                )
            }
            builder.addAction(
                0,
                context.getString(R.string.reminder_tomorrow),
                ReminderActionReceiver.tomorrow(context, id, billId, billName, iban),
            )
        }
        val notification = builder.build()
        return try {
            NotificationManagerCompat.from(context).notify(id.hashCode(), notification)
            true
        } catch (e: SecurityException) {
            // The permission was withdrawn between the check and the call: nothing to show.
            false
        }
    }

    internal const val KEY_ID = "id"
    internal const val KEY_TITLE = "title"
    internal const val KEY_BODY = "body"
    internal const val KEY_PLAIN_BODY = "plainBody"
    internal const val KEY_BILL = "bill"
    internal const val KEY_NAME = "name"
    internal const val KEY_IBAN = "iban"
}

/** Asks the server what is due, shows what was not shown before and schedules the due-date reminders. */
class ReminderSyncWorker(
    context: Context,
    params: WorkerParameters,
) : CoroutineWorker(context, params) {
    override suspend fun doWork(): Result {
        val sdk = (applicationContext as KeptApplication).sdk
        val now = System.currentTimeMillis() / 1000
        if (!ReminderScheduler.canNotify(applicationContext)) {
            sdk.reminders.forgetPending(now)
            return Result.success()
        }
        val plan =
            try {
                sdk.reminders.plan(now, TimeZone.getDefault().id)
            } catch (e: KeptException) {
                return if (e.kind == KeptErrorKind.NETWORK || e.kind == KeptErrorKind.SERVER) Result.retry() else Result.success()
            }
        plan.openBillIds?.let { ReminderScheduler.dropSnoozes(applicationContext, it) }
        plan.now.forEach {
            ReminderScheduler.post(applicationContext, it.key, it.title, it.body, it.billId, it.kind, it.billName, it.creditorIban)
        }
        sdk.reminders.markShown(plan.now.map { it.key })
        ReminderScheduler.schedule(applicationContext, plan.scheduled, plan.due, now)
        return Result.success()
    }
}

/** Shows one scheduled reminder when its time has come. */
class ReminderNotifyWorker(
    context: Context,
    params: WorkerParameters,
) : CoroutineWorker(context, params) {
    override suspend fun doWork(): Result {
        val id = inputData.getString(ReminderScheduler.KEY_ID) ?: return Result.success()
        val sdk = (applicationContext as KeptApplication).sdk
        val body = if (sdk.hideAmounts) ReminderScheduler.KEY_PLAIN_BODY else ReminderScheduler.KEY_BODY
        val posted =
            ReminderScheduler.post(
                applicationContext,
                id,
                inputData.getString(ReminderScheduler.KEY_TITLE).orEmpty(),
                inputData.getString(body).orEmpty(),
                inputData.getString(ReminderScheduler.KEY_BILL),
                billName = inputData.getString(ReminderScheduler.KEY_NAME),
                iban = inputData.getString(ReminderScheduler.KEY_IBAN),
            )
        if (!posted) sdk.reminders.missed(id)
        return Result.success()
    }
}
