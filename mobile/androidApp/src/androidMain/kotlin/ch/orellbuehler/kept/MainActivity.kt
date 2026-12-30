package ch.orellbuehler.kept

import android.content.Intent
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.lifecycle.createSavedStateHandle
import androidx.lifecycle.viewmodel.initializer
import androidx.lifecycle.viewmodel.viewModelFactory
import ch.orellbuehler.kept.reminders.ReminderScheduler
import ch.orellbuehler.kept.reminders.reminderRoute
import ch.orellbuehler.kept.ui.AppViewModel
import ch.orellbuehler.kept.ui.KeptApp
import ch.orellbuehler.kept.ui.bills.sharedDocument
import ch.orellbuehler.kept.widgets.widgetRoute
import ch.orellbuehler.kept.widgets.widgetTarget

class MainActivity : ComponentActivity() {
    private val sdk get() = (application as KeptApplication).sdk

    private val appViewModel: AppViewModel by viewModels {
        viewModelFactory { initializer { AppViewModel(sdk, createSavedStateHandle()) } }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        // No picture of the screen, and so no amounts, in the recent apps. Screenshots still work.
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) setRecentsScreenshotEnabled(false)
        setContent { KeptApp(sdk, appViewModel) }
        // Started again from the recent apps, the activity gets its old intent once more: that one was handled.
        if (savedInstanceState == null && intent.flags and Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY == 0) handleIncoming(intent)
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        handleIncoming(intent)
    }

    override fun onResume() {
        super.onResume()
        appViewModel.refreshSession()
        ReminderScheduler.syncNow(this)
    }

    override fun onStop() {
        super.onStop()
        if (sdk.paymentQueue.state.value.unsent) PaymentSendWorker.enqueue(this)
    }

    /** A tap on a reminder or a widget opens what it is about; the browser comes back from a sign-in; another app shares a file. */
    private fun handleIncoming(intent: Intent?) {
        intent?.getStringExtra(ReminderScheduler.EXTRA_BILL_ID)?.let(appViewModel::openBill)
        reminderRoute(intent?.getStringExtra(ReminderScheduler.EXTRA_KIND))?.let(appViewModel::openPath)
        widgetRoute(intent?.widgetTarget())?.let(appViewModel::openPath)
        intent?.data?.takeIf { it.scheme == KeptSdk.BROWSER_CALLBACK_SCHEME }?.let { appViewModel.browserReturned(it.toString()) }
        intent?.let { sharedDocument(it, packageName) }?.let(appViewModel::share)
        if (BuildConfig.DEBUG) screenshotLaunch(intent)
    }

    /** Store screenshots (mobile/scripts/screenshots/android.sh): the script names the server, the user and the page. */
    private fun screenshotLaunch(intent: Intent?) {
        val server = intent?.getStringExtra("screenshot_server") ?: return
        val username = intent.getStringExtra("screenshot_username") ?: return
        val password = intent.getStringExtra("screenshot_password") ?: return
        appViewModel.screenshotLaunch(server, username, password, intent.getStringExtra("screenshot_path"))
    }
}
