package ch.orellbuehler.kept.ui.taxes

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Undo
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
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
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.TaxDeductionLine
import ch.orellbuehler.kept.model.TaxDeductionMapping
import ch.orellbuehler.kept.model.TaxPillar3a
import ch.orellbuehler.kept.model.TaxYearPage
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.FoldRow
import ch.orellbuehler.kept.ui.components.ListRow
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes

@Composable
internal fun DeductionsTab(
    data: TaxYearPage,
    vm: TaxYearViewModel,
    nav: Navigator,
) {
    val summary = data.deductions
    val formats = LocalFormats.current
    var toggled by rememberSaveable { mutableStateOf(emptyList<String>()) }
    var excludedOpen by rememberSaveable { mutableStateOf(false) }
    var mappingOpen by rememberSaveable { mutableStateOf<Boolean?>(null) }
    val mixed =
        summary.totals
            .map { it.currency }
            .distinct()
            .size > 1
    SectionCard(
        title = stringResource(R.string.taxes_deductions_title, summary.year),
        subtitle = stringResource(R.string.taxes_deductions_hint),
        contentPadding = false,
    ) {
        if (summary.totals.isEmpty()) {
            TaxHint(stringResource(R.string.taxes_no_deductions_text, summary.year), Modifier.padding(16.dp))
        }
        summary.totals.forEachIndexed { index, group ->
            val key = group.type + group.currency
            // Open where a year was set by hand, until the user opens or closes it.
            val open = group.lines.any { it.explicitYear } != key in toggled
            if (index > 0) RowDivider()
            val label = deductionLabel(group.type)
            FoldRow(
                if (mixed) "$label (${group.currency})" else label,
                open,
                { toggled = if (key in toggled) toggled - key else toggled + key },
                trailing = { AmountText(group.total, group.currency, fontWeight = FontWeight.SemiBold) },
            )
            if (group.type == "pillar_3a" && group.currency == "CHF") {
                data.pillar3a?.let { Pillar3aNote(it, nav) }
            }
            if (open) {
                group.lines.forEach { line ->
                    DeductionLineRow(line, listOfNotNull(line.label, yearSetNote(line)).joinToString(" · ")) {
                        line.transactionId?.let { id ->
                            IconButton(onClick = { vm.exclude(id) }) {
                                Icon(Icons.Outlined.Close, contentDescription = stringResource(R.string.taxes_exclude))
                            }
                        }
                    }
                }
            }
        }
        data.pillar3a?.let { p3a ->
            if (summary.totals.none { it.type == "pillar_3a" && it.currency == "CHF" }) {
                RowDivider()
                Text(
                    stringResource(R.string.taxes_p3a_nothing, summary.year),
                    Modifier.padding(horizontal = 16.dp, vertical = 12.dp),
                    style = MaterialTheme.typography.bodyMedium,
                )
                Pillar3aNote(p3a, nav)
            }
        }
        if (summary.excluded.isNotEmpty()) {
            RowDivider()
            FoldRow(
                stringResource(R.string.taxes_left_out, summary.excluded.size),
                excludedOpen,
                { excludedOpen = !excludedOpen },
            )
            if (excludedOpen) {
                summary.excluded.forEach { line ->
                    DeductionLineRow(line, listOfNotNull(line.label, line.type?.let { deductionLabel(it) }).joinToString(" · ")) {
                        line.transactionId?.let { id ->
                            IconButton(onClick = { vm.include(id) }) {
                                Icon(Icons.Outlined.Undo, contentDescription = stringResource(R.string.taxes_include))
                            }
                        }
                    }
                }
            }
        }
    }
    val showMapping = mappingOpen ?: summary.totals.isEmpty()
    SectionCard(contentPadding = false) {
        FoldRow(stringResource(R.string.taxes_mapping), showMapping, { mappingOpen = !showMapping })
        if (showMapping) {
            TaxHint(stringResource(R.string.taxes_mapping_hint), Modifier.padding(horizontal = 16.dp, vertical = 8.dp))
            if (data.deductionMappings.isEmpty()) {
                Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    TaxHint(stringResource(R.string.taxes_no_categories_text))
                    OutlinedButton(onClick = { nav.open(Routes.SETTINGS_CATEGORIES) }) {
                        Text(stringResource(R.string.taxes_open_categories))
                    }
                }
            }
            data.deductionMappings.forEach { mapping ->
                RowDivider()
                MappingRow(mapping, onSelect = { vm.setDeduction(mapping.categoryId, it) })
            }
        }
    }
}

@Composable
private fun yearSetNote(line: TaxDeductionLine): String? =
    if (line.explicitYear) stringResource(R.string.taxes_deduction_year_set) else null

@Composable
private fun Pillar3aNote(
    p3a: TaxPillar3a,
    nav: Navigator,
) {
    val formats = LocalFormats.current

    fun francs(value: Long) = formats.money(value, "CHF")

    Column(Modifier.padding(horizontal = 16.dp).padding(bottom = 8.dp)) {
        val limit =
            p3a.limit?.let {
                stringResource(if (p3a.limitUnconfirmed) R.string.taxes_p3a_limit_estimate else R.string.taxes_p3a_limit, francs(it))
            }
        TaxHint(
            listOfNotNull(
                limit,
                stringResource(R.string.taxes_p3a_ordinary, francs(p3a.ordinary)),
                if (p3a.buyIn != 0L) stringResource(R.string.taxes_p3a_buy_in, francs(p3a.buyIn)) else null,
                if (p3a.excluded != 0L) stringResource(R.string.taxes_p3a_excluded, francs(p3a.excluded)) else null,
            ).joinToString(" · "),
        )
        TextButton(onClick = { nav.open(Routes.PILLAR_3A) }, contentPadding = PaddingValues(0.dp)) {
            Text(stringResource(R.string.taxes_p3a_open))
        }
    }
}

@Composable
private fun DeductionLineRow(
    line: TaxDeductionLine,
    note: String,
    action: @Composable () -> Unit,
) {
    val formats = LocalFormats.current
    ListRow(
        title = formats.date(line.date),
        subtitle = note,
        modifier = Modifier.padding(start = 16.dp),
        trailing = {
            Row(verticalAlignment = Alignment.CenterVertically) {
                AmountText(line.amount, line.currency)
                action()
            }
        },
    )
}

@Composable
private fun MappingRow(
    mapping: TaxDeductionMapping,
    onSelect: (String) -> Unit,
) {
    var open by remember { mutableStateOf(false) }
    val inherited = mappingIsInherited(mapping)
    val noneLabel =
        if (inherited) {
            stringResource(R.string.taxes_inherited, deductionLabel(mapping.effective.orEmpty()))
        } else {
            stringResource(R.string.taxes_not_a_deduction)
        }
    val current = mapping.own?.let { deductionLabel(it) } ?: noneLabel
    ListRow(
        title = mapping.name,
        modifier = Modifier.padding(start = if (mapping.parentId != null) 16.dp else 0.dp),
        trailing = {
            Box {
                TextButton(onClick = { open = true }) { Text(current, maxLines = 1, overflow = TextOverflow.Ellipsis) }
                DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
                    mappingChoices().forEach { type ->
                        DropdownMenuItem(
                            text = { Text(if (type.isEmpty()) noneLabel else deductionLabel(type)) },
                            onClick = {
                                open = false
                                if (type != (mapping.own ?: "")) onSelect(type)
                            },
                        )
                    }
                }
            }
        },
    )
}
