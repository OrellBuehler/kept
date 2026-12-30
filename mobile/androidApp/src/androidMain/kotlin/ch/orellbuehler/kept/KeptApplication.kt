package ch.orellbuehler.kept

import android.app.Application
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.ProcessLifecycleOwner
import androidx.lifecycle.lifecycleScope
import ch.orellbuehler.kept.reminders.ReminderScheduler
import ch.orellbuehler.kept.store.EncryptedFiles
import ch.orellbuehler.kept.store.KeystoreStore
import ch.orellbuehler.kept.store.PrefsStore
import ch.orellbuehler.kept.widgets.WidgetUpdates
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch
import java.io.File

class KeptApplication : Application() {
    val sdk: KeptSdk by lazy {
        val secure = KeystoreStore(this)
        KeptSdk(
            secure = secure,
            prefs = PrefsStore(this),
            files = EncryptedFiles(File(noBackupFilesDir, "copies"), secure, "copies.key"),
            waiting = EncryptedFiles(File(noBackupFilesDir, "waiting"), secure, "waiting.key"),
            userAgent = "Kept-Android/${BuildConfig.VERSION_NAME}",
        )
    }

    override fun onCreate() {
        super.onCreate()
        ReminderScheduler.ensureChannel(this)
        ReminderScheduler.apply(this, sdk.reminders.settings.enabled)
        keepWidgets()
    }

    private fun keepWidgets() {
        val process = ProcessLifecycleOwner.get()
        process.lifecycle.addObserver(
            LifecycleEventObserver { _, event ->
                if (event == Lifecycle.Event.ON_STOP) process.lifecycleScope.launch { WidgetUpdates.update(this@KeptApplication, sdk) }
            },
        )
        // The figures go with the session.
        process.lifecycleScope.launch {
            sdk.state
                .map { it is SessionState.SignedIn }
                .distinctUntilChanged()
                .drop(1)
                .collect { WidgetUpdates.redraw(this@KeptApplication) }
        }
    }
}
