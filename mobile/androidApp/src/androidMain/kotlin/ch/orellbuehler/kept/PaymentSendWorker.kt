package ch.orellbuehler.kept

import android.content.Context
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters

/** Sends the payments that wait on the device while the app is closed, as soon as the server can be reached. */
class PaymentSendWorker(
    context: Context,
    params: WorkerParameters,
) : CoroutineWorker(context, params) {
    override suspend fun doWork(): Result {
        val queue = (applicationContext as KeptApplication).sdk.paymentQueue
        queue.send()
        return if (queue.state.value.unsent) Result.retry() else Result.success()
    }

    companion object {
        private const val NAME = "kept-payments"

        /** Again from the start when it already waits: a try is then due soon. */
        fun enqueue(context: Context) {
            val online = Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build()
            WorkManager.getInstance(context).enqueueUniqueWork(
                NAME,
                ExistingWorkPolicy.REPLACE,
                OneTimeWorkRequestBuilder<PaymentSendWorker>().setConstraints(online).build(),
            )
        }
    }
}
