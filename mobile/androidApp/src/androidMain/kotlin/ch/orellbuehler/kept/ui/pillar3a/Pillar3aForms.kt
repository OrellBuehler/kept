package ch.orellbuehler.kept.ui.pillar3a

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import ch.orellbuehler.kept.KeptException
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.Pillar3aBuyInCheck
import ch.orellbuehler.kept.model.Pillar3aContribution
import ch.orellbuehler.kept.model.Pillar3aGap
import ch.orellbuehler.kept.model.Pillar3aPage
import ch.orellbuehler.kept.model.Pillar3aYear
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.components.AmountField
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.Choice
import ch.orellbuehler.kept.ui.components.ChoiceField
import ch.orellbuehler.kept.ui.components.DateField
import ch.orellbuehler.kept.ui.components.FormSheet
import ch.orellbuehler.kept.ui.components.FormTextField
import ch.orellbuehler.kept.ui.theme.kept
import kotlinx.coroutines.delay

@Composable
internal fun YearSheet(
    row: Pillar3aYear,
    busy: Boolean,
    errors: Map<String, String>,
    onDismiss: () -> Unit,
    onSubmit: (YearFormValues) -> Unit,
) {
    val initial = remember(row.year) { YearFormValues.of(row) }
    var deduction by rememberSaveable(row.year) { mutableStateOf(initial.deduction) }
    var income by rememberSaveable(row.year) { mutableStateOf(initial.earnedIncome) }
    FormSheet(
        title = stringResource(R.string.pillar3a_year_title, row.year),
        onDismiss = onDismiss,
        onSubmit = { onSubmit(YearFormValues(deduction, income)) },
        busy = busy,
        error = errors["form"] ?: errors["year"],
    ) {
        if (row.settingInherited) Pillar3aHint(stringResource(R.string.pillar3a_inherited))
        ChoiceField(
            stringResource(R.string.pillar3a_deduction),
            deductions.map { Choice(it, deductionLabel(it)) },
            deduction,
            { deduction = it },
            error = errors["deduction"],
        )
        if (deduction == "large") {
            AmountField(
                stringResource(R.string.pillar3a_earned_income),
                income,
                { income = it },
                error = errors["earnedIncome"],
            )
        }
    }
}

@Composable
internal fun ContributionSheet(
    key: Int,
    page: Pillar3aPage,
    editing: Pillar3aContribution?,
    presetKind: String?,
    vm: Pillar3aViewModel,
    busy: Boolean,
    errors: Map<String, String>,
    onDismiss: () -> Unit,
    onSubmit: (ContributionFormValues) -> Unit,
) {
    val portfolios = page.overview.portfolios
    val initial =
        remember(key) {
            ContributionFormValues.of(editing, presetKind, portfolios.firstOrNull()?.portfolioId.orEmpty(), page.today)
        }
    var portfolioId by rememberSaveable(key) { mutableStateOf(initial.portfolioId) }
    var amount by rememberSaveable(key) { mutableStateOf(initial.amount) }
    var date by rememberSaveable(key) { mutableStateOf(initial.date) }
    var kind by rememberSaveable(key) { mutableStateOf(initial.kind) }
    var years by rememberSaveable(key) { mutableStateOf(initial.gapYears.sorted().joinToString(",")) }
    var note by rememberSaveable(key) { mutableStateOf(initial.note) }
    val selected = years.split(",").mapNotNull { it.toIntOrNull() }.toSet()
    val values = ContributionFormValues(portfolioId, amount, date, kind, selected, note)
    val detected = editing?.isDetected == true
    val candidates = gapCandidates(page.overview.gaps, editing)

    FormSheet(
        title = stringResource(if (editing == null) R.string.pillar3a_add_contribution else R.string.pillar3a_edit_contribution),
        onDismiss = onDismiss,
        onSubmit = { onSubmit(values) },
        busy = busy,
        error = errors["form"] ?: errors["transactionId"] ?: errors["contributionId"],
        submitLabel = stringResource(if (editing == null) R.string.pillar3a_add_contribution else R.string.save),
    ) {
        Pillar3aHint(stringResource(if (detected) R.string.pillar3a_form_detected else R.string.pillar3a_form_manual))
        if (detected && editing != null) {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Text(editing.portfolioName, Modifier.weight(1f), color = MaterialTheme.colorScheme.onSurfaceVariant)
                AmountText(editing.amount, PILLAR_3A_CURRENCY, style = MaterialTheme.typography.titleSmall)
            }
        } else {
            ChoiceField(
                stringResource(R.string.pillar3a_portfolio),
                portfolios.map { Choice(it.portfolioId, "${it.name} · ${it.accountName}") },
                portfolioId,
                { portfolioId = it },
                error = errors["portfolioId"],
            )
            AmountField(stringResource(R.string.pillar3a_amount), amount, { amount = it }, error = errors["amount"])
        }
        DateField(stringResource(R.string.pillar3a_credit_date), date, { date = it }, error = errors["date"])
        Pillar3aHint(stringResource(R.string.pillar3a_credit_date_hint))
        ChoiceField(
            stringResource(R.string.pillar3a_type),
            listOf(
                Choice("ordinary", stringResource(R.string.pillar3a_ordinary)),
                Choice("buy_in", stringResource(R.string.pillar3a_buy_in)),
            ),
            kind,
            { kind = it },
            error = errors["kind"],
        )
        if (kind == "buy_in") {
            GapYearsSection(candidates, selected, errors["gapYears"]) { year, on ->
                years = (if (on) selected + year else selected - year).sorted().joinToString(",")
            }
            BuyInCheck(vm, values, editing)
        }
        FormTextField(stringResource(R.string.pillar3a_note), note, { note = it.take(1000) }, error = errors["note"])
    }
}

@Composable
private fun GapYearsSection(
    candidates: List<Pillar3aGap>,
    selected: Set<Int>,
    error: String?,
    onToggle: (Int, Boolean) -> Unit,
) {
    val formats = LocalFormats.current
    Column {
        Text(stringResource(R.string.pillar3a_gap_years), style = MaterialTheme.typography.labelLarge)
        if (candidates.isEmpty()) Pillar3aHint(stringResource(R.string.pillar3a_no_gap_years))
        candidates.forEach { gap ->
            Row(
                Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Checkbox(checked = gap.year in selected, onCheckedChange = { onToggle(gap.year, it) })
                Text(gap.year.toString())
                Pillar3aHint(
                    stringResource(R.string.pillar3a_gap_amount, formats.money(gap.gap, PILLAR_3A_CURRENCY)),
                    Modifier.padding(start = 8.dp),
                )
            }
        }
        if (error != null) Text(error, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
    }
}

/** The live preview of the buy-in rules, debounced like the web's. */
@Composable
private fun BuyInCheck(
    vm: Pillar3aViewModel,
    values: ContributionFormValues,
    editing: Pillar3aContribution?,
) {
    val query = buyInCheckQuery(values, editing)
    var result by remember { mutableStateOf<Pillar3aBuyInCheck?>(null) }
    var checking by remember { mutableStateOf(false) }
    var failed by remember { mutableStateOf(false) }
    LaunchedEffect(query) {
        result = null
        failed = false
        if (query == null) return@LaunchedEffect
        delay(300)
        checking = true
        try {
            result = vm.checkBuyIn(query)
        } catch (e: KeptException) {
            failed = true
        } finally {
            checking = false
        }
    }
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        if (checking) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                CircularProgressIndicator(Modifier.size(12.dp), strokeWidth = 1.5.dp)
                Pillar3aHint(stringResource(R.string.pillar3a_checking))
            }
        }
        if (failed) {
            Text(
                stringResource(R.string.pillar3a_check_failed),
                color = MaterialTheme.colorScheme.error,
                style = MaterialTheme.typography.bodySmall,
            )
        }
        result?.errors?.forEach { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
        result?.warnings?.forEach { Pillar3aHint(it, color = MaterialTheme.kept.warning) }
    }
}
