package ch.orellbuehler.kept.ui.accounts

import android.content.Context
import android.text.format.Formatter
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AttachFile
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.Image
import androidx.compose.material.icons.outlined.PhotoCamera
import androidx.compose.material.icons.outlined.UploadFile
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import ch.orellbuehler.kept.KeptException
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.AccountDetailPage
import ch.orellbuehler.kept.model.AccountDetailReceipt
import ch.orellbuehler.kept.model.AccountDetailTx
import ch.orellbuehler.kept.ui.bills.UploadPrep
import ch.orellbuehler.kept.ui.bills.rememberDocumentSource
import ch.orellbuehler.kept.ui.bills.safeFileName
import ch.orellbuehler.kept.ui.common.LocalSdk
import ch.orellbuehler.kept.ui.components.ConfirmDialog
import ch.orellbuehler.kept.ui.reports.DOCUMENTS_DIR
import ch.orellbuehler.kept.ui.reports.openFile
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File
import java.io.IOException

/** `MAX_RECEIPTS_PER_PAYMENT` of `src/lib/receipt-types.ts`. */
private const val MAX_RECEIPTS = 10
private const val RECEIPT_PREFIX = "receipt-"

/** The file on its way to a payment, or with [error] the one that was not added. */
data class ReceiptUpload(
    val transactionId: String,
    val fileName: String?,
    val error: String? = null,
)

/** The paperclip of a payment with files, in a list. */
@Composable
internal fun ReceiptClip(count: Int) {
    Icon(
        Icons.Outlined.AttachFile,
        contentDescription = pluralStringResource(R.plurals.receipts_count, count, count),
        modifier = Modifier.size(14.dp),
        tint = MaterialTheme.colorScheme.onSurfaceVariant,
    )
}

/** The files of a payment: open, remove, add. Nothing on a server without receipts. */
@Composable
internal fun TransactionReceipts(
    page: AccountDetailPage,
    tx: AccountDetailTx,
    vm: AccountViewModel,
    busy: Boolean,
) {
    val receipts = (page.receipts ?: return)[tx.id].orEmpty()
    val context = LocalContext.current
    val sdk = LocalSdk.current
    val scope = rememberCoroutineScope()
    val upload by vm.receiptUpload.collectAsStateWithLifecycle()
    val current = upload?.takeIf { it.transactionId == tx.id }
    var opening by remember(tx.id) { mutableStateOf<String?>(null) }
    var removing by remember(tx.id) { mutableStateOf<AccountDetailReceipt?>(null) }
    var failure by remember(tx.id) { mutableStateOf<String?>(null) }
    val tooLarge = stringResource(R.string.receipts_too_large)
    val notSupported = stringResource(R.string.receipts_not_supported)
    val unreadable = stringResource(R.string.receipts_unreadable)
    val noCamera = stringResource(R.string.receipts_no_camera)
    val noApp = stringResource(R.string.receipts_no_app)
    val openFailed = stringResource(R.string.receipts_open_failed)
    val openTitle = stringResource(R.string.receipts_open)
    val source =
        rememberDocumentSource { prep ->
            failure = null
            when (prep) {
                is UploadPrep.Ready -> vm.addReceipt(tx.id, prep)
                UploadPrep.TooLarge -> vm.refuseReceipt(tx.id, null, tooLarge)
                UploadPrep.NotSupported -> vm.refuseReceipt(tx.id, null, notSupported)
                UploadPrep.Unreadable -> vm.refuseReceipt(tx.id, null, unreadable)
                UploadPrep.NoCamera -> vm.refuseReceipt(tx.id, null, noCamera)
            }
        }
    val adding = source.reading || (current != null && current.error == null)

    fun open(receipt: AccountDetailReceipt) {
        opening = receipt.id
        failure = null
        scope.launch {
            try {
                val file = downloadReceipt(context, sdk, tx.id, receipt)
                if (!openFile(context, file, receipt.mimeType, openTitle)) failure = noApp
            } catch (e: KeptException) {
                failure = e.message
            } catch (e: IOException) {
                failure = openFailed
            } finally {
                opening = null
            }
        }
    }

    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Text(
            stringResource(R.string.receipts_title),
            style = MaterialTheme.typography.labelMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.semantics { heading() },
        )
        receipts.forEach { receipt ->
            ReceiptRow(
                receipt = receipt,
                opening = opening == receipt.id,
                enabled = opening == null,
                removeEnabled = !busy,
                onOpen = { open(receipt) },
                onRemove = { removing = receipt },
            )
        }
        if (adding) {
            Row(
                Modifier.semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite },
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                CircularProgressIndicator(Modifier.size(24.dp), strokeWidth = 2.dp)
                Text(stringResource(R.string.receipts_adding), style = MaterialTheme.typography.bodyMedium)
            }
        }
        val refused = current?.error?.let { error -> current.fileName?.let { "$it: $error" } ?: error }
        (failure ?: refused)?.let {
            Text(
                it,
                color = MaterialTheme.colorScheme.error,
                style = MaterialTheme.typography.bodySmall,
                modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
            )
        }
        if (receipts.size >= MAX_RECEIPTS) {
            Text(
                stringResource(R.string.receipts_full, MAX_RECEIPTS),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        } else {
            AddReceipt(enabled = !busy && !adding, onPhoto = source.takePhoto, onFile = source.pickFile)
        }
    }

    removing?.let { receipt ->
        ConfirmDialog(
            title = stringResource(R.string.receipts_remove_title),
            text = stringResource(R.string.receipts_remove_text, receipt.fileName),
            confirmLabel = stringResource(R.string.receipts_remove),
            onConfirm = {
                failure = null
                vm.removeReceipt(tx.id, receipt.id) { failure = it }
            },
            onDismiss = { removing = null },
        )
    }
}

@Composable
private fun ReceiptRow(
    receipt: AccountDetailReceipt,
    opening: Boolean,
    enabled: Boolean,
    removeEnabled: Boolean,
    onOpen: () -> Unit,
    onRemove: () -> Unit,
) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Row(
            Modifier.weight(1f).clickable(enabled = enabled, onClick = onOpen).padding(vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            if (opening) {
                CircularProgressIndicator(Modifier.size(24.dp), strokeWidth = 2.dp)
            } else {
                Icon(
                    if (receipt.mimeType.startsWith("image/")) Icons.Outlined.Image else Icons.Outlined.Description,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            Column {
                Text(receipt.fileName, style = MaterialTheme.typography.bodyMedium, maxLines = 1, overflow = TextOverflow.MiddleEllipsis)
                Text(
                    Formatter.formatFileSize(LocalContext.current, receipt.size),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
        IconButton(onClick = onRemove, enabled = removeEnabled) {
            Icon(Icons.Outlined.Close, contentDescription = stringResource(R.string.receipts_remove_file, receipt.fileName))
        }
    }
}

@Composable
private fun AddReceipt(
    enabled: Boolean,
    onPhoto: () -> Unit,
    onFile: () -> Unit,
) {
    var open by remember { mutableStateOf(false) }
    Box {
        OutlinedButton(onClick = { open = true }, enabled = enabled) {
            Icon(Icons.Outlined.AttachFile, contentDescription = null, modifier = Modifier.size(18.dp))
            Text(stringResource(R.string.receipts_add), Modifier.padding(start = 8.dp))
        }
        DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
            DropdownMenuItem(
                text = { Text(stringResource(R.string.receipts_take_photo)) },
                leadingIcon = { Icon(Icons.Outlined.PhotoCamera, contentDescription = null) },
                onClick = {
                    open = false
                    onPhoto()
                },
            )
            DropdownMenuItem(
                text = { Text(stringResource(R.string.receipts_choose_file)) },
                leadingIcon = { Icon(Icons.Outlined.UploadFile, contentDescription = null) },
                onClick = {
                    open = false
                    onFile()
                },
            )
        }
    }
}

private suspend fun downloadReceipt(
    context: Context,
    sdk: KeptSdk,
    transactionId: String,
    receipt: AccountDetailReceipt,
): File {
    val download = sdk.download("payments/$transactionId/receipts/${receipt.id}")
    return withContext(Dispatchers.IO) {
        val dir = File(context.cacheDir, DOCUMENTS_DIR).apply { mkdirs() }
        dir.listFiles { f -> f.name.startsWith(RECEIPT_PREFIX) }?.forEach { it.delete() }
        File(dir, RECEIPT_PREFIX + safeFileName(download.fileName ?: receipt.fileName)).also { it.writeBytes(download.bytes) }
    }
}
