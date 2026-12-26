package ch.orellbuehler.kept.ui.settings

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.widget.Toast
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.size
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import ch.orellbuehler.kept.FormBody
import ch.orellbuehler.kept.KeptException
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.CalendarLink
import ch.orellbuehler.kept.model.CalendarPage
import ch.orellbuehler.kept.model.CreatedCalendarLink
import ch.orellbuehler.kept.model.decodePage
import ch.orellbuehler.kept.model.load
import ch.orellbuehler.kept.ui.bills.copyToClipboard
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.common.PageViewModel
import ch.orellbuehler.kept.ui.common.UiEvent
import ch.orellbuehler.kept.ui.common.keptViewModel
import ch.orellbuehler.kept.ui.components.ConfirmDialog
import ch.orellbuehler.kept.ui.components.FormSheet
import ch.orellbuehler.kept.ui.components.FormTextField
import ch.orellbuehler.kept.ui.components.ListRow
import ch.orellbuehler.kept.ui.components.PageScaffold
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.ScrollColumn
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.components.SwitchRow
import ch.orellbuehler.kept.ui.imports.formatDateTime
import ch.orellbuehler.kept.ui.nav.Navigator
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

private const val PATH = "settings/calendar"

class CalendarViewModel(
    sdk: KeptSdk,
) : PageViewModel<CalendarPage>(sdk, { it.load(PATH) }) {
    private val mutableCreated = MutableStateFlow<CreatedCalendarLink?>(null)

    /** The new address, held in memory only until its sheet is closed. */
    val created: StateFlow<CreatedCalendarLink?> = mutableCreated.asStateFlow()

    fun create(
        name: String,
        showAmounts: Boolean,
        onCreated: () -> Unit,
    ) = submit(PATH, "create", FormBody().set("name", name).check("showAmounts", showAmounts)) { result ->
        try {
            mutableCreated.value = decodePage<CreatedCalendarLink>(result.json)
        } catch (e: KeptException) {
            message(e.message.orEmpty())
        }
        onCreated()
    }

    fun update(
        id: String,
        name: String,
        showAmounts: Boolean,
    ) = submit(PATH, "update", FormBody().set("id", id).set("name", name).check("showAmounts", showAmounts))

    fun remove(id: String) = submit(PATH, "remove", FormBody().set("id", id), showRefusal = true)

    fun forgetAddress() {
        mutableCreated.value = null
    }

    fun notify(text: String) = message(text)
}

/** The links under which a calendar app can read when bills are due. */
@Composable
fun CalendarScreen(nav: Navigator) {
    val vm = keptViewModel { CalendarViewModel(it) }
    val state by vm.state.collectAsStateWithLifecycle()
    val busy by vm.busy.collectAsStateWithLifecycle()
    val errors by vm.formErrors.collectAsStateWithLifecycle()
    val created by vm.created.collectAsStateWithLifecycle()
    var editing by remember { mutableStateOf<CalendarLink?>(null) }

    PageScaffold(
        title = stringResource(R.string.calendar_title),
        state = state,
        onRefresh = vm::refresh,
        onBack = nav::back,
        events = vm.events,
        onEvent = {
            when (it) {
                UiEvent.Saved -> editing = null
                is UiEvent.Navigate -> nav.openWebPath(it.webPath, replace = true)
                is UiEvent.Message -> Unit
            }
        },
    ) { page, padding ->
        ScrollColumn(padding) {
            Text(stringResource(R.string.calendar_intro), style = MaterialTheme.typography.bodyMedium)
            if (page.links.isNotEmpty()) {
                SectionCard(title = stringResource(R.string.calendar_links), contentPadding = false) {
                    page.links.forEachIndexed { index, link ->
                        if (index > 0) RowDivider()
                        LinkRow(link) {
                            vm.clearFormErrors()
                            editing = link
                        }
                    }
                }
            }
            if (page.links.size >= page.max) {
                Text(
                    stringResource(R.string.calendar_full, page.max),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            } else {
                NewLink(busy, if (editing == null) errors else emptyMap(), vm::create)
            }
        }
        editing?.let { link ->
            LinkSheet(
                link = link,
                busy = busy,
                errors = errors,
                onDismiss = {
                    editing = null
                    vm.clearFormErrors()
                },
                onSubmit = { name, showAmounts -> vm.update(link.id, name, showAmounts) },
                onRemove = { vm.remove(link.id) },
            )
        }
    }
    created?.let { AddressShown(it, vm::forgetAddress, vm::notify) }
}

@Composable
private fun LinkRow(
    link: CalendarLink,
    onEdit: () -> Unit,
) {
    val locale = LocalFormats.current.locale
    val used =
        link.lastUsedAt?.let { stringResource(R.string.calendar_used, formatDateTime(it, locale)) }
            ?: stringResource(R.string.calendar_not_used)
    val amounts = if (link.showAmounts) stringResource(R.string.calendar_shows_amounts) else null
    ListRow(title = link.name, subtitle = listOfNotNull(amounts, used).joinToString(" · "), onClick = onEdit, showChevron = true)
}

@Composable
private fun AmountsSwitch(
    checked: Boolean,
    onChange: (Boolean) -> Unit,
) {
    SwitchRow(
        title = stringResource(R.string.calendar_show_amounts),
        subtitle = stringResource(R.string.calendar_show_amounts_hint),
        checked = checked,
        onCheckedChange = onChange,
    )
}

@Composable
private fun NameField(
    value: String,
    onChange: (String) -> Unit,
    error: String?,
) {
    FormTextField(
        label = stringResource(R.string.calendar_name),
        value = value,
        onValueChange = { onChange(it.take(64)) },
        error = error,
        capitalization = KeyboardCapitalization.Sentences,
    )
}

@Composable
private fun NewLink(
    busy: Boolean,
    errors: Map<String, String>,
    onCreate: (name: String, showAmounts: Boolean, onCreated: () -> Unit) -> Unit,
) {
    val suggestion = stringResource(R.string.calendar_suggested_name)
    var name by rememberSaveable { mutableStateOf(suggestion) }
    var showAmounts by rememberSaveable { mutableStateOf(false) }
    SectionCard(title = stringResource(R.string.calendar_new)) {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            NameField(name, { name = it }, errors["name"])
            AmountsSwitch(showAmounts) { showAmounts = it }
            errors["form"]?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            Button(
                onClick = {
                    onCreate(name, showAmounts) {
                        name = suggestion
                        showAmounts = false
                    }
                },
                enabled = !busy,
                modifier = Modifier.fillMaxWidth(),
            ) {
                if (busy) {
                    CircularProgressIndicator(
                        Modifier.size(20.dp),
                        strokeWidth = 2.dp,
                    )
                } else {
                    Text(stringResource(R.string.calendar_create))
                }
            }
        }
    }
}

@Composable
private fun LinkSheet(
    link: CalendarLink,
    busy: Boolean,
    errors: Map<String, String>,
    onDismiss: () -> Unit,
    onSubmit: (name: String, showAmounts: Boolean) -> Unit,
    onRemove: () -> Unit,
) {
    var name by rememberSaveable { mutableStateOf(link.name) }
    var showAmounts by rememberSaveable { mutableStateOf(link.showAmounts) }
    var removing by rememberSaveable { mutableStateOf(false) }
    FormSheet(
        title = stringResource(R.string.calendar_edit),
        onDismiss = onDismiss,
        onSubmit = { onSubmit(name, showAmounts) },
        busy = busy,
        error = errors["form"],
    ) {
        Text(stringResource(R.string.calendar_edit_hint), style = MaterialTheme.typography.bodySmall)
        NameField(name, { name = it }, errors["name"])
        AmountsSwitch(showAmounts) { showAmounts = it }
        TextButton(onClick = { removing = true }, enabled = !busy) {
            Text(stringResource(R.string.calendar_remove), color = MaterialTheme.colorScheme.error)
        }
    }
    if (removing) {
        ConfirmDialog(
            title = stringResource(R.string.calendar_remove_title, link.name),
            text = stringResource(R.string.calendar_remove_text),
            confirmLabel = stringResource(R.string.calendar_remove),
            onConfirm = onRemove,
            onDismiss = { removing = false },
        )
    }
}

/** False when no installed app takes the intent. */
private fun start(
    context: Context,
    intent: Intent,
): Boolean =
    try {
        context.startActivity(intent)
        true
    } catch (e: ActivityNotFoundException) {
        false
    }

/** The one time the address is shown: how to add it, copy, share. */
@Composable
private fun AddressShown(
    created: CreatedCalendarLink,
    onDismiss: () -> Unit,
    notify: (String) -> Unit,
) {
    val context = LocalContext.current
    val webcal = webcalAddress(created.url)
    val open =
        remember(webcal) {
            webcal
                ?.let { Intent(Intent.ACTION_VIEW, Uri.parse(it)) }
                ?.takeIf { it.resolveActivity(context.packageManager) != null }
        }
    val label = stringResource(R.string.calendar_address)
    val copied = stringResource(R.string.calendar_copied)
    val noApp = stringResource(R.string.calendar_no_app)
    FormSheet(
        title = label,
        onDismiss = onDismiss,
        onSubmit = {
            copyToClipboard(context, label, created.url, sensitive = true)
            // From Android 13 on the system says so itself.
            if (Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) Toast.makeText(context, copied, Toast.LENGTH_SHORT).show()
        },
        busy = false,
        submitLabel = stringResource(R.string.calendar_copy),
    ) {
        Text(stringResource(R.string.calendar_once), color = MaterialTheme.colorScheme.error)
        Text(created.url, style = MaterialTheme.typography.bodySmall, fontFamily = FontFamily.Monospace)
        if (created.localOnly) Text(stringResource(R.string.calendar_local_only))
        if (created.url.startsWith("http://")) Text(stringResource(R.string.calendar_insecure))
        Text(stringResource(R.string.calendar_google_title), style = MaterialTheme.typography.titleSmall)
        Text(stringResource(R.string.calendar_google_steps), style = MaterialTheme.typography.bodyMedium)
        OutlinedButton(
            onClick = {
                val send = Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, created.url)
                if (!start(context, Intent.createChooser(send, label))) notify(noApp)
            },
            modifier = Modifier.fillMaxWidth(),
        ) { Text(stringResource(R.string.calendar_share)) }
        if (open != null) {
            OutlinedButton(
                onClick = { if (!start(context, open)) notify(noApp) },
                modifier = Modifier.fillMaxWidth(),
            ) { Text(stringResource(R.string.calendar_open)) }
        }
    }
}
