package ch.orellbuehler.kept.ui.reports

import android.content.Context
import ch.orellbuehler.kept.DownloadedFile
import ch.orellbuehler.kept.KeptSdk
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.File

/** Where exports (CSV, ZIP) are written: below [DOCUMENTS_DIR], so the share sheet can read them. */
fun exportDirectory(cacheDir: File): File = File(cacheDir, "$DOCUMENTS_DIR/exports")

/** Removes what was exported before. */
fun clearExports(cacheDir: File) {
    exportDirectory(cacheDir).deleteRecursively()
}

/** Downloads an export into the cache; only the newest one is kept. */
suspend fun KeptSdk.export(
    path: String,
    query: Map<String, String>,
    cacheDir: File,
): DownloadedFile {
    withContext(Dispatchers.IO) { clearExports(cacheDir) }
    return downloadToFile(path, query, exportDirectory(cacheDir).absolutePath)
}

/** Opens the share sheet for an export: save it, send it or open it. False when the system found nothing to start. */
fun shareExport(
    context: Context,
    export: DownloadedFile,
    title: String,
): Boolean = shareFile(context, File(export.path), export.contentType.substringBefore(';').trim(), title)
