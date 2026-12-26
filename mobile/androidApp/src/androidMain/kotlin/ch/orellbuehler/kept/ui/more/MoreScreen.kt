package ch.orellbuehler.kept.ui.more

import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ShowChart
import androidx.compose.material.icons.automirrored.outlined.TrendingUp
import androidx.compose.material.icons.outlined.Balance
import androidx.compose.material.icons.outlined.Chair
import androidx.compose.material.icons.outlined.DateRange
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.FileUpload
import androidx.compose.material.icons.outlined.Flag
import androidx.compose.material.icons.outlined.Lock
import androidx.compose.material.icons.outlined.Repeat
import androidx.compose.material.icons.outlined.Savings
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.stringResource
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.ui.common.Load
import ch.orellbuehler.kept.ui.components.IconBadge
import ch.orellbuehler.kept.ui.components.ListRow
import ch.orellbuehler.kept.ui.components.PageScaffold
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.ScrollColumn
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes

private data class Entry(
    val route: String,
    val label: Int,
    val icon: ImageVector,
)

private class Group(
    val title: Int?,
    vararg val entries: Entry,
)

private val groups =
    listOf(
        Group(
            null,
            Entry(Routes.BUDGETS, R.string.nav_budgets, Icons.Outlined.Savings),
            Entry(Routes.IMPORT, R.string.more_import, Icons.Outlined.FileUpload),
        ),
        Group(
            R.string.more_planning,
            Entry(Routes.FORECAST, R.string.more_forecast, Icons.AutoMirrored.Outlined.TrendingUp),
            Entry(Routes.RECURRING, R.string.more_recurring, Icons.Outlined.Repeat),
        ),
        Group(
            R.string.more_wealth,
            Entry(Routes.GOALS, R.string.goals_title, Icons.Outlined.Flag),
            Entry(Routes.INVESTMENTS, R.string.more_investments, Icons.AutoMirrored.Outlined.ShowChart),
            Entry(Routes.PILLAR_3A, R.string.more_pillar3a, Icons.Outlined.Lock),
            Entry(Routes.PENSION, R.string.more_pension, Icons.Outlined.Chair),
        ),
        Group(
            R.string.more_year_end,
            Entry(Routes.TAXES, R.string.more_taxes, Icons.Outlined.Balance),
            Entry(Routes.REVIEW, R.string.more_review, Icons.Outlined.DateRange),
            Entry(Routes.REPORTS, R.string.more_reports, Icons.Outlined.Description),
        ),
        Group(
            null,
            Entry(Routes.SETTINGS, R.string.more_settings, Icons.Outlined.Settings),
        ),
    )

/** Everything that has no tab of its own. */
@Composable
fun MoreScreen(nav: Navigator) {
    PageScaffold(title = stringResource(R.string.nav_more), state = Load.Ready(Unit), onRefresh = {}) { _, padding ->
        ScrollColumn(padding) {
            groups.forEach { group ->
                SectionCard(title = group.title?.let { stringResource(it) }, contentPadding = false) {
                    group.entries.forEachIndexed { index, entry ->
                        if (index > 0) RowDivider()
                        ListRow(
                            title = stringResource(entry.label),
                            leading = { IconBadge(entry.icon) },
                            onClick = { nav.open(entry.route) },
                            showChevron = true,
                        )
                    }
                }
            }
        }
    }
}
