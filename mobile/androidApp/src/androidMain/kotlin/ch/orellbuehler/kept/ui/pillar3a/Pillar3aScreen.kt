package ch.orellbuehler.kept.ui.pillar3a

import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Savings
import androidx.compose.material3.FloatingActionButton
import androidx.compose.material3.Icon
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.res.stringResource
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import ch.orellbuehler.kept.FormBody
import ch.orellbuehler.kept.KeptErrorKind
import ch.orellbuehler.kept.KeptException
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.ApiJson
import ch.orellbuehler.kept.model.Pillar3aBuyInCheck
import ch.orellbuehler.kept.model.Pillar3aContribution
import ch.orellbuehler.kept.model.Pillar3aOrphan
import ch.orellbuehler.kept.model.Pillar3aPage
import ch.orellbuehler.kept.model.Pillar3aSaveResult
import ch.orellbuehler.kept.model.load
import ch.orellbuehler.kept.ui.common.Load
import ch.orellbuehler.kept.ui.common.PageViewModel
import ch.orellbuehler.kept.ui.common.UiEvent
import ch.orellbuehler.kept.ui.common.keptViewModel
import ch.orellbuehler.kept.ui.components.ConfirmDialog
import ch.orellbuehler.kept.ui.components.MessagePane
import ch.orellbuehler.kept.ui.components.PageScaffold
import ch.orellbuehler.kept.ui.components.ScrollColumn
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.serialization.SerializationException

class Pillar3aViewModel(
    sdk: KeptSdk,
) : PageViewModel<Pillar3aPage>(sdk, { it.load("pillar-3a") }) {
    private val path = "pillar-3a"

    private val mutableSaved = MutableStateFlow(0)

    /** Counts saved forms: a change closes the sheet that is open. */
    val saved: StateFlow<Int> = mutableSaved.asStateFlow()

    private fun form(fields: List<Pair<String, String>>): FormBody = FormBody().also { body -> fields.forEach { (k, v) -> body.set(k, v) } }

    fun setYear(
        year: Int,
        values: YearFormValues,
    ) = submit(path, "setYear", form(values.fields(year))) { mutableSaved.value++ }

    fun saveContribution(
        editing: Pillar3aContribution?,
        values: ContributionFormValues,
    ) {
        submit(
            path,
            if (editing == null) "addContribution" else "updateContribution",
            form(values.fields(editing)),
        ) { result ->
            runCatching { ApiJson.decodeFromString<Pillar3aSaveResult>(result.json) }
                .getOrNull()
                ?.warnings
                ?.forEach { message(it) }
            mutableSaved.value++
        }
    }

    fun delete(contribution: Pillar3aContribution) {
        val fields = deleteFields(contribution) ?: return
        submit(path, "deleteContribution", form(fields), showRefusal = true)
    }

    fun deleteOrphan(orphan: Pillar3aOrphan) =
        submit(path, "deleteContribution", FormBody().set("contributionId", orphan.id), showRefusal = true)

    /** The live buy-in check; null when the server finds the input incomplete, an exception when the check cannot be made. */
    suspend fun checkBuyIn(query: Map<String, String>): Pillar3aBuyInCheck? =
        try {
            ApiJson.decodeFromString<Pillar3aBuyInCheck>(sdk.endpoint("pillar-3a/buy-in-check", query))
        } catch (e: KeptException) {
            if (e.kind == KeptErrorKind.REJECTED) null else throw e
        } catch (e: SerializationException) {
            throw KeptException(KeptErrorKind.SERVER, e.javaClass.simpleName)
        }
}

/** This year first, then the value, the contributions and, folded, the performance and earlier years. */
@Composable
fun Pillar3aScreen(nav: Navigator) {
    val vm = keptViewModel { Pillar3aViewModel(it) }
    val state by vm.state.collectAsStateWithLifecycle()
    val busy by vm.busy.collectAsStateWithLifecycle()
    val errors by vm.formErrors.collectAsStateWithLifecycle()
    val saved by vm.saved.collectAsStateWithLifecycle()
    val page = (state as? Load.Ready)?.value

    var yearOpen by rememberSaveable { mutableStateOf<Int?>(null) }
    var contributionOpen by rememberSaveable { mutableStateOf(false) }
    var editingKey by rememberSaveable { mutableStateOf<String?>(null) }
    var presetKind by rememberSaveable { mutableStateOf<String?>(null) }
    var formKey by rememberSaveable { mutableIntStateOf(0) }
    var deleting by remember { mutableStateOf<Pillar3aContribution?>(null) }
    var deletingOrphan by remember { mutableStateOf<Pillar3aOrphan?>(null) }

    LaunchedEffect(saved) {
        if (saved > 0) {
            yearOpen = null
            contributionOpen = false
        }
    }

    fun openContribution(
        key: String?,
        preset: String?,
    ) {
        vm.clearFormErrors()
        editingKey = key
        presetKind = preset
        formKey++
        contributionOpen = true
    }

    fun editYear(year: Int) {
        vm.clearFormErrors()
        yearOpen = year
    }

    PageScaffold(
        title = stringResource(R.string.more_pillar3a),
        state = state,
        onRefresh = vm::refresh,
        onBack = nav::back,
        events = vm.events,
        onEvent = { if (it is UiEvent.Navigate) nav.openWebPath(it.webPath, replace = true) },
        floatingActionButton = {
            if (page != null && page.overview.portfolios.isNotEmpty()) {
                FloatingActionButton(onClick = { openContribution(null, null) }) {
                    Icon(Icons.Outlined.Add, contentDescription = stringResource(R.string.pillar3a_add_contribution))
                }
            }
        },
    ) { data, padding ->
        if (data.accounts.isEmpty()) {
            MessagePane(
                icon = Icons.Outlined.Savings,
                title = stringResource(R.string.pillar3a_empty_title),
                text = stringResource(R.string.pillar3a_empty_text),
                action = stringResource(R.string.pillar3a_go_to_accounts),
                onAction = { nav.open(Routes.ACCOUNTS) },
            )
        } else {
            ScrollColumn(padding) {
                data.currentYear?.let { row ->
                    ThisYearCard(row, data.today, buyIn = data.pastYears.filter { it.buyInEligible }, onLimit = { editYear(row.year) })
                }
                OrphansCard(data.overview.orphanAnnotations, onDelete = { deletingOrphan = it })
                ValueCard(data, nav)
                if (data.overview.portfolios.isNotEmpty()) {
                    ContributionsCard(
                        data.contributions,
                        onEdit = { openContribution(it.key, null) },
                        onBuyIn = { openContribution(it.key, "buy_in") },
                        onDelete = { deleting = it },
                    )
                    PerformanceCard(data)
                }
                PastYearsCard(data.pastYears, onLimit = ::editYear)
            }
        }
    }

    val year = page?.overview?.years?.firstOrNull { it.year == yearOpen }
    if (page != null && year != null) {
        YearSheet(year, busy, errors, onDismiss = { yearOpen = null }, onSubmit = { vm.setYear(year.year, it) })
    }
    if (page != null && contributionOpen) {
        val editing = page.contributions.firstOrNull { it.key == editingKey }
        ContributionSheet(
            key = formKey,
            page = page,
            editing = editing,
            presetKind = presetKind,
            vm = vm,
            busy = busy,
            errors = errors,
            onDismiss = { contributionOpen = false },
            onSubmit = { vm.saveContribution(editing, it) },
        )
    }
    deleting?.let { contribution ->
        val reset = contribution.isDetected
        ConfirmDialog(
            title = stringResource(if (reset) R.string.pillar3a_reset_title else R.string.pillar3a_delete_title),
            text = stringResource(if (reset) R.string.pillar3a_reset_text else R.string.pillar3a_delete_text),
            confirmLabel = stringResource(if (reset) R.string.pillar3a_reset else R.string.delete),
            destructive = !reset,
            onConfirm = { vm.delete(contribution) },
            onDismiss = { deleting = null },
        )
    }
    deletingOrphan?.let { orphan ->
        ConfirmDialog(
            title = stringResource(R.string.pillar3a_orphan_delete_title),
            text = stringResource(R.string.pillar3a_orphan_delete_text),
            confirmLabel = stringResource(R.string.delete),
            onConfirm = { vm.deleteOrphan(orphan) },
            onDismiss = { deletingOrphan = null },
        )
    }
}
