package ch.orellbuehler.kept.ui

import android.util.Log
import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import ch.orellbuehler.kept.KeptException
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.SessionInfo
import ch.orellbuehler.kept.SessionState
import ch.orellbuehler.kept.ui.bills.SharedDocument
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** App-wide state: who is signed in ([KeptSdk.state]), their session details, and where a notification wants to go. */
class AppViewModel(
    private val sdk: KeptSdk,
    private val saved: SavedStateHandle,
) : ViewModel() {
    val state: StateFlow<SessionState> = sdk.state

    private val mutableSession = MutableStateFlow<SessionInfo?>(null)
    val session: StateFlow<SessionInfo?> = mutableSession.asStateFlow()

    private val mutablePendingBill = MutableStateFlow<String?>(null)

    /** A bill to open as soon as the main screen is up (from a reminder). */
    val pendingBill: StateFlow<String?> = mutablePendingBill.asStateFlow()

    private val mutableBrowserReturn = MutableStateFlow<String?>(null)

    /** The address the browser handed a sign-in back with, until the login screen has taken it. */
    val browserReturn: StateFlow<String?> = mutableBrowserReturn.asStateFlow()

    init {
        viewModelScope.launch {
            sdk.state.collect { state ->
                if (state is SessionState.SignedIn) refreshSession() else mutableSession.value = null
            }
        }
    }

    /**
     * Fetches user, preferences and the overdue count again; a failure keeps what is there. A server that answers also
     * gets the payments that wait for it.
     */
    fun refreshSession() {
        if (sdk.state.value !is SessionState.SignedIn) return
        viewModelScope.launch {
            sdk.paymentQueue.list()
            if (mutableSession.value == null) {
                // The user's language and formats before the server answered, or without it.
                val copy = sdk.sessionCopy()
                if (sdk.state.value is SessionState.SignedIn) mutableSession.update { it ?: copy }
            }
            try {
                mutableSession.value = sdk.session()
                sdk.paymentQueue.send()
                sdk.paymentQueue.prepareForm()
            } catch (e: KeptException) {
                // Offline or signed out meanwhile: the screens say so themselves.
            }
        }
    }

    /** Hides or shows amounts right away, before the preference is saved and fetched again. */
    fun showBlurAmounts(blur: Boolean) {
        mutableSession.value = mutableSession.value?.let { it.copy(preferences = it.preferences.copy(blurAmounts = blur)) }
    }

    fun openBill(id: String) {
        mutablePendingBill.value = id
    }

    /**
     * What another app shared, until the new-bill or the import screen takes it. Kept in the saved state: signing in first may take
     * long enough for the system to end the app.
     */
    val shared: StateFlow<String?> = saved.getStateFlow(KEY_SHARED, null)

    fun share(document: SharedDocument) {
        saved[KEY_SHARED] = document.encode()
    }

    /** Says what [file] turned out to be, unless something newer was shared meanwhile. */
    fun classified(
        file: SharedDocument.File,
        kind: SharedDocument,
    ) {
        if (shared.value == file.encode()) share(kind)
    }

    /** Hands the shared document over, once, to the screen that [wants] it. */
    fun takeShared(wants: (SharedDocument) -> Boolean): SharedDocument? {
        val document = shared.value?.let(SharedDocument::decode)?.takeIf(wants) ?: return null
        saved[KEY_SHARED] = null
        return document
    }

    fun browserReturned(address: String) {
        mutableBrowserReturn.value = address
    }

    fun browserReturnTaken() {
        mutableBrowserReturn.value = null
    }

    fun billOpened() {
        mutablePendingBill.value = null
    }

    private val mutablePendingPath = MutableStateFlow<String?>(null)

    /** A web path to open as soon as the main screen is up (a reminder; store screenshots in debug builds). */
    val pendingPath: StateFlow<String?> = mutablePendingPath.asStateFlow()

    fun openPath(path: String) {
        mutablePendingPath.value = path
    }

    fun pathOpened() {
        mutablePendingPath.value = null
    }

    /**
     * Store screenshots (mobile/scripts/screenshots), debug builds only: signs in to [server] unless
     * the app already is signed in, then opens [path].
     */
    fun screenshotLaunch(
        server: String,
        username: String,
        password: String,
        path: String?,
    ) {
        viewModelScope.launch {
            try {
                if (sdk.state.value !is SessionState.SignedIn) {
                    sdk.connect(server)
                    sdk.login(username, password)
                }
                mutablePendingPath.value = path
            } catch (e: KeptException) {
                Log.w("Screenshots", "sign-in failed: ${e.kind}")
            }
        }
    }

    fun logout() {
        saved[KEY_SHARED] = null
        viewModelScope.launch { sdk.logout() }
    }

    private companion object {
        const val KEY_SHARED = "shared"
    }
}
