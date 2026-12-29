package ch.orellbuehler.kept.ui.common

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import ch.orellbuehler.kept.ActionResponse
import ch.orellbuehler.kept.FormBody
import ch.orellbuehler.kept.KeptErrorKind
import ch.orellbuehler.kept.KeptException
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.PageResponse
import ch.orellbuehler.kept.model.PageRedirect
import ch.orellbuehler.kept.model.PageSource
import ch.orellbuehler.kept.model.PagedPage
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** How long a first load may take before the copy kept on the device is shown. */
private const val COPY_AFTER_MILLIS = 1_000L

/** What a screen shows for the data it loads. */
sealed interface Load<out T> {
    data object Loading : Load<Nothing>

    data class Failed(
        val message: String,
        /** True when the server could not be reached: the screen offers "try again" rather than "go back". */
        val offline: Boolean,
    ) : Load<Nothing>

    data class Ready<T>(
        val value: T,
        val refreshing: Boolean = false,
        /** When the server answered a value that is a copy kept on this device (epoch millis); null when it is live. */
        val asOf: Long? = null,
    ) : Load<T>
}

/** What the end of a list in parts shows. */
sealed interface More {
    data object Idle : More

    data object Loading : More

    data class Failed(
        val message: String,
    ) : More
}

/** One-off things a screen reacts to once: a snackbar, or a navigation after a form was saved. */
sealed interface UiEvent {
    data class Message(
        val text: String,
    ) : UiEvent

    /** The web path the page navigates to after an action or load, e.g. "/bills/abc". */
    data class Navigate(
        val webPath: String,
    ) : UiEvent

    /** A form was saved: close the sheet or dialog that sent it. */
    data object Saved : UiEvent
}

/**
 * Base of every screen's view model: loads one page, keeps the last data while refreshing, and
 * runs the page's form actions.
 *
 * A subclass passes how to fetch its data and calls [submit] for each action. Field errors of a
 * refused form are in [formErrors] ("form" holds the ones that belong to no field).
 *
 * While the server is slow or out of reach the last answer kept on the device is shown, read by
 * running [fetchCopy] against the copies.
 *
 * A page with a long list ([PagedPage]) also passes how to fetch part n of it; its screen ends the
 * list with `LoadMore`.
 */
open class PageViewModel<T>(
    protected val sdk: KeptSdk,
    private val fetch: suspend (PageSource) -> T,
    private val fetchCopy: suspend (PageSource) -> T = fetch,
    private val fetchPart: (suspend (PageSource, Int) -> T)? = null,
) : ViewModel() {
    private val mutableState = MutableStateFlow<Load<T>>(Load.Loading)
    val state: StateFlow<Load<T>> = mutableState.asStateFlow()

    private val mutableBusy = MutableStateFlow(false)

    /** True while an action runs: disable the buttons that would start another. */
    val busy: StateFlow<Boolean> = mutableBusy.asStateFlow()

    private val mutableFormErrors = MutableStateFlow<Map<String, String>>(emptyMap())
    val formErrors: StateFlow<Map<String, String>> = mutableFormErrors.asStateFlow()

    private val eventChannel = Channel<UiEvent>(Channel.BUFFERED)
    val events: Flow<UiEvent> = eventChannel.receiveAsFlow()

    private val mutableMore = MutableStateFlow<More>(More.Idle)
    val more: StateFlow<More> = mutableMore.asStateFlow()

    private val server = PageSource { path, query -> sdk.page(path, query) }

    private var loadJob: Job? = null
    private var moreJob: Job? = null

    init {
        refresh()
    }

    /** Loads again; data already on screen stays visible meanwhile, and a list keeps the parts it has. */
    fun refresh() = load(keepParts = true)

    /** Loads another query: a list starts over with its first part. */
    protected fun restart() = load(keepParts = false)

    private fun load(keepParts: Boolean) {
        moreJob?.cancel()
        mutableMore.value = More.Idle
        loadJob?.cancel()
        loadJob =
            viewModelScope.launch {
                mutableState.update { if (it is Load.Ready) it.copy(refreshing = true) else Load.Loading }
                val early =
                    launch {
                        if (!sdk.reachable) {
                            showCopy()
                        } else if (mutableState.value !is Load.Ready) {
                            delay(COPY_AFTER_MILLIS)
                            showCopy()
                        }
                    }
                try {
                    val parts = if (keepParts) part((mutableState.value as? Load.Ready)?.value) else 1
                    var value = fetch(server)
                    early.cancel()
                    while (part(value) < parts) value = next(value) ?: break
                    mutableState.value = Load.Ready(value)
                } catch (e: PageRedirect) {
                    early.cancel()
                    eventChannel.trySend(UiEvent.Navigate(e.location))
                } catch (e: KeptException) {
                    early.cancel()
                    val offline = e.kind == KeptErrorKind.NETWORK
                    val copy = if (offline) copy() else null
                    val current = mutableState.value
                    // A copy of something that is gone by now, or closed to the user, does not stay on screen.
                    val gone = e.kind == KeptErrorKind.NOT_FOUND || e.kind == KeptErrorKind.FORBIDDEN
                    val goneCopy = gone && current is Load.Ready && current.asOf != null
                    if (copy != null) {
                        // No message: the screen says how old a copy is.
                        mutableState.value = copy
                    } else if (current is Load.Ready && !goneCopy) {
                        // Keep what is on screen and say that it could not be refreshed.
                        mutableState.value = current.copy(refreshing = false)
                        eventChannel.trySend(UiEvent.Message(e.message.orEmpty()))
                    } else {
                        mutableState.value = Load.Failed(e.message.orEmpty(), offline)
                    }
                }
            }
    }

    private suspend fun showCopy() {
        copy()?.let { mutableState.value = it.copy(refreshing = true) }
    }

    /** What [fetchCopy] makes of the kept pages, as old as the oldest of them; null when one is missing. */
    private suspend fun copy(): Load.Ready<T>? {
        var oldest = Long.MAX_VALUE
        return try {
            val value =
                fetchCopy { path, query ->
                    val kept = sdk.copies.page(path, query) ?: throw KeptException(KeptErrorKind.NETWORK, "No copy.")
                    oldest = minOf(oldest, kept.loadedAtEpochMillis)
                    PageResponse(kept.json, null)
                }
            Load.Ready(value, asOf = oldest)
        } catch (e: KeptException) {
            null
        }
    }

    /** Fetches the next part of the list. The screen calls it when the end of the list comes into view. */
    fun loadMore() {
        if (moreJob?.isActive == true || loadJob?.isActive == true) return
        moreJob =
            viewModelScope.launch {
                mutableMore.value = More.Loading
                mutableMore.value =
                    try {
                        val shown = mutableState.value as? Load.Ready
                        shown?.let { next(it.value) }?.let { mutableState.value = shown.copy(value = it) }
                        More.Idle
                    } catch (e: PageRedirect) {
                        More.Failed(e.message.orEmpty())
                    } catch (e: KeptException) {
                        More.Failed(e.message.orEmpty())
                    }
            }
    }

    private fun part(value: T?): Int = (value as? PagedPage<*>)?.part ?: 1

    /** [value] with its next part, or null when it has none. */
    private suspend fun next(value: T): T? {
        @Suppress("UNCHECKED_CAST")
        val paged = value as? PagedPage<T> ?: return null
        if (paged.part >= paged.partCount) return null
        return fetchPart?.let { paged.append(it(server, paged.part + 1)) }
    }

    fun clearFormErrors() {
        mutableFormErrors.value = emptyMap()
    }

    protected fun message(text: String) {
        eventChannel.trySend(UiEvent.Message(text))
    }

    /**
     * Runs a form action of [path]. On success the page is reloaded, [UiEvent.Saved] is sent (plus
     * [UiEvent.Navigate] when the web would navigate) and [onSuccess] runs. A refused form fills
     * [formErrors]; when [showRefusal] is set the first error is also shown as a message, for
     * actions that have no form on screen (delete, toggle). [onRefused] gets the reason of any
     * failure, for a screen that shows it in place.
     */
    protected fun submit(
        path: String,
        action: String,
        form: FormBody = FormBody(),
        query: Map<String, String> = emptyMap(),
        showRefusal: Boolean = false,
        reload: Boolean = true,
        onRefused: (String) -> Unit = {},
        onSuccess: (ActionResponse) -> Unit = {},
    ) = submit(showRefusal, reload, onRefused, onSuccess) { sdk.action(path, action, form, query) }

    /** The same for what [send] sends. What only waits on the device changes no page yet, so nothing is reloaded. */
    protected fun submit(
        showRefusal: Boolean = false,
        reload: Boolean = true,
        onRefused: (String) -> Unit = {},
        onSuccess: (ActionResponse) -> Unit = {},
        send: suspend () -> ActionResponse,
    ) {
        if (mutableBusy.value) return
        mutableBusy.value = true
        mutableFormErrors.value = emptyMap()
        viewModelScope.launch {
            try {
                val result = send()
                if (result.ok) {
                    eventChannel.trySend(UiEvent.Saved)
                    result.redirect?.let { eventChannel.trySend(UiEvent.Navigate(it)) }
                    onSuccess(result)
                    if (reload && !result.waiting) refresh()
                } else {
                    mutableFormErrors.value = result.fieldErrors
                    onRefused(result.message.orEmpty())
                    if (showRefusal || result.fieldErrors.isEmpty()) {
                        eventChannel.trySend(UiEvent.Message(result.message.orEmpty()))
                    }
                }
            } catch (e: KeptException) {
                onRefused(e.message.orEmpty())
                eventChannel.trySend(UiEvent.Message(e.message.orEmpty()))
            } finally {
                mutableBusy.value = false
            }
        }
    }
}
