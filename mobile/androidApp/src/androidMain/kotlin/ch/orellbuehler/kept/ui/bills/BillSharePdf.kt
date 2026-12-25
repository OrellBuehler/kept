package ch.orellbuehler.kept.ui.bills

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Share
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import ch.orellbuehler.kept.KeptException
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.ui.common.LocalSdk
import ch.orellbuehler.kept.ui.reports.export
import ch.orellbuehler.kept.ui.reports.sharePdf
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File
import java.io.IOException

/** A bill that is still to pay and has a document to hand to the banking app. */
fun canSharePdf(
    status: String,
    documentId: String?,
): Boolean = documentId != null && (status == "open" || status == "partially_paid")

/** Banking apps only offer to read a file whose name says it is a PDF. */
fun pdfName(name: String): String = if (name.endsWith(".pdf", ignoreCase = true)) name else "$name.pdf"

/** Hands the bill's PDF to the share sheet, where the banking app reads the payment slip itself. */
@Composable
fun BillSharePdfButton(
    billId: String,
    onError: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val context = LocalContext.current
    val sdk = LocalSdk.current
    val scope = rememberCoroutineScope()
    var sharing by remember { mutableStateOf(false) }
    val title = stringResource(R.string.bill_share_pdf)
    val noApp = stringResource(R.string.bill_share_pdf_no_app)
    val failed = stringResource(R.string.bill_share_pdf_failed)
    OutlinedButton(
        onClick = {
            sharing = true
            scope.launch {
                try {
                    val export = sdk.export("bills/$billId/document", emptyMap(), context.cacheDir)
                    val file = withContext(Dispatchers.IO) { withPdfName(File(export.path)) }
                    if (!sharePdf(context, file, title)) onError(noApp)
                } catch (e: KeptException) {
                    onError(e.message.orEmpty())
                } catch (e: IOException) {
                    onError(failed)
                } finally {
                    sharing = false
                }
            }
        },
        enabled = !sharing,
        modifier = modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 4.dp),
    ) {
        if (sharing) {
            CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
        } else {
            Icon(Icons.Outlined.Share, contentDescription = null, modifier = Modifier.size(18.dp))
        }
        Text(title, modifier = Modifier.padding(start = 8.dp))
    }
}

private fun withPdfName(file: File): File {
    val named = File(file.parentFile, pdfName(file.name))
    if (named != file && !file.renameTo(named)) throw IOException("Could not rename the document")
    return named
}
