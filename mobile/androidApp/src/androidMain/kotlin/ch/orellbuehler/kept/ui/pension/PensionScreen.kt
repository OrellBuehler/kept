package ch.orellbuehler.kept.ui.pension

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Chair
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.RoundRect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.drawscope.clipPath
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import ch.orellbuehler.kept.FormBody
import ch.orellbuehler.kept.KeptException
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.ApiJson
import ch.orellbuehler.kept.model.PensionCertificate
import ch.orellbuehler.kept.model.PensionPage
import ch.orellbuehler.kept.model.PensionReadResult
import ch.orellbuehler.kept.model.PensionReading
import ch.orellbuehler.kept.model.PensionSaveResult
import ch.orellbuehler.kept.model.load
import ch.orellbuehler.kept.ui.accounts.formatShare
import ch.orellbuehler.kept.ui.bills.UploadPrep
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.common.PageViewModel
import ch.orellbuehler.kept.ui.common.UiEvent
import ch.orellbuehler.kept.ui.common.keptViewModel
import ch.orellbuehler.kept.ui.components.AmountField
import ch.orellbuehler.kept.ui.components.Choice
import ch.orellbuehler.kept.ui.components.ChoiceField
import ch.orellbuehler.kept.ui.components.ConfirmDialog
import ch.orellbuehler.kept.ui.components.MessagePane
import ch.orellbuehler.kept.ui.components.PageScaffold
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.ScrollColumn
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes
import ch.orellbuehler.kept.ui.theme.TABULAR_NUMBERS
import ch.orellbuehler.kept.ui.theme.cardSurface
import ch.orellbuehler.kept.ui.theme.kept
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

private const val PATH = "pension"

/** What became of the document the certificate form is filled in from. */
internal sealed interface CertificateReading {
    data object None : CertificateReading

    data object Running : CertificateReading

    data class Done(
        val found: PensionReading,
    ) : CertificateReading

    data class Failed(
        val message: String,
    ) : CertificateReading
}

class PensionViewModel(
    sdk: KeptSdk,
    private val request: PensionRequest = PensionRequest(),
) : PageViewModel<PensionPage>(
        sdk,
        { source -> request.load { source.load<PensionPage>(PATH, it) } },
        // A copy neither waits for the typing to pause nor counts as loaded.
        fetchCopy = { it.load(PATH, request.query) },
    ) {
    var picked by mutableStateOf(PensionPicked())
        private set

    /** The forms that are open; kept here so that what is typed survives a rotation. */
    var certificateForm by mutableStateOf<CertificateFormValues?>(null)
    var profileForm by mutableStateOf<ProfileFormValues?>(null)

    internal var reading by mutableStateOf<CertificateReading>(CertificateReading.None)
        private set
    private var readJob: Job? = null

    fun pick(
        choice: PensionPicked,
        maxBuyIn: Long?,
    ) {
        picked = choice
        val query = pensionQuery(choice, maxBuyIn)
        if (query != request.query) {
            request.query = query
            refresh()
        }
    }

    fun openCertificate(values: CertificateFormValues) {
        closeForms()
        clearFormErrors()
        certificateForm = values
    }

    /** Also stops the reading: its answer is not for the form that is opened next. */
    fun closeForms() {
        readJob?.cancel()
        reading = CertificateReading.None
        certificateForm = null
        profileForm = null
    }

    /** Fills in the open form with what the server finds in the document; neither keeps it. */
    fun readCertificate(document: UploadPrep.Ready) {
        val before = (reading as? CertificateReading.Done)?.found
        reading = CertificateReading.Running
        readJob?.cancel()
        readJob =
            viewModelScope.launch {
                val body = FormBody().file("file", document.fileName, "application/pdf", document.base64)
                reading =
                    try {
                        val answer = sdk.action(PATH, "readCertificate", body)
                        if (answer.ok) {
                            val found = ApiJson.decodeFromString<PensionReadResult>(answer.json).certificate
                            certificateForm = certificateForm?.filledIn(found, before)
                            CertificateReading.Done(found)
                        } else {
                            CertificateReading.Failed(answer.message.orEmpty())
                        }
                    } catch (e: KeptException) {
                        CertificateReading.Failed(e.message.orEmpty())
                    }
            }
    }

    fun refuseDocument(reason: String) {
        reading = CertificateReading.Failed(reason)
    }

    fun saveCertificate(balanceKeptText: String) {
        val values = certificateForm ?: return
        submit(PATH, "saveCertificate", formBody(values.fields())) {
            if (ApiJson.decodeFromString<PensionSaveResult>(it.json).balanceKept) message(balanceKeptText)
        }
    }

    fun deleteCertificate(id: String) = submit(PATH, "deleteCertificate", FormBody().set("id", id), showRefusal = true)

    fun saveProfile(withTax: Boolean) {
        val values = profileForm ?: return
        submit(PATH, "saveProfile", formBody(values.fields(withTax)))
    }

    private fun formBody(fields: List<Pair<String, String>>): FormBody =
        FormBody().also { body -> fields.forEach { (name, value) -> body.add(name, value) } }
}

/** What the user can expect a month in retirement from AHV, the pension fund and pillar 3a. */
@Composable
fun PensionScreen(nav: Navigator) {
    val vm = keptViewModel { PensionViewModel(it) }
    val state by vm.state.collectAsStateWithLifecycle()
    val busy by vm.busy.collectAsStateWithLifecycle()
    val errors by vm.formErrors.collectAsStateWithLifecycle()
    var deleting by remember { mutableStateOf<PensionCertificate?>(null) }
    val newAccountName = stringResource(R.string.pension_field_fund)
    val balanceKept = stringResource(R.string.pension_balance_kept)
    val formats = LocalFormats.current

    PageScaffold(
        title = stringResource(R.string.pension_title),
        state = state,
        onRefresh = vm::refresh,
        onBack = nav::back,
        events = vm.events,
        onEvent = {
            when (it) {
                UiEvent.Saved -> vm.closeForms()
                is UiEvent.Navigate -> nav.openWebPath(it.webPath, replace = true)
                is UiEvent.Message -> Unit
            }
        },
    ) { page, padding ->
        fun openCertificate(certificate: PensionCertificate?) =
            vm.openCertificate(CertificateFormValues.of(certificate, page, newAccountName))

        fun openProfile() {
            vm.clearFormErrors()
            vm.profileForm = ProfileFormValues.of(page.profile)
        }

        ScrollColumn(padding) {
            if (isEmptyPension(page)) {
                MessagePane(
                    icon = Icons.Outlined.Chair,
                    title = stringResource(R.string.pension_empty_title),
                    text = stringResource(R.string.pension_empty_text),
                    action = stringResource(R.string.pension_add_your_certificate),
                    onAction = { openCertificate(null) },
                )
            } else {
                Text(
                    stringResource(R.string.pension_subtitle),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                AnswerCard(page, onAddCertificate = { openCertificate(null) }, onEditProfile = ::openProfile)
                if (showsWhatIf(page)) WhatIfCard(page, vm.picked) { vm.pick(it, page.scenario.maxBuyIn) }
                if (showsTax(page)) TaxCard(page, onEditProfile = ::openProfile)
                if (page.certificates.isNotEmpty()) {
                    CertificatesCard(
                        page,
                        onAdd = { openCertificate(null) },
                        onEdit = ::openCertificate,
                        onDelete = { deleting = it },
                        onAccount = { nav.open(Routes.account(it)) },
                    )
                }
                YouCard(page, onEdit = ::openProfile)
                if (page.projection != null && !isReached(page)) Assumptions(page)
            }
        }

        vm.certificateForm?.let { values ->
            CertificateSheet(
                page = page,
                values = values,
                onValues = { vm.certificateForm = it },
                reading = vm.reading,
                onRead = vm::readCertificate,
                onUnusable = vm::refuseDocument,
                busy = busy,
                errors = errors,
                onDismiss = vm::closeForms,
                onSubmit = { vm.saveCertificate(balanceKept) },
            )
        }
        vm.profileForm?.let { values ->
            ProfileSheet(
                page = page,
                values = values,
                onValues = { vm.profileForm = it },
                busy = busy,
                errors = errors,
                onDismiss = { vm.profileForm = null },
                onSubmit = { vm.saveProfile(knowsTax(page)) },
            )
        }
    }

    deleting?.let { certificate ->
        ConfirmDialog(
            title = stringResource(R.string.pension_delete_title, certificate.accountName, formats.date(certificate.asOf)),
            text = stringResource(R.string.pension_delete_text),
            confirmLabel = stringResource(R.string.delete),
            onConfirm = { vm.deleteCertificate(certificate.id) },
            onDismiss = { deleting = null },
        )
    }
}

@Composable
internal fun PensionHint(
    text: String,
    modifier: Modifier = Modifier,
) {
    Text(text, modifier, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
}

@Composable
private fun AnswerCard(
    page: PensionPage,
    onAddCertificate: () -> Unit,
    onEditProfile: () -> Unit,
) {
    SectionCard {
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            when (answerOf(page)) {
                PensionAnswer.REACHED -> Text(stringResource(R.string.pension_reached))
                PensionAnswer.ESTIMATE -> Estimate(page, onAddCertificate)
                PensionAnswer.MISSING -> {
                    Text(
                        stringResource(R.string.pension_missing_title),
                        style = MaterialTheme.typography.titleMedium,
                        modifier = Modifier.semantics { heading() },
                    )
                    page.missing
                        .mapNotNull { key -> todoRes(key)?.let { key to it } }
                        .forEachIndexed { index, (key, label) ->
                            Todo(label, first = index == 0, onClick = if (key == "certificate") onAddCertificate else onEditProfile)
                        }
                }
                PensionAnswer.NOTHING -> Text(stringResource(R.string.pension_nothing))
            }
            // Without "What if" the warnings have no other place.
            if (!showsWhatIf(page)) Warnings(page.projection?.warnings.orEmpty())
        }
    }
}

@Composable
private fun Todo(
    label: Int,
    first: Boolean,
    onClick: () -> Unit,
) {
    val text: @Composable () -> Unit = { Text(stringResource(label), textAlign = TextAlign.Center) }
    if (first) {
        Button(onClick = onClick, modifier = Modifier.fillMaxWidth()) { text() }
    } else {
        OutlinedButton(onClick = onClick, modifier = Modifier.fillMaxWidth()) { text() }
    }
}

@Composable
private fun Estimate(
    page: PensionPage,
    onAddCertificate: () -> Unit,
) {
    val projection = page.projection ?: return
    val last = projection.phases.lastOrNull() ?: return
    val formats = LocalFormats.current

    fun francs(value: Long) = formats.money(value, PENSION_CURRENCY, whole = true)

    val several = projection.phases.size > 1
    Column(
        Modifier.semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite },
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        projection.phases.forEach { phase ->
            Text(
                stringResource(R.string.pension_from_age, phase.fromAge, francs(roundToTen(phase.total))),
                style = if (several) MaterialTheme.typography.titleLarge else MaterialTheme.typography.headlineSmall,
                fontWeight = FontWeight.SemiBold,
                modifier = Modifier.semantics { heading() },
            )
        }
        val range =
            rangeOf(last)?.let {
                if (several) {
                    stringResource(R.string.pension_range_from_age, last.fromAge, francs(it.low), francs(it.high))
                } else {
                    stringResource(R.string.pension_range, francs(it.low), francs(it.high))
                }
            }
        Text(
            listOfNotNull(stringResource(R.string.pension_before_tax), range).joinToString(" "),
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        if (hasProblem(page)) {
            Text(
                stringResource(R.string.pension_problem_counted),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.error,
            )
        }
    }

    val parts = partsOf(last)
    val spent = spentOf(page)
    val spoken =
        parts
            .map { stringResource(R.string.pension_bar_part, stringResource(it.source.label), francs(it.amount)) }
            .joinToString(", ")
    val description =
        if (several) {
            stringResource(R.string.pension_bar_description_from, last.fromAge, spoken)
        } else {
            stringResource(R.string.pension_bar_description, spoken)
        }
    // The bar and its legend are one thing to a screen reader.
    Column(
        Modifier.fillMaxWidth().clearAndSetSemantics { contentDescription = description },
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        if (several) PensionHint(stringResource(R.string.pension_by_source_from, last.fromAge))
        StackedBar(parts, barOf(parts, spent?.amount))
        parts.forEach { part ->
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Box(Modifier.size(10.dp).clip(RoundedCornerShape(3.dp)).background(sourceColor(part.source)))
                Text(stringResource(part.source.label), Modifier.weight(1f), style = MaterialTheme.typography.bodyMedium)
                Text(francs(part.amount), style = MaterialTheme.typography.bodyMedium.copy(fontFeatureSettings = TABULAR_NUMBERS))
            }
        }
    }
    if (spent != null) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Box(
                Modifier
                    .padding(
                        horizontal = 4.dp,
                        vertical = 2.dp,
                    ).width(2.dp)
                    .height(16.dp)
                    .background(MaterialTheme.colorScheme.onSurface),
            )
            Text(
                spendingText(spent, ::francs),
                style = MaterialTheme.typography.bodyMedium,
            )
        }
    }
    if (projection.lumpSum > 0) {
        PensionHint(stringResource(R.string.pension_lump_sum_once, francs(roundToHundred(projection.lumpSum))))
    }
    if ("certificate" in page.missing) {
        RowDivider()
        Text(stringResource(R.string.pension_fund_not_included), style = MaterialTheme.typography.bodyMedium)
        Todo(R.string.pension_add_your_certificate, first = true, onClick = onAddCertificate)
    }
}

/** What is spent, then what is missing or left over: one line per phase when there are several. */
@Composable
private fun spendingText(
    spent: PensionSpent,
    francs: (Long) -> String,
): String {
    val several = spent.gaps.size > 1
    val lead = stringResource(spendingRes(spent), francs(spent.amount))
    val gaps =
        spent.gaps.map {
            if (several) {
                stringResource(gapRes(it.kind, true), it.fromAge, francs(it.amount))
            } else {
                stringResource(gapRes(it.kind, false), francs(it.amount))
            }
        }
    return (listOf(lead) + gaps).joinToString(if (several) "\n" else " ")
}

@Composable
private fun sourceColor(source: PensionSource): Color {
    // The web's chart colours.
    val charts = MaterialTheme.kept.charts
    return when (source) {
        PensionSource.AHV -> charts[1]
        PensionSource.PENSION_FUND -> charts[0]
        PensionSource.LUMP_SUM -> charts[3]
        PensionSource.PILLAR_3A -> charts[2]
    }
}

@Composable
private fun StackedBar(
    parts: List<PensionPart>,
    bar: PensionBar,
) {
    val colors = parts.map { sourceColor(it.source) }
    val track = MaterialTheme.colorScheme.surfaceVariant
    val separator = MaterialTheme.cardSurface
    val mark = MaterialTheme.colorScheme.onSurface
    Canvas(Modifier.fillMaxWidth().height(24.dp)) {
        val top = 4.dp.toPx()
        val area = Size(size.width, 16.dp.toPx())
        val line = 2.dp.toPx()
        val shape = Path().apply { addRoundRect(RoundRect(Rect(Offset(0f, top), area), CornerRadius(area.height / 2))) }
        clipPath(shape) {
            drawRect(track, Offset(0f, top), area)
            var x = 0f
            bar.widths.forEachIndexed { index, share ->
                val width = share * size.width
                drawRect(colors[index], Offset(x, top), Size(width, area.height))
                if (index > 0) drawRect(separator, Offset(x, top), Size(line, area.height))
                x += width
            }
        }
        bar.marker?.let {
            val left = (it * size.width - line / 2).coerceIn(0f, size.width - line)
            drawRoundRect(mark, Offset(left, 0f), Size(line, size.height), CornerRadius(line / 2))
        }
    }
}

@Composable
private fun Warnings(codes: List<String>) {
    codes.mapNotNull(::warningRes).forEach { PensionHint(stringResource(it)) }
}

@Composable
private fun WhatIfCard(
    page: PensionPage,
    picked: PensionPicked,
    onPick: (PensionPicked) -> Unit,
) {
    val formats = LocalFormats.current
    val choice = choiceOf(picked, page)
    SectionCard(title = stringResource(R.string.pension_what_if)) {
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            if (page.ages.size > 1) {
                ChoiceField(
                    label = stringResource(R.string.pension_retirement_age),
                    options = page.ages.map { Choice(it.toString(), it.toString()) },
                    selected = choice.age.toString(),
                    onSelect = { onPick(picked.copy(age = it.toInt())) },
                )
            }
            if (showsLumpSum(page)) {
                val nothing = stringResource(R.string.pension_lump_sum_nothing)
                ChoiceField(
                    label = stringResource(R.string.pension_lump_sum),
                    options = lumpOptions(choice.lumpBps).map { Choice(it.toString(), if (it == 0) nothing else formatShare(it)) },
                    selected = choice.lumpBps.toString(),
                    onSelect = { onPick(picked.copy(lumpBps = it.toInt())) },
                )
                if (choice.lumpBps > 0) PensionHint(stringResource(R.string.pension_lump_sum_hint))
            }
            page.scenario.maxBuyIn?.let { max ->
                val buyIn = parseBuyIn(choice.buyIn, max)
                AmountField(
                    label = stringResource(R.string.pension_buy_in),
                    value = choice.buyIn,
                    onValueChange = { onPick(picked.copy(buyIn = it)) },
                    error = buyIn.error?.let { stringResource(it) },
                    hint =
                        stringResource(
                            if (buyIn.capped) R.string.pension_buy_in_capped else R.string.pension_buy_in_up_to,
                            formats.money(max, PENSION_CURRENCY),
                        ),
                    currency = PENSION_CURRENCY,
                    placeholder = "0",
                )
            }
            earlyNoteRes(page)?.let { PensionHint(stringResource(it)) }
            Warnings(page.projection?.warnings.orEmpty())
            // Below the fields, so that it does not move them when it appears while typing.
            if (isChanged(choice)) {
                TextButton(onClick = { onPick(DEFAULT_PICK) }) { Text(stringResource(R.string.pension_reset)) }
            }
        }
    }
}
