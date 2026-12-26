package ch.orellbuehler.kept.ui.dashboard

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material.icons.outlined.VisibilityOff
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import ch.orellbuehler.kept.FormBody
import ch.orellbuehler.kept.KeptException
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.DashboardPage
import ch.orellbuehler.kept.model.load
import ch.orellbuehler.kept.reminders.ReminderScheduler
import ch.orellbuehler.kept.ui.common.LocalRefreshSession
import ch.orellbuehler.kept.ui.common.LocalSession
import ch.orellbuehler.kept.ui.common.LocalShowBlurAmounts
import ch.orellbuehler.kept.ui.common.PageViewModel
import ch.orellbuehler.kept.ui.common.keptViewModel
import ch.orellbuehler.kept.ui.components.PageScaffold
import ch.orellbuehler.kept.ui.components.ScrollColumn
import ch.orellbuehler.kept.ui.nav.Navigator
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

class DashboardViewModel(
    sdk: KeptSdk,
    private val range: MutableStateFlow<String> = MutableStateFlow("12m"),
) : PageViewModel<DashboardPage>(sdk, { it.load("dashboard", mapOf("range" to range.value)) }) {
    val selectedRange: StateFlow<String> = range.asStateFlow()

    fun selectRange(value: String) {
        if (range.value == value) return
        range.value = value
        refresh()
    }

    /** "No new payments" for a stale account; [upToDateMessage] is shown once saved. */
    fun markChecked(
        accountId: String,
        upToDateMessage: String,
    ) = submit("dashboard", "markChecked", FormBody().set("accountId", accountId), showRefusal = true) { message(upToDateMessage) }

    private var savingBlur = false

    /** Hides or shows amounts at once with [show], like the web's header button; a failed save puts them back. */
    fun setBlurAmounts(
        blur: Boolean,
        show: (Boolean) -> Unit,
        onSaved: () -> Unit,
    ) {
        if (savingBlur) return
        savingBlur = true
        show(blur)
        viewModelScope.launch {
            try {
                sdk.setBlurAmounts(blur)
                onSaved()
            } catch (e: KeptException) {
                show(!blur)
                message(e.message.orEmpty())
            } finally {
                savingBlur = false
            }
        }
    }
}

/** The overview: what needs attention, then net worth, this month, upcoming bills and the accounts. */
@Composable
fun DashboardScreen(nav: Navigator) {
    val vm = keptViewModel { DashboardViewModel(it) }
    val state by vm.state.collectAsStateWithLifecycle()
    val range by vm.selectedRange.collectAsStateWithLifecycle()
    val busy by vm.busy.collectAsStateWithLifecycle()
    val session = LocalSession.current
    val showBlur = LocalShowBlurAmounts.current
    val refreshSession = LocalRefreshSession.current
    val context = LocalContext.current
    var chosen by rememberSaveable { mutableStateOf(ShareBasis.SHARE) }
    PageScaffold(
        title = stringResource(R.string.nav_overview),
        state = state,
        onRefresh = vm::refresh,
        events = vm.events,
        actions = {
            if (session != null) {
                val hidden = session.preferences.blurAmounts
                IconButton(
                    onClick = {
                        vm.setBlurAmounts(!hidden, showBlur) {
                            refreshSession()
                            // Scheduled notifications carry the amounts they were written with.
                            ReminderScheduler.syncNow(context)
                        }
                    },
                ) {
                    Icon(
                        if (hidden) Icons.Outlined.VisibilityOff else Icons.Outlined.Visibility,
                        contentDescription =
                            stringResource(
                                if (hidden) R.string.dashboard_show_amounts else R.string.dashboard_hide_amounts,
                            ),
                    )
                }
            }
        },
    ) { page, padding ->
        val dashboard = page.dashboard
        val started = isStarted(dashboard.accounts)
        val basis = if (dashboard.hasShared) chosen else ShareBasis.TOTAL
        ScrollColumn(padding) {
            if (started && dashboard.hasShared) BasisChips(basis) { chosen = it }
            AttentionCard(attentionItems(page, started), nav, busy, vm::markChecked)
            if (started) {
                NetWorthCard(dashboard, basis, range, vm::selectRange, nav)
                MonthCard(dashboard, basis, nav)
                BillsCard(dashboard.bills, nav)
                AccountsCard(dashboard.accounts, basis, nav)
            } else {
                GettingStartedCard(dashboard, nav)
                BillsCard(dashboard.bills, nav)
            }
        }
    }
}

@Composable
private fun BasisChips(
    basis: ShareBasis,
    onBasis: (ShareBasis) -> Unit,
) {
    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        listOf(ShareBasis.SHARE to R.string.dashboard_my_share, ShareBasis.TOTAL to R.string.dashboard_total)
            .forEach { (value, label) ->
                FilterChip(selected = basis == value, onClick = { onBasis(value) }, label = { Text(stringResource(label)) })
            }
    }
}
