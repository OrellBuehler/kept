package ch.orellbuehler.kept.ui.bills

import android.content.ContentResolver
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.provider.OpenableColumns
import android.util.Log
import androidx.core.content.IntentCompat
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** What another app handed over through "Share" or "Open with": the one file to read, or why there is none. */
sealed interface SharedDocument {
    /** Not yet looked at, see [classifyShared]. */
    data class File(
        val uri: String,
    ) : SharedDocument

    /** A PDF or a picture: it starts a new bill. */
    data class Bill(
        val uri: String,
    ) : SharedDocument

    /** A bank statement: it opens the import. */
    data class Statement(
        val uri: String,
    ) : SharedDocument

    data object Several : SharedDocument

    data object NotSupported : SharedDocument

    fun encode(): String =
        when (this) {
            is File -> uri
            is Bill -> BILL_PREFIX + uri
            is Statement -> STATEMENT_PREFIX + uri
            Several -> "several"
            NotSupported -> "unsupported"
        }

    companion object {
        private const val BILL_PREFIX = "bill:"
        private const val STATEMENT_PREFIX = "statement:"

        fun decode(value: String): SharedDocument =
            when {
                value == "several" -> Several
                value == "unsupported" -> NotSupported
                value.startsWith(BILL_PREFIX) -> Bill(value.removePrefix(BILL_PREFIX))
                value.startsWith(STATEMENT_PREFIX) -> Statement(value.removePrefix(STATEMENT_PREFIX))
                else -> File(value)
            }
    }
}

private val statementExtensions = setOf("csv", "xml", "txt", "xlsx", "sta", "mt940", "940")

private const val HEAD_BYTES = 8

private val billSignatures =
    listOf(
        "%PDF".toByteArray(),
        byteArrayOf(0xFF.toByte(), 0xD8.toByte(), 0xFF.toByte()),
        byteArrayOf(0x89.toByte(), 'P'.code.toByte(), 'N'.code.toByte(), 'G'.code.toByte()),
        "GIF8".toByteArray(),
    )

/** What the file at [uri] is taken as: a bill by its first bytes, a statement by its name, else by its type. */
fun sharedKind(
    uri: String,
    name: String,
    mimeType: String?,
    head: ByteArray,
): SharedDocument {
    val isBill = billSignatures.any { signature -> head.size >= signature.size && signature.indices.all { head[it] == signature[it] } }
    return when {
        isBill -> SharedDocument.Bill(uri)
        name.substringAfterLast('.', "").lowercase() in statementExtensions -> SharedDocument.Statement(uri)
        mimeType == "application/pdf" || mimeType?.startsWith("image/") == true -> SharedDocument.Bill(uri)
        else -> SharedDocument.NotSupported
    }
}

/** [sharedKind] of another app's file. One that cannot be read goes to the new-bill screen, which says so. */
suspend fun classifyShared(
    context: Context,
    uri: String,
): SharedDocument =
    withContext(Dispatchers.IO) {
        try {
            val parsed = Uri.parse(uri)
            val resolver = context.contentResolver
            sharedKind(uri, displayName(resolver, parsed), resolver.getType(parsed), head(resolver, parsed))
        } catch (e: Exception) {
            // Answered by another app's provider, which may fail in any way.
            Log.w("Share", "could not read the file: ${e.javaClass.simpleName}")
            SharedDocument.Bill(uri)
        }
    }

private fun displayName(
    resolver: ContentResolver,
    uri: Uri,
): String =
    resolver
        .query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)
        ?.use { cursor ->
            if (cursor.moveToFirst()) cursor.getString(0) else null
        }.orEmpty()

private fun head(
    resolver: ContentResolver,
    uri: Uri,
): ByteArray {
    val buffer = ByteArray(HEAD_BYTES)
    var length = 0
    resolver.openInputStream(uri)?.use { input ->
        while (length < buffer.size) {
            val read = input.read(buffer, length, buffer.size - length)
            if (read < 0) break
            length += read
        }
    }
    return buffer.copyOf(length)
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
