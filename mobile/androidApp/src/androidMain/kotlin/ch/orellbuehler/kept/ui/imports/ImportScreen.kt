package ch.orellbuehler.kept.ui.imports

import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AccountBalance
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.FolderOpen
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import ch.orellbuehler.kept.FormBody
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.SessionState
import ch.orellbuehler.kept.model.ImportInbox
import ch.orellbuehler.kept.model.ImportInboxEntry
import ch.orellbuehler.kept.model.ImportPage
import ch.orellbuehler.kept.model.ImportRecent
import ch.orellbuehler.kept.model.load
import ch.orellbuehler.kept.ui.AppViewModel
import ch.orellbuehler.kept.ui.bills.SharedDocument
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.common.PageViewModel
import ch.orellbuehler.kept.ui.common.UiEvent
import ch.orellbuehler.kept.ui.common.keptViewModel
import ch.orellbuehler.kept.ui.components.ChoiceField
import ch.orellbuehler.kept.ui.components.IconBadge
import ch.orellbuehler.kept.ui.components.ListRow
import ch.orellbuehler.kept.ui.components.MessagePane
import ch.orellbuehler.kept.ui.components.PageScaffold
import ch.orellbuehler.kept.ui.components.Pill
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.ScrollColumn
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.components.SectionHeader
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes
import ch.orellbuehler.kept.ui.theme.kept
import kotlinx.coroutines.launch

class ImportViewModel(
    sdk: KeptSdk,
) : PageViewModel<ImportPage>(sdk, { it.load("import") }) {
    /**
     * Sends the file; the page answers with where the flow continues (the mapping or the preview).
     * Without an account the server finds it in the file, or refuses with an error on `accountId`.
     */
    fun upload(
        accountId: String,
        file: ImportFileRead.Ready,
        onRefused: () -> Unit,
    ) {
        submit(
            "import",
            "upload",
            FormBody().set("accountId", accountId.ifEmpty { null }).file("file", file.name, file.type, file.base64),
            reload = false,
            onRefused = { onRefused() },
        )
    }

    fun reviewInbox(entryId: String) {
        submit("import", "reviewInbox", FormBody().set("entryId", entryId), showRefusal = true, reload = false)
    }
}

private const val RECENT_SHOWN = 5

/** Choose a statement file; the server reads it and the preview opens. With [app] it takes a statement another app shared. */
@Composable
fun ImportScreen(
    nav: Navigator,
    app: AppViewModel,
) {
    val vm = keptViewModel { ImportViewModel(it) }
    val state by vm.state.collectAsStateWithLifecycle()
    val busy by vm.busy.collectAsStateWithLifecycle()
    val errors by vm.formErrors.collectAsStateWithLifecycle()
    val pending by app.shared.collectAsStateWithLifecycle()
    var shared by rememberSaveable { mutableStateOf<String?>(null) }
    LaunchedEffect(pending) {
        val statement = app.takeShared { it is SharedDocument.Statement } as SharedDocument.Statement?
        if (statement != null) shared = statement.uri
    }
    PageScaffold(
        title = stringResource(R.string.imports_title),
        state = state,
        onRefresh = vm::refresh,
        onBack = nav::back,
        events = vm.events,
        onEvent = { event -> if (event is UiEvent.Navigate) nav.openWebPath(event.webPath, replace = true) },
    ) { page, padding ->
        ScrollColumn(padding) {
            if (page.accounts.isEmpty()) {
                SectionCard {
                    MessagePane(
                        icon = Icons.Outlined.AccountBalance,
                        title = stringResource(R.string.imports_no_accounts_title),
                        text = stringResource(R.string.imports_no_accounts_text),
                        action = stringResource(R.string.imports_go_accounts),
                        onAction = { nav.open(Routes.ACCOUNTS) },
                        modifier = Modifier.padding(0.dp),
                    )
                }
            } else {
                UploadCard(page, vm, busy, errors, app, shared, onSharedTaken = { shared = null })
            }
            WaitingSection(page.inbox.entries.filter { InboxStatus.fromApi(it.status) == InboxStatus.REVIEW }, busy, vm::reviewInbox)
            RecentSection(page.recentImports, hasAccounts = page.accounts.isNotEmpty(), nav)
            if (page.inbox.enabled) WatchFolderSection(page.inbox)
        }
    }
}

@Composable
private fun UploadCard(
    page: ImportPage,
    vm: ImportViewModel,
    busy: Boolean,
    errors: Map<String, String>,
    app: AppViewModel,
    shared: String?,
    onSharedTaken: () -> Unit,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var chosen by rememberSaveable { mutableStateOf("") }
    var fileUri by rememberSaveable { mutableStateOf<String?>(null) }
    var fileName by rememberSaveable { mutableStateOf("") }
    var fileSize by rememberSaveable { mutableLongStateOf(-1L) }
    var clientError by rememberSaveable { mutableStateOf<String?>(null) }
    var reading by remember { mutableStateOf(false) }
    var fromShare by rememberSaveable { mutableStateOf<String?>(null) }

    val unreadable = stringResource(R.string.imports_file_unreadable)
    val accountId = uploadAccountId(page, chosen)

    fun upload(
        file: PickedFile,
        account: String,
    ) {
        reading = true
        scope.launch {
            try {
                when (val read = readImportFile(context, file)) {
                    is ImportFileRead.Ready ->
                        vm.upload(account, read) {
                            // A shared file waits again when the session is gone.
                            if (file.uri == fromShare && app.state.value !is SessionState.SignedIn) {
                                app.share(SharedDocument.Statement(file.uri))
                            }
                        }
                    ImportFileRead.TooLarge -> clientError = tooLargeText(file.size, context)
                    ImportFileRead.Unreadable -> clientError = unreadable
                }
            } finally {
                reading = false
            }
        }
    }

    fun clear() {
        chosen = ""
        fileUri = null
        fileName = ""
        fileSize = -1
        clientError = null
        vm.clearFormErrors()
    }

    /** Shows the file and sends it at once. */
    suspend fun take(uri: Uri) {
        val picked = describeFile(context, uri)
        clear()
        if (picked == null) {
            clientError = unreadable
            return
        }
        fileUri = picked.uri
        fileName = picked.name
        fileSize = picked.size
        if (picked.size > MAX_IMPORT_BYTES) {
            clientError = tooLargeText(picked.size, context)
        } else {
            upload(picked, uploadAccountId(page, ""))
        }
    }

    LaunchedEffect(shared) {
        if (shared != null) {
            fromShare = shared
            take(Uri.parse(shared))
            onSharedTaken()
        }
    }

    val picker =
        rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
            if (uri != null) scope.launch { take(uri) }
        }

    val working = busy || reading
    val fileError = clientError ?: errors["file"]
    val accountError = errors["accountId"]
    SectionCard {
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            if (fileUri != null) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    IconBadge(Icons.Outlined.Description)
                    Column(Modifier.weight(1f)) {
                        Text(fileName, style = MaterialTheme.typography.bodyLarge, maxLines = 2)
                        if (fileSize >= 0) {
                            Text(
                                formatBytes(fileSize),
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                    IconButton(onClick = ::clear, enabled = !working) {
                        Icon(Icons.Outlined.Close, contentDescription = stringResource(R.string.imports_remove_file))
                    }
                }
            }
            if (fileError != null) Text(fileError, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodyMedium)
            errors["form"]?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodyMedium) }
            if (accountError != null) {
                ChoiceField(
                    label = stringResource(R.string.imports_account),
                    options = accountChoices(page.accounts),
                    selected = accountId,
                    onSelect = { chosen = it },
                    error = accountError,
                    enabled = !working,
                )
            }
            val uri = fileUri
            if (working) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
                    Text(stringResource(R.string.imports_reading, fileName), style = MaterialTheme.typography.bodyMedium)
                }
            } else if (uri != null && clientError == null) {
                Button(
                    onClick = { upload(PickedFile(uri, fileName, fileSize), accountId) },
                    enabled = accountError == null || accountId.isNotEmpty(),
                    modifier = Modifier.fillMaxWidth(),
                ) { Text(stringResource(R.string.imports_continue)) }
            }
            val choose: @Composable () -> Unit = {
                Icon(Icons.Outlined.FolderOpen, contentDescription = null, modifier = Modifier.size(18.dp))
                Text(
                    stringResource(if (fileUri == null) R.string.imports_choose_file else R.string.imports_change_file),
                    modifier = Modifier.padding(start = 8.dp),
                )
            }
            val onChoose = { picker.launch(arrayOf("*/*")) }
            if (fileUri == null) {
                Button(onClick = onChoose, enabled = !working, modifier = Modifier.fillMaxWidth()) { choose() }
                Text(
                    stringResource(R.string.imports_file_hint, MAX_IMPORT_BYTES / (1024 * 1024)),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            } else {
                OutlinedButton(onClick = onChoose, enabled = !working, modifier = Modifier.fillMaxWidth()) { choose() }
            }
        }
    }
}

private fun tooLargeText(
    size: Long,
    context: android.content.Context,
): String = context.getString(R.string.imports_file_too_large, formatBytes(size), MAX_IMPORT_BYTES / (1024 * 1024), SERVER_IMPORT_LIMIT_MB)

/** Files of the watch folder that need a look before they are imported. */
@Composable
private fun WaitingSection(
    entries: List<ImportInboxEntry>,
    busy: Boolean,
    onReview: (String) -> Unit,
) {
    if (entries.isEmpty()) return
    val formats = LocalFormats.current
    SectionHeader(stringResource(R.string.imports_waiting_title))
    SectionCard(contentPadding = false) {
        entries.forEachIndexed { index, entry ->
            if (index > 0) RowDivider()
            ListRow(
                title = entry.fileName,
                subtitle =
                    listOfNotNull(entry.accountName, entry.reason, formatDateTime(entry.updatedAt, formats.locale))
                        .joinToString(" · "),
                trailing = {
                    TextButton(onClick = { onReview(entry.id) }, enabled = !busy) { Text(stringResource(R.string.imports_inbox_review)) }
                },
            )
        }
    }
}

@Composable
private fun RecentSection(
    recent: List<ImportRecent>,
    hasAccounts: Boolean,
    nav: Navigator,
) {
    var showAll by rememberSaveable { mutableStateOf(false) }
    if (recent.isEmpty()) {
        if (hasAccounts) {
            Text(
                stringResource(R.string.imports_recent_empty),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(horizontal = 4.dp),
            )
        }
        return
    }
    SectionHeader(stringResource(R.string.imports_recent_title))
    SectionCard(contentPadding = false) {
        (if (showAll) recent else recent.take(RECENT_SHOWN)).forEachIndexed { index, item ->
            if (index > 0) RowDivider()
            RecentRow(item, nav)
        }
    }
    if (!showAll && recent.size > RECENT_SHOWN) {
        TextButton(onClick = { showAll = true }) {
            Text(stringResource(R.string.imports_show_more, recent.size - RECENT_SHOWN))
        }
    }
}

@Composable
private fun RecentRow(
    item: ImportRecent,
    nav: Navigator,
) {
    val formats = LocalFormats.current
    val counts = importCounts(item.newCount, item.duplicateCount)
    ListRow(
        title = item.fileName,
        subtitle =
            listOfNotNull(
                "${item.accountName} · $counts",
                item.warnings.size
                    .takeIf { it > 0 }
                    ?.let { pluralStringResource(R.plurals.imports_warnings, it, it) },
                formatDateTime(item.createdAt, formats.locale),
            ).joinToString("\n"),
        onClick = { nav.open(Routes.accountImports(item.accountId)) },
        showChevron = true,
    )
}

@Composable
private fun importCounts(
    newCount: Int,
    duplicateCount: Int,
): String {
    val new = stringResource(R.string.imports_counts_new, newCount)
    return if (duplicateCount > 0) "$new, ${stringResource(R.string.imports_counts_there, duplicateCount)}" else new
}

/** The watch folder, folded: how it works, the last check and what it did with its files. */
@Composable
private fun WatchFolderSection(inbox: ImportInbox) {
    val formats = LocalFormats.current
    var open by rememberSaveable { mutableStateOf(false) }
    val handled = inbox.entries.filter { InboxStatus.fromApi(it.status) != InboxStatus.REVIEW }
    val failed = handled.count { InboxStatus.fromApi(it.status) == InboxStatus.FAILED }
    SectionCard(contentPadding = false) {
        ListRow(
            title = stringResource(R.string.imports_inbox_title),
            onClick = { open = !open },
            trailing = {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    if (failed > 0) Pill(stringResource(R.string.imports_inbox_failed_count, failed), color = MaterialTheme.kept.negative)
                    Icon(if (open) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore, contentDescription = null)
                }
            },
        )
        if (open) {
            RowDivider()
            val scan = inbox.lastScan
            val checked =
                if (scan != null) {
                    stringResource(R.string.imports_inbox_last_scan, formatDateTime(scan.at, formats.locale))
                } else {
                    stringResource(R.string.imports_inbox_no_scan)
                }
            Text(
                stringResource(R.string.imports_inbox_text) + " " + checked,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(horizontal = 16.dp, vertical = 12.dp),
            )
            handled.forEach { entry ->
                RowDivider()
                HandledRow(entry)
            }
        }
    }
}

@Composable
private fun HandledRow(entry: ImportInboxEntry) {
    val formats = LocalFormats.current
    val status = InboxStatus.fromApi(entry.status)
    val detail =
        if (status == InboxStatus.IMPORTED) {
            listOfNotNull(entry.accountName, importCounts(entry.newCount ?: 0, entry.duplicateCount ?: 0))
        } else {
            val label = if (status == InboxStatus.FAILED) R.string.imports_inbox_failed else R.string.imports_inbox_duplicate
            listOfNotNull(stringResource(label), entry.accountName, entry.reason)
        }
    ListRow(
        title = entry.fileName,
        subtitle = detail.joinToString(" · ") + "\n" + formatDateTime(entry.updatedAt, formats.locale),
    )
}
