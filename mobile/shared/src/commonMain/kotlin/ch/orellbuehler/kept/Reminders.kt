package ch.orellbuehler.kept

import kotlinx.coroutines.CancellationException
import kotlinx.datetime.DateTimeUnit
import kotlinx.datetime.LocalDate
import kotlinx.datetime.LocalTime
import kotlinx.datetime.TimeZone
import kotlinx.datetime.atTime
import kotlinx.datetime.minus
import kotlinx.datetime.plus
import kotlinx.datetime.toInstant
import kotlinx.datetime.toLocalDateTime
import kotlinx.serialization.Serializable
import kotlinx.serialization.encodeToString
import kotlin.time.Instant

/** What this device reminds about. Kept on the device: it is about its notifications, not the account. */
@Serializable
data class ReminderSettings(
    val enabled: Boolean = false,
    /** Remind this many days before a bill is due (and on the day itself). */
    val billDue: Boolean = true,
    val billDueDays: Int = 3,
    val billOverdue: Boolean = true,
    val budget: Boolean = false,
    val budgetPercent: Int = 100,
    val staleImport: Boolean = false,
    val staleImportDays: Int = 14,
    /** Local hour of the day at which scheduled reminders fire. */
    val hour: Int = 9,
    val lowBalance: Boolean = false,
    val pillar3a: Boolean = false,
    /** Remind this many days before a recurring payment can no longer be cancelled. */
    val cancelBy: Boolean = true,
    val cancelByDays: Int = 14,
)

@Serializable
internal data class ReminderEvent(
    val key: String,
    val kind: String = "",
    val title: String,
    val body: String,
)

@Serializable
data class ReminderBill(
    val id: String,
    val creditorName: String? = null,
    val invoiceNumber: String? = null,
    /** Minor units still to pay, or null when the bill has no amount. */
    val remaining: Long? = null,
    val currency: String = "",
    val dueDate: String,
    /** Electronic format. Only for "Copy IBAN", never for a notification's text. */
    val creditorIban: String? = null,
)

@Serializable
internal data class ReminderSnapshot(
    val today: String = "",
    val events: List<ReminderEvent> = emptyList(),
    val bills: List<ReminderBill> = emptyList(),
)

/** A notification to show now. */
data class ReminderNotice(
    val key: String,
    /** "bill-overdue", "bill-due", "budget", "stale-import", "low-balance", "pillar3a" or "cancel-by". */
    val kind: String,
    val title: String,
    val body: String,
    /** The bill the notice is about, to open it on tap. */
    val billId: String?,
    /** Who the bill is from (or its invoice number), for a reminder put off to tomorrow. */
    val billName: String? = null,
    val creditorIban: String? = null,
)

/** A notification to schedule for a bill's due date. The UI words it from [bill] and [daysBefore]. */
data class ScheduledReminder(
    /** Stable per bill, due date and lead time: scheduling it again replaces it. */
    val id: String,
    val bill: ReminderBill,
    /** 0 on the due date itself. */
    val daysBefore: Int,
    val fireAtEpochSeconds: Long,
)

data class ReminderPlan(
    /** Not shown on this device before. Call [Reminders.markShown] once they are posted. */
    val now: List<ReminderNotice>,
    /** Replaces everything scheduled earlier: cancel what is pending, then schedule these. */
    val scheduled: List<ScheduledReminder>,
    /** Scheduled earlier and their time has come: do not cancel one the system has not run yet. */
    val due: List<String> = emptyList(),
    /** What to remember as scheduled, see [planFrom]. */
    internal val records: Map<String, Long> = emptyMap(),
    /** The bills still open, to drop snoozed reminders of the others. `null` when the server was not asked. */
    val openBillIds: List<String>? = null,
    val overdueBills: Int = 0,
)

class Reminders internal constructor(
    private val sdk: KeptSdk,
    private val prefs: KeyValueStore,
) {
    var settings: ReminderSettings
        get() =
            prefs.get(KEY_SETTINGS)?.let { runCatching { KeptJson.decodeFromString<ReminderSettings>(it) }.getOrNull() }
                ?: ReminderSettings()
        set(value) {
            // Switched on here, so nothing was scheduled by an earlier version, see [planFrom].
            if (value.enabled && !settings.enabled && records() == null) save(emptyMap())
            if (value.enabled) answerOffer()
            prefs.set(KEY_SETTINGS, KeptJson.encodeToString(value))
        }

    /** Whether to offer reminders with an open bill: until they were switched on once or the offer was turned down. */
    val offerDue: Boolean get() = !settings.enabled && prefs.get(KEY_OFFERED) == null

    /** The offer was answered: it is not made again on this device. */
    fun answerOffer() {
        prefs.set(KEY_OFFERED, "true")
    }

    /**
     * Asks the server what is due and works out what to notify about. Returns an empty plan when
     * reminders are off or nobody is signed in. Run it when the app opens and from the periodic background job.
     */
    @Throws(KeptException::class, CancellationException::class)
    suspend fun plan(
        nowEpochSeconds: Long,
        timeZoneId: String,
    ): ReminderPlan {
        val current = settings
        if (!current.enabled || !sdk.signedIn) {
            forgetPending(nowEpochSeconds)
            return ReminderPlan(emptyList(), emptyList())
        }
        // Asked every time: it may have been switched on in the web, and notifications show on a locked screen.
        val session = sdk.session()
        val hideAmounts = session.preferences.blurAmounts
        val hideIbans = session.preferences.ibanDisplay == "hidden"
        val query = LinkedHashMap<String, String>()
        if (current.billDue) query["billDueDays"] = current.billDueDays.toString()
        if (current.billOverdue) query["billOverdue"] = "true"
        if (current.budget) query["budgetPercent"] = current.budgetPercent.toString()
        if (current.staleImport) query["staleImportDays"] = current.staleImportDays.toString()
        if (current.lowBalance) query["lowBalance"] = "true"
        if (current.pillar3a) query["pillar3a"] = "true"
        if (current.cancelBy) query["cancelByDays"] = current.cancelByDays.toString()
        val snapshot =
            try {
                KeptJson.decodeFromString<ReminderSnapshot>(sdk.get("reminders", query))
            } catch (e: KeptException) {
                throw e
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                throw KeptException(KeptErrorKind.SERVER, "The server answered something this app does not understand.")
            }
        val bills =
            snapshot.bills.map { bill ->
                bill.copy(creditorIban = if (hideIbans) null else electronicIban(bill.creditorIban))
            }
        val plan =
            planFrom(snapshot.copy(bills = bills), current, shownKeys(), records(), nowEpochSeconds, timeZoneId, hideAmounts)
        save(plan.records)
        return plan.copy(openBillIds = bills.map { it.id }, overdueBills = session.overdueBills)
    }

    /** When a reminder put off until tomorrow fires: at the reminder hour of the settings. */
    fun tomorrowEpochSeconds(
        nowEpochSeconds: Long,
        timeZoneId: String,
    ): Long = tomorrowAt(nowEpochSeconds, settings.hour, timeZoneId)

    /** Remembers that these notices were posted, so the next [plan] leaves them out. */
    fun markShown(keys: List<String>) {
        if (keys.isEmpty()) return
        val all = (shownKeys() + keys).toList().takeLast(MAX_SHOWN)
        prefs.set(KEY_SHOWN, KeptJson.encodeToString(all))
    }

    /**
     * Call when nothing still pending will reach the user: the scheduled notifications were cancelled,
     * or the app is not allowed to notify.
     */
    fun forgetPending(nowEpochSeconds: Long) {
        records()?.let { all -> save(all.filterValues { it <= nowEpochSeconds }) }
    }

    /** The scheduled notification [id] could not be shown when its time came. */
    fun missed(id: String) {
        records()?.let { save(it - id) }
    }

    internal fun forget() {
        prefs.set(KEY_SHOWN, null)
        prefs.set(KEY_SETTINGS, null)
        prefs.set(KEY_SCHEDULED, null)
        prefs.set(KEY_OFFERED, null)
    }

    private fun records(): Map<String, Long>? =
        prefs
            .get(KEY_SCHEDULED)
            ?.let { runCatching { KeptJson.decodeFromString<Map<String, Long>>(it) }.getOrNull() }

    private fun save(records: Map<String, Long>) {
        val latest = records.entries.sortedBy { it.value }.takeLast(MAX_SHOWN)
        prefs.set(KEY_SCHEDULED, KeptJson.encodeToString(latest.associate { it.key to it.value }))
    }

    private fun shownKeys(): LinkedHashSet<String> =
        prefs
            .get(KEY_SHOWN)
            ?.let { runCatching { KeptJson.decodeFromString<List<String>>(it) }.getOrNull() }
            ?.let { LinkedHashSet(it) } ?: LinkedHashSet()

    private companion object {
        const val KEY_SETTINGS = "reminders.settings"
        const val KEY_SHOWN = "reminders.shown"
        const val KEY_SCHEDULED = "reminders.scheduled"
        const val KEY_OFFERED = "reminders.offered"
        const val MAX_SHOWN = 500
    }
}

/** [hour] o'clock on the day after [nowEpochSeconds] in the zone; an hour the clock skips moves on. */
internal fun tomorrowAt(
    nowEpochSeconds: Long,
    hour: Int,
    timeZoneId: String,
): Long {
    val zone = zoneOf(timeZoneId)
    return Instant
        .fromEpochSeconds(nowEpochSeconds)
        .toLocalDateTime(zone)
        .date
        .plus(1, DateTimeUnit.DAY)
        .atTime(LocalTime(hour.coerceIn(0, 23), 0))
        .toInstant(zone)
        .epochSeconds
}

private fun zoneOf(timeZoneId: String) = runCatching { TimeZone.of(timeZoneId) }.getOrDefault(TimeZone.UTC)

private fun electronicIban(iban: String?) = iban?.filterNot { it.isWhitespace() }?.ifEmpty { null }

/** iOS keeps at most 64 pending notifications per app; leave room for the ones shown right away. */
internal const val MAX_SCHEDULED = 40

/**
 * A bill gets one notice when the lead time is reached and one on the due day, from the notification
 * scheduled for that time or, when the bill arrived too late for it, from the server's event.
 *
 * [scheduledBefore] maps what this device scheduled (or posted for the due day) to the time it was
 * set for: once that has passed, it counts as delivered. `null` means the app was updated from a
 * version that kept no such record.
 *
 * With [hideAmounts] no notice says how much: the UI words a scheduled one from a bill without an amount.
 */
internal fun planFrom(
    snapshot: ReminderSnapshot,
    settings: ReminderSettings,
    shown: Set<String>,
    scheduledBefore: Map<String, Long>?,
    nowEpochSeconds: Long,
    timeZoneId: String,
    hideAmounts: Boolean = false,
): ReminderPlan {
    val events = snapshot.events.filter { it.key !in shown }
    val bills = snapshot.bills.associateBy { it.id }
    if (!settings.billDue) {
        val past = scheduledBefore.orEmpty().filterValues { it <= nowEpochSeconds }
        return ReminderPlan(events.map { notice(it, hideAmounts, bills) }, emptyList(), records = past)
    }

    val zone = zoneOf(timeZoneId)
    val time = LocalTime(settings.hour.coerceIn(0, 23), 0)
    val leads = if (settings.billDueDays > 0) listOf(settings.billDueDays, 0) else listOf(0)
    val slots =
        snapshot.bills.flatMap { bill ->
            val due = runCatching { LocalDate.parse(bill.dueDate) }.getOrNull() ?: return@flatMap emptyList()
            leads.map { days ->
                ScheduledReminder(
                    id = "${dueKey(bill)}:$days",
                    bill = bill,
                    daysBefore = days,
                    fireAtEpochSeconds =
                        due
                            .minus(days, DateTimeUnit.DAY)
                            .atTime(time)
                            .toInstant(zone)
                            .epochSeconds,
                )
            }
        }
    // After an update, assume that what should have fired by now did: repeating it would be worse.
    val before =
        scheduledBefore
            ?: slots.filter { it.fireAtEpochSeconds <= nowEpochSeconds }.associate { it.id to it.fireAtEpochSeconds }
    val delivered = before.filterValues { it <= nowEpochSeconds }

    fun reached(key: String) = delivered.keys.any { it.startsWith("$key:") }

    fun leadDone(key: String) = key in shown || delivered.keys.any { it.startsWith("$key:") && !it.endsWith(":0") }

    val scheduled =
        slots
            .filter { it.fireAtEpochSeconds > nowEpochSeconds }
            .filterNot { if (it.daysBefore == 0) it.id in delivered else leadDone(dueKey(it.bill)) }
            .sortedWith(compareBy({ it.fireAtEpochSeconds }, { it.id }))
            .take(MAX_SCHEDULED)

    val today =
        maxOf(
            snapshot.today,
            Instant
                .fromEpochSeconds(nowEpochSeconds)
                .toLocalDateTime(zone)
                .date
                .toString(),
        )

    fun dueToday(event: ReminderEvent) = event.key.substringAfterLast(':') <= today

    val announced =
        events.filterNot { event ->
            event.key.startsWith("bill-due:") &&
                (
                    reached(event.key) ||
                        // The notification of the due day only stands in for an event of that day.
                        scheduled.any { it.id.startsWith("${event.key}:") && (it.daysBefore > 0 || dueToday(event)) }
                )
        }
    val records =
        delivered +
            scheduled.associate { it.id to it.fireAtEpochSeconds } +
            announced
                .filter { it.key.startsWith("bill-due:") && dueToday(it) }
                .associate { "${it.key}:0" to nowEpochSeconds }
    val due = delivered.keys.filter { id -> snapshot.bills.any { id.startsWith("${dueKey(it)}:") } }
    return ReminderPlan(
        announced.map { notice(it, hideAmounts, bills) },
        if (hideAmounts) scheduled.map { it.copy(bill = it.bill.copy(remaining = null)) } else scheduled,
        due,
        records,
    )
}

/** The key of the server's "due" event for [bill]; scheduled ids add the lead time. */
private fun dueKey(bill: ReminderBill) = "bill-due:${bill.id}:${bill.dueDate}"

/** Leaves out a bill's amount, "Supplier (CHF 10.00) is due", and masks any other. */
private fun withoutAmounts(body: String) = Amounts.mask(body).replace(Regex(""" \([^()]*•••\)"""), "")

private fun notice(
    event: ReminderEvent,
    hideAmounts: Boolean,
    bills: Map<String, ReminderBill>,
): ReminderNotice {
    val parts = event.key.split(":")
    val billId = parts.getOrNull(1)?.takeIf { parts.first().startsWith("bill") }
    val bill = bills[billId]
    return ReminderNotice(
        key = event.key,
        kind = event.kind.ifEmpty { parts.first() },
        title = event.title,
        body = if (hideAmounts) withoutAmounts(event.body) else event.body,
        billId = billId,
        billName = bill?.creditorName ?: bill?.invoiceNumber,
        creditorIban = bill?.creditorIban,
    )
}
