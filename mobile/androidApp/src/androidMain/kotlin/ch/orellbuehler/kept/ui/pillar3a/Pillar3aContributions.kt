package ch.orellbuehler.kept.ui.pillar3a

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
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
import androidx.compose.ui.unit.dp
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.Pillar3aContribution
import ch.orellbuehler.kept.model.Pillar3aOrphan
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.Choice
import ch.orellbuehler.kept.ui.components.ChoiceField
import ch.orellbuehler.kept.ui.components.ListRow
import ch.orellbuehler.kept.ui.components.Pill
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.theme.kept

/** The latest payments that count; all of them, with a year filter, behind "Show all". */
@Composable
internal fun ContributionsCard(
    contributions: List<Pillar3aContribution>,
    onEdit: (Pillar3aContribution) -> Unit,
    onBuyIn: (Pillar3aContribution) -> Unit,
    onDelete: (Pillar3aContribution) -> Unit,
) {
    var showAll by rememberSaveable { mutableStateOf(false) }
    var year by rememberSaveable { mutableStateOf<Int?>(null) }
    val years = contributionYears(contributions)
    val visible = if (showAll) visibleContributions(contributions, year) else contributions.take(CONTRIBUTION_PREVIEW)
    SectionCard(title = stringResource(R.string.pillar3a_contributions), contentPadding = false) {
        if (showAll && years.size > 1) {
            ChoiceField(
                stringResource(R.string.pillar3a_filter_year),
                listOf(Choice("", stringResource(R.string.pillar3a_all_years))) + years.map { Choice(it.toString(), it.toString()) },
                year?.toString().orEmpty(),
                { year = it.toIntOrNull() },
                modifier = Modifier.padding(horizontal = 16.dp),
            )
        }
        if (visible.isEmpty()) Pillar3aHint(stringResource(R.string.pillar3a_no_contributions_text), Modifier.padding(16.dp))
        visible.forEachIndexed { index, contribution ->
            if (index > 0) RowDivider()
            ContributionRow(contribution, onEdit, onBuyIn, onDelete)
        }
        if (contributions.size > CONTRIBUTION_PREVIEW) {
            TextButton(onClick = { showAll = !showAll }, modifier = Modifier.padding(horizontal = 8.dp)) {
                Text(
                    if (showAll) {
                        stringResource(R.string.pillar3a_show_fewer)
                    } else {
                        stringResource(R.string.pillar3a_show_all, contributions.size)
                    },
                )
            }
        }
    }
}

@Composable
private fun ContributionRow(
    contribution: Pillar3aContribution,
    onEdit: (Pillar3aContribution) -> Unit,
    onBuyIn: (Pillar3aContribution) -> Unit,
    onDelete: (Pillar3aContribution) -> Unit,
) {
    val formats = LocalFormats.current
    var menu by remember { mutableStateOf(false) }
    Column {
        ListRow(
            title = formats.date(contribution.date),
            subtitle =
                listOfNotNull(
                    contribution.portfolioName,
                    if (contribution.isDetected) null else stringResource(R.string.pillar3a_source_manual),
                    if (contribution.dateOverridden) {
                        contribution.bookingDate?.let {
                            stringResource(
                                R.string.pillar3a_booked,
                                formats.date(it),
                            )
                        }
                    } else {
                        null
                    },
                    contribution.note,
                ).joinToString(" · "),
            trailing = {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    AmountText(contribution.amount, PILLAR_3A_CURRENCY, fontWeight = FontWeight.Medium)
                    Box {
                        IconButton(onClick = { menu = true }) {
                            Icon(Icons.Outlined.MoreVert, contentDescription = stringResource(R.string.more_actions))
                        }
                        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                            DropdownMenuItem(
                                text = { Text(stringResource(R.string.edit)) },
                                onClick = {
                                    menu = false
                                    onEdit(contribution)
                                },
                            )
                            if (!contribution.isBuyIn) {
                                DropdownMenuItem(
                                    text = { Text(stringResource(R.string.pillar3a_mark_buy_in)) },
                                    onClick = {
                                        menu = false
                                        onBuyIn(contribution)
                                    },
                                )
                            }
                            if (!contribution.isDetected) {
                                DropdownMenuItem(
                                    text = { Text(stringResource(R.string.delete), color = MaterialTheme.colorScheme.error) },
                                    onClick = {
                                        menu = false
                                        onDelete(contribution)
                                    },
                                )
                            } else if (contribution.id != null) {
                                DropdownMenuItem(
                                    text = { Text(stringResource(R.string.pillar3a_reset)) },
                                    onClick = {
                                        menu = false
                                        onDelete(contribution)
                                    },
                                )
                            }
                        }
                    }
                }
            },
        )
        if (contribution.isBuyIn) {
            Pill(
                if (contribution.gapYears.isEmpty()) {
                    stringResource(R.string.pillar3a_buy_in_plain)
                } else {
                    stringResource(R.string.pillar3a_buy_in_for, contribution.gapYears.joinToString(", "))
                },
                modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 8.dp),
                color = MaterialTheme.colorScheme.primary,
            )
        }
        contribution.lateDecemberWarning?.let {
            Pillar3aHint(it, Modifier.padding(start = 16.dp, end = 16.dp, bottom = 8.dp), MaterialTheme.kept.warning)
        }
    }
}

@Composable
internal fun OrphansCard(
    orphans: List<Pillar3aOrphan>,
    onDelete: (Pillar3aOrphan) -> Unit,
) {
    if (orphans.isEmpty()) return
    val formats = LocalFormats.current
    SectionCard(
        title = stringResource(R.string.pillar3a_orphans),
        subtitle = stringResource(R.string.pillar3a_orphans_hint),
        contentPadding = false,
    ) {
        orphans.forEachIndexed { index, orphan ->
            if (index > 0) RowDivider()
            val kind =
                if (orphan.kind == "buy_in") {
                    stringResource(
                        R.string.pillar3a_orphan_buy_in,
                        orphan.gapYears.joinToString(", ").ifEmpty { stringResource(R.string.pillar3a_orphan_no_year) },
                    )
                } else {
                    stringResource(R.string.pillar3a_ordinary)
                }
            ListRow(
                title = orphan.portfolioName,
                subtitle = formats.date(orphan.date) + " · " + kind,
                trailing = { TextButton(onClick = { onDelete(orphan) }) { Text(stringResource(R.string.delete)) } },
            )
        }
    }
}
