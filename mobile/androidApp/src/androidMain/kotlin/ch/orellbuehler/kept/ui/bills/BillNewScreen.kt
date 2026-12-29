package ch.orellbuehler.kept.ui.bills

import android.net.Uri
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.selection.selectable
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.EditNote
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.PhotoCamera
import androidx.compose.material.icons.outlined.QrCodeScanner
import androidx.compose.material.icons.outlined.UploadFile
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import ch.orellbuehler.kept.FormBody
import ch.orellbuehler.kept.KeptErrorKind
import ch.orellbuehler.kept.KeptException
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.BillCodeResult
import ch.orellbuehler.kept.model.BillNewPage
import ch.orellbuehler.kept.model.BillSlipOption
import ch.orellbuehler.kept.model.decodePage
import ch.orellbuehler.kept.model.load
import ch.orellbuehler.kept.ui.AppViewModel
import ch.orellbuehler.kept.ui.common.LocalSession
import ch.orellbuehler.kept.ui.common.PageViewModel
import ch.orellbuehler.kept.ui.common.UiEvent
import ch.orellbuehler.kept.ui.common.keptViewModel
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.PageScaffold
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.ScrollColumn
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.theme.kept
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

class BillNewViewModel(
    sdk: KeptSdk,
    private val document: MutableStateFlow<String?> = MutableStateFlow(null),
    private val slip: MutableStateFlow<Int?> = MutableStateFlow(null),
) : PageViewModel<BillNewPage>(sdk, { it.load("bills/new", newBillQuery(document.value, slip.value)) }) {
    fun openDocument(id: String) {
        document.value = id
        slip.value = null
        refresh()
    }

    fun selectSlip(number: Int) {
        slip.value = number
        refresh()
    }

    fun upload(prep: UploadPrep.Ready) {
        submit(
            "bills/new",
            "upload",
            FormBody().file("file", prep.fileName, "application/pdf", prep.base64),
            reload = false,
        )
    }

    fun create(
        values: BillFormValues,
        documentId: String?,
    ) {
        val form = FormBody()
        values.fields().forEach { (name, value) -> form.set(name, value) }
        form.set("documentId", documentId)
        submit("bills/new", "create", form, reload = false)
    }

    fun notify(text: String) = message(text)

    private val mutableCode = MutableStateFlow(BillCodeReading())

    /** What became of the QR code the camera read. */
    val code: StateFlow<BillCodeReading> = mutableCode.asStateFlow()

    fun clearCodeError() {
        mutableCode.update { it.copy(error = null) }
    }

    /** Has the server read the text of a QR code. A server that does not know how yet answers 404: [outdated] says so. */
    fun readCode(
        payload: String,
        outdated: String,
    ) {
        if (mutableCode.value.reading) return
        mutableCode.value = BillCodeReading(reading = true)
        viewModelScope.launch {
            mutableCode.value =
                try {
                    BillCodeReading(result = decodePage<BillCodeResult>(sdk.endpoint("bills/read-code", jsonBody = readCodeBody(payload))))
                } catch (e: KeptException) {
                    BillCodeReading(error = if (e.kind == KeptErrorKind.NOT_FOUND) outdated else e.message.orEmpty())
                }
        }
    }

    private val mutableReading = MutableStateFlow(false)

    /** True while a file another app shared is being read. */
    val reading: StateFlow<Boolean> = mutableReading.asStateFlow()

    /** Reads a shared file in the view model, so that turning the phone does not start over. */
    fun receive(
        read: suspend () -> UploadPrep,
        onRead: (UploadPrep) -> Unit,
    ) {
        mutableReading.value = true
        viewModelScope.launch {
            try {
                onRead(read())
            } finally {
                mutableReading.value = false
            }
        }
    }
}

data class BillCodeReading(
    val reading: Boolean = false,
    val error: String? = null,
    val result: BillCodeResult? = null,
)

/**
 * Adds a bill: first an optional QR code or document that pre-fills the form, then the form itself.
 * With [documentId] it starts from a document the server already has; with [app] it takes a file another app shared.
 */
@Composable
fun BillNewScreen(
    nav: Navigator,
    documentId: String? = null,
    app: AppViewModel? = null,
) {
    val vm = keptViewModel { BillNewViewModel(it, MutableStateFlow(documentId)) }
    val state by vm.state.collectAsStateWithLifecycle()
    val busy by vm.busy.collectAsStateWithLifecycle()
    val errors by vm.formErrors.collectAsStateWithLifecycle()
    val reading by vm.reading.collectAsStateWithLifecycle()
    var scanning by rememberSaveable { mutableStateOf(false) }
    if (app != null) SharedFile(app, vm)
    if (scanning) {
        val outdated = stringResource(R.string.bills_scan_update_server)
        BillCodeScanner(
            onCode = {
                scanning = false
                vm.readCode(it, outdated)
            },
            onClose = { scanning = false },
        )
        return
    }
    PageScaffold(
        title = stringResource(R.string.bills_new_title),
        state = state,
        onRefresh = vm::refresh,
        onBack = nav::back,
        events = vm.events,
        onEvent = { event ->
            if (event is UiEvent.Navigate) {
                val document = documentIdOfRedirect(event.webPath)
                if (document != null) vm.openDocument(document) else nav.openWebPath(event.webPath, replace = true)
            }
        },
    ) { page, padding ->
        ScrollColumn(padding) {
            if (reading) Reading()
            NewBillContent(
                page,
                vm,
                busy || reading,
                errors,
                onScan = {
                    vm.clearCodeError()
                    scanning = true
                },
            )
        }
    }
}

@Composable
private fun SharedFile(
    app: AppViewModel,
    vm: BillNewViewModel,
) {
    val shared by app.shared.collectAsStateWithLifecycle()
    val context = LocalContext.current.applicationContext
    val messages = uploadMessages()
    val several = stringResource(R.string.bills_share_several)
    val unsupported = stringResource(R.string.share_not_supported)
    LaunchedEffect(shared) {
        val wanted = { it: SharedDocument -> it !is SharedDocument.File && it !is SharedDocument.Statement }
        when (val document = if (shared != null) app.takeShared(wanted) else null) {
            is SharedDocument.Bill ->
                vm.receive({ prepareUpload(context, Uri.parse(document.uri)) }) { prep -> vm.take(prep, messages) }
            SharedDocument.Several -> vm.notify(several)
            SharedDocument.NotSupported -> vm.notify(unsupported)
            is SharedDocument.File, is SharedDocument.Statement, null -> Unit
        }
    }
}

private class UploadMessages(
    val tooLarge: String,
    val notSupported: String,
    val unreadable: String,
    val noCamera: String,
)

@Composable
private fun uploadMessages() =
    UploadMessages(
        stringResource(R.string.bills_upload_too_large),
        stringResource(R.string.bills_upload_not_supported),
        stringResource(R.string.bills_upload_unreadable),
        stringResource(R.string.bills_upload_no_camera),
    )

private fun BillNewViewModel.take(
    prep: UploadPrep,
    messages: UploadMessages,
) {
    when (prep) {
        is UploadPrep.Ready -> upload(prep)
        UploadPrep.TooLarge -> notify(messages.tooLarge)
        UploadPrep.NotSupported -> notify(messages.notSupported)
        UploadPrep.Unreadable -> notify(messages.unreadable)
        UploadPrep.NoCamera -> notify(messages.noCamera)
    }
}

@Composable
private fun Reading(text: String = stringResource(R.string.bills_new_reading)) {
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        CircularProgressIndicator(Modifier.size(24.dp), strokeWidth = 2.dp)
        Text(text)
    }
}

@Composable
private fun NewBillContent(
    page: BillNewPage,
    vm: BillNewViewModel,
    busy: Boolean,
    errors: Map<String, String>,
    onScan: () -> Unit,
) {
    var manual by rememberSaveable { mutableStateOf(false) }
    val code by vm.code.collectAsStateWithLifecycle()
    val scanned = code.result
    if (page.documentId == null && scanned == null && !manual) {
        ScanStep(code, busy, onScan)
        UploadStep(vm, busy || code.reading, errors, onManual = { manual = true })
        return
    }
    val currency = LocalSession.current?.preferences?.defaultCurrency ?: "CHF"
    val selected = page.slips.firstOrNull { it.selected }?.number
    val form =
        rememberBillFormState(
            "${page.documentId}:$selected:${scanned != null}",
        ) { draftToFormValues(scanned?.draft ?: page.draft, currency) }
    val extraction = scanned?.extraction ?: page.extraction
    when (extraction?.source) {
        "qr" ->
            Banner(
                stringResource(R.string.bills_new_from_qr),
                stringResource(R.string.bills_new_from_qr_text),
                MaterialTheme.kept.positive,
                true,
            )
        "text" ->
            Banner(
                stringResource(R.string.bills_new_from_text),
                stringResource(R.string.bills_new_from_text_text),
                MaterialTheme.kept.warning,
                false,
            )
        "none" -> Banner(stringResource(R.string.bills_new_nothing), stringResource(R.string.bills_new_nothing_text), null, null)
    }
    warningsBesidesSlips(extraction?.warnings.orEmpty(), page.slips.size).forEach { warning ->
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Icon(Icons.Outlined.WarningAmber, contentDescription = null, tint = MaterialTheme.kept.warning, modifier = Modifier.size(18.dp))
            HintText(warning)
        }
    }
    if (page.slips.size > 1) SlipPicker(page.slips, vm::selectSlip)
    SectionCard {
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            BillFormFields(form, page.accounts, errors)
            billFormError(errors)?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodyMedium) }
            Button(
                onClick = { vm.create(form.values, page.documentId) },
                enabled = !busy,
                modifier = Modifier.fillMaxWidth().height(48.dp),
            ) {
                if (busy) {
                    CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp, color = MaterialTheme.colorScheme.onPrimary)
                } else {
                    Text(stringResource(R.string.bills_new_save))
                }
            }
        }
    }
    if (page.documentId != null) HintText(stringResource(R.string.bills_new_attached))
}

/** The camera reads the QR code of a paper bill; nothing is uploaded. */
@Composable
private fun ScanStep(
    code: BillCodeReading,
    busy: Boolean,
    onScan: () -> Unit,
) {
    if (!LocalContext.current.hasCamera()) return
    SectionCard(title = stringResource(R.string.bills_scan_title), subtitle = stringResource(R.string.bills_scan_text)) {
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            if (code.reading) Reading(stringResource(R.string.bills_scan_reading))
            code.error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            Button(onClick = onScan, enabled = !busy && !code.reading, modifier = Modifier.fillMaxWidth()) {
                Icon(Icons.Outlined.QrCodeScanner, contentDescription = null, modifier = Modifier.size(18.dp))
                Text(stringResource(R.string.bills_scan_code), modifier = Modifier.padding(start = 8.dp))
            }
        }
    }
}

@Composable
private fun UploadStep(
    vm: BillNewViewModel,
    busy: Boolean,
    errors: Map<String, String>,
    onManual: () -> Unit,
) {
    val messages = uploadMessages()
    val source = rememberDocumentSource { prep -> vm.take(prep, messages) }
    val working = busy || source.reading
    SectionCard(title = stringResource(R.string.bills_new_upload_title), subtitle = stringResource(R.string.bills_new_upload_text)) {
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            if (working) Reading()
            (errors["file"] ?: errors["form"])?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            Button(onClick = source.pickFile, enabled = !working, modifier = Modifier.fillMaxWidth()) {
                Icon(Icons.Outlined.UploadFile, contentDescription = null, modifier = Modifier.size(18.dp))
                Text(stringResource(R.string.bills_choose_file), modifier = Modifier.padding(start = 8.dp))
            }
            OutlinedButton(onClick = source.takePhoto, enabled = !working, modifier = Modifier.fillMaxWidth()) {
                Icon(Icons.Outlined.PhotoCamera, contentDescription = null, modifier = Modifier.size(18.dp))
                Text(stringResource(R.string.bills_take_photo), modifier = Modifier.padding(start = 8.dp))
            }
            HintText(stringResource(R.string.bills_new_ebill_hint))
            OutlinedButton(onClick = onManual, enabled = !working, modifier = Modifier.fillMaxWidth()) {
                Icon(Icons.Outlined.EditNote, contentDescription = null, modifier = Modifier.size(18.dp))
                Text(stringResource(R.string.bills_enter_manually), modifier = Modifier.padding(start = 8.dp))
            }
        }
    }
}

@Composable
private fun SlipPicker(
    slips: List<BillSlipOption>,
    onSelect: (Int) -> Unit,
) {
    SectionCard(
        title = pluralStringResource(R.plurals.bills_slips_title, slips.size, slips.size),
        subtitle = stringResource(R.string.bills_slips_text),
        contentPadding = false,
    ) {
        slips.forEachIndexed { index, slip ->
            if (index > 0) RowDivider()
            Row(
                Modifier
                    .fillMaxWidth()
                    .selectable(selected = slip.selected, role = Role.RadioButton) { onSelect(slip.number) }
                    .padding(horizontal = 16.dp, vertical = 12.dp),
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                RadioButton(selected = slip.selected, onClick = null)
                Column(Modifier.weight(1f)) {
                    if (slip.amount == null) {
                        Text(stringResource(R.string.bills_slip_no_amount), style = MaterialTheme.typography.titleSmall)
                    } else {
                        AmountText(slip.amount, slip.currency, style = MaterialTheme.typography.titleSmall)
                    }
                    HintText(
                        listOfNotNull(
                            stringResource(R.string.bills_slip_page, slip.page),
                            slip.creditorName,
                            slip.message,
                        ).joinToString(" · "),
                    )
                    slip.reference?.let {
                        Text(
                            formatReference(it),
                            style = MaterialTheme.typography.bodySmall,
                            fontFamily = FontFamily.Monospace,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
                if (slip.billId != null) HintText(stringResource(R.string.bills_slip_added))
            }
        }
    }
}

@Composable
private fun Banner(
    title: String,
    text: String,
    tint: androidx.compose.ui.graphics.Color?,
    success: Boolean?,
) {
    SectionCard {
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Icon(
                when (success) {
                    true -> Icons.Outlined.CheckCircle
                    false -> Icons.Outlined.WarningAmber
                    null -> Icons.Outlined.Info
                },
                contentDescription = null,
                tint = tint ?: MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Column {
                Text(title, style = MaterialTheme.typography.titleSmall)
                HintText(text)
            }
        }
    }
}
