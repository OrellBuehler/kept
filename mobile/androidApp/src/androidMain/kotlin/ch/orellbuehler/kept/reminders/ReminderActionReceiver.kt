package ch.orellbuehler.kept.reminders

import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import ch.orellbuehler.kept.KeptApplication
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.ui.bills.copyToClipboard
import java.util.TimeZone

/** The buttons on a bill's notification. */
class ReminderActionReceiver : BroadcastReceiver() {
    override fun onReceive(
        context: Context,
        intent: Intent,
    ) {
        val iban = intent.getStringExtra(EXTRA_IBAN)
        when (intent.action) {
            ACTION_COPY_IBAN ->
                if (iban != null) {
                    copyToClipboard(context, context.getString(R.string.reminder_iban_label), iban, sensitive = true)
                }

            ACTION_TOMORROW -> {
                val id = intent.getStringExtra(EXTRA_NOTICE) ?: return
                val billId = intent.getStringExtra(EXTRA_BILL) ?: return
                NotificationManagerCompat.from(context).cancel(id.hashCode())
                val reminders = (context.applicationContext as KeptApplication).sdk.reminders
                val at = reminders.tomorrowEpochSeconds(System.currentTimeMillis() / 1000, TimeZone.getDefault().id)
                val pending = goAsync()
                ReminderScheduler
                    .snooze(context, billId, intent.getStringExtra(EXTRA_NAME), iban, at)
                    .result
                    .addListener({ pending.finish() }, ContextCompat.getMainExecutor(context))
            }
        }
    }

    companion object {
        private const val ACTION_COPY_IBAN = "ch.orellbuehler.kept.COPY_IBAN"
        private const val ACTION_TOMORROW = "ch.orellbuehler.kept.REMIND_TOMORROW"
        private const val EXTRA_NOTICE = "kept.notice"
        private const val EXTRA_BILL = "kept.billId"
        private const val EXTRA_NAME = "kept.billName"
        private const val EXTRA_IBAN = "kept.iban"

        fun copyIban(
            context: Context,
            notice: String,
            iban: String,
        ): PendingIntent = pending(context, notice, intent(context, ACTION_COPY_IBAN).putExtra(EXTRA_IBAN, iban))

        fun tomorrow(
            context: Context,
            notice: String,
            billId: String,
            billName: String?,
            iban: String?,
        ): PendingIntent =
            pending(
                context,
                notice,
                intent(context, ACTION_TOMORROW)
                    .putExtra(EXTRA_NOTICE, notice)
                    .putExtra(EXTRA_BILL, billId)
                    .putExtra(EXTRA_NAME, billName)
                    .putExtra(EXTRA_IBAN, iban),
            )

        private fun intent(
            context: Context,
            action: String,
        ) = Intent(context, ReminderActionReceiver::class.java).setAction(action)

        private fun pending(
            context: Context,
            notice: String,
            intent: Intent,
        ): PendingIntent =
            PendingIntent.getBroadcast(
                context,
                "${intent.action}:$notice".hashCode(),
                intent,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
            )
    }
}
