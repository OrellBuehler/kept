package ch.orellbuehler.kept

import android.app.Application
import ch.orellbuehler.kept.reminders.ReminderScheduler
import ch.orellbuehler.kept.store.EncryptedFiles
import ch.orellbuehler.kept.store.KeystoreStore
import ch.orellbuehler.kept.store.PrefsStore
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
    }
}
