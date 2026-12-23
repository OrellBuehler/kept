package ch.orellbuehler.kept.ui.bills

import android.content.Intent
import android.net.Uri
import android.util.Log
import androidx.core.content.IntentCompat

/** What another app handed over through "Share" or "Open with": the one document to read, or why there is none. */
sealed interface SharedDocument {
    data class File(
        val uri: String,
    ) : SharedDocument

    data object Several : SharedDocument

    data object NotSupported : SharedDocument

    fun encode(): String =
        when (this) {
            is File -> uri
            Several -> "several"
            NotSupported -> "unsupported"
        }

    companion object {
        fun decode(value: String): SharedDocument =
            when (value) {
                "several" -> Several
                "unsupported" -> NotSupported
                else -> File(value)
            }
    }
}

/** The parts of a `Uri` that decide whether it is taken. */
class SharedUri(
    val scheme: String?,
    val authority: String?,
    val value: String,
)

/** Only another app's content: never a file path, and never something one of this app's own providers hands out. */
fun isForeignContent(
    scheme: String?,
    authority: String?,
    packageName: String,
): Boolean {
    if (scheme != "content" || authority.isNullOrEmpty()) return false
    // "10@authority" names the same provider of another user profile.
    val provider = authority.substringAfterLast('@')
    return provider != packageName && !provider.startsWith("$packageName.")
}

/** What an intent's [action] and [uris] amount to; null when it shares nothing and opens no file. */
fun sharedDocument(
    action: String?,
    uris: List<SharedUri>,
    packageName: String,
): SharedDocument? {
    val shares =
        when (action) {
            Intent.ACTION_SEND, Intent.ACTION_SEND_MULTIPLE -> true
            Intent.ACTION_VIEW -> uris.any { it.scheme == "content" || it.scheme == "file" }
            else -> false
        }
    if (!shares) return null
    if (uris.size > 1) return SharedDocument.Several
    val uri = uris.singleOrNull()?.takeIf { isForeignContent(it.scheme, it.authority, packageName) }
    return if (uri != null) SharedDocument.File(uri.value) else SharedDocument.NotSupported
}

/** [sharedDocument] of an intent. The activity is exported, so nothing about the intent is trusted. */
fun sharedDocument(
    intent: Intent,
    packageName: String,
): SharedDocument? {
    val uris =
        try {
            urisOf(intent)
        } catch (e: RuntimeException) {
            // Extras that do not unparcel.
            Log.w("Share", "unreadable intent: ${e.javaClass.simpleName}")
            emptyList()
        }
    return sharedDocument(intent.action, uris.map { SharedUri(it.scheme, it.authority, it.toString()) }, packageName)
}

private fun urisOf(intent: Intent): List<Uri> =
    when (intent.action) {
        Intent.ACTION_SEND -> listOfNotNull(IntentCompat.getParcelableExtra(intent, Intent.EXTRA_STREAM, Uri::class.java))
        Intent.ACTION_SEND_MULTIPLE ->
            IntentCompat.getParcelableArrayListExtra(intent, Intent.EXTRA_STREAM, Uri::class.java).orEmpty().filterNotNull()
        Intent.ACTION_VIEW -> listOfNotNull(intent.data)
        else -> emptyList()
    }
