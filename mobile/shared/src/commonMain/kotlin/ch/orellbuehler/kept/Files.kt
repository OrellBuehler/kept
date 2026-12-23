package ch.orellbuehler.kept

import io.ktor.client.statement.HttpResponse
import io.ktor.client.statement.bodyAsChannel
import io.ktor.http.HttpHeaders
import io.ktor.http.contentLength
import io.ktor.utils.io.readAvailable
import kotlinx.io.IOException
import kotlinx.io.buffered
import kotlinx.io.files.Path
import kotlinx.io.files.SystemFileSystem

internal const val FALLBACK_FILE_NAME = "download"
private const val MAX_NAME_LENGTH = 100
private const val CHUNK_BYTES = 64 * 1024

/**
 * A name a server sent as a plain file name, so that it cannot leave the folder it is written to: the last path segment,
 * without control or reserved characters, without ".." and without leading dots. Null when nothing is left.
 */
internal fun safeBaseName(name: String?): String? {
    if (name == null) return null
    var safe =
        name
            .substringAfterLast('/')
            .substringAfterLast('\\')
            .filterNot { it.isISOControl() }
            .map { if (it in "<>:\"|?*") '_' else it }
            .joinToString("")
    while (".." in safe) safe = safe.replace("..", ".")
    safe = safe.trim(' ', '.')
    if (safe.length > MAX_NAME_LENGTH) {
        val extension = safe.substringAfterLast('.', "").takeIf { it.length in 1..10 }
        safe = if (extension == null) safe.take(MAX_NAME_LENGTH) else safe.take(MAX_NAME_LENGTH - extension.length - 1) + ".$extension"
    }
    return safe.ifEmpty { null }
}

/** A path in [directory] (created when missing) that no file has yet: [name], or [name] with a number. */
internal fun newFile(
    directory: String,
    name: String,
): Path =
    saving {
        SystemFileSystem.createDirectories(Path(directory))
        val dot = name.lastIndexOf('.')
        val stem = if (dot > 0) name.substring(0, dot) else name
        val extension = if (dot > 0) name.substring(dot) else ""
        var path = Path(directory, name)
        var number = 1
        while (SystemFileSystem.exists(path)) path = Path(directory, "$stem-${++number}$extension")
        path
    }

/** Writes the body to [target] chunk by chunk. Throws when it cannot be saved or ends before it is complete. */
internal suspend fun writeBody(
    response: HttpResponse,
    target: Path,
) {
    val channel = response.bodyAsChannel()
    var received = 0L
    saving { SystemFileSystem.sink(target).buffered() }.use { sink ->
        val chunk = ByteArray(CHUNK_BYTES)
        while (true) {
            val read = channel.readAvailable(chunk, 0, chunk.size)
            if (read < 0) break
            received += read
            saving { sink.write(chunk, 0, read) }
        }
        saving { sink.flush() }
    }
    // A broken connection can look like the end of the body.
    channel.closedCause?.let { throw it }
    // The length is that of the bytes on the wire, so it only counts when they are not compressed.
    val expected = response.contentLength().takeIf { response.headers[HttpHeaders.ContentEncoding] == null }
    if (expected != null && received < expected) throw KeptException(KeptErrorKind.NETWORK, "The connection was interrupted.")
}

/** Removes a file that was not finished. The failure that led here is what gets reported. */
internal fun discard(path: Path) {
    runCatching { SystemFileSystem.delete(path, mustExist = false) }
}

private inline fun <T> saving(block: () -> T): T =
    try {
        block()
    } catch (e: IOException) {
        throw KeptException(KeptErrorKind.REJECTED, "The file could not be saved. Check the free space on this device.")
    }
