package ch.orellbuehler.kept.ui.forecast

import androidx.compose.foundation.layout.Box
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.TrendingUp
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.ArrowDropDown
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.FloatingActionButton
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.res.stringResource
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import ch.orellbuehler.kept.FormBody
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.ForecastPage
import ch.orellbuehler.kept.model.ForecastPlanned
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

private const val PATH = "forecast"

class ForecastViewModel(
    sdk: KeptSdk,
    private val days: MutableStateFlow<Int?> = MutableStateFlow(null),
) : PageViewModel<ForecastPage>(sdk, { sdk ->
        sdk.load(PATH, days.value?.let { mapOf("days" to it.toString()) } ?: emptyMap())
    }) {
    fun selectDays(value: Int) {
        if (days.value == value) return
        days.value = value
        refresh()
    }

    fun savePlanned(
        id: String?,
        fields: Map<String, String?>,
    ) = submit(PATH, if (id == null) "createPlanned" else "updatePlanned", fields.toFormBody())

    fun deletePlanned(id: String) = submit(PATH, "deletePlanned", FormBody().set("id", id), showRefusal = true)

    fun saveSettings(fields: Map<String, String?>) = submit(PATH, "saveSettings", fields.toFormBody())
}

private sealed interface ForecastSheet {
    data object Closed : ForecastSheet

    data class Planned(
        val item: ForecastPlanned?,
    ) : ForecastSheet

    data class Account(
        val accountId: String,
    ) : ForecastSheet

    data class Settings(
        val accountId: String,
        val asPayer: Boolean = false,
    ) : ForecastSheet
}

/** Whether the money lasts, what is coming up, and the accounts. */
@Composable
fun ForecastScreen(nav: Navigator) {
    val vm = keptViewModel { ForecastViewModel(it) }
    val state by vm.state.collectAsStateWithLifecycle()
    val busy by vm.busy.collectAsStateWithLifecycle()
    val errors by vm.formErrors.collectAsStateWithLifecycle()
    var sheet by remember { mutableStateOf<ForecastSheet>(ForecastSheet.Closed) }
    var deleting by remember { mutableStateOf<ForecastPlanned?>(null) }
    val page = (state as? Load.Ready)?.value
    val open = { next: ForecastSheet ->
        vm.clearFormErrors()
        sheet = next
    }

    PageScaffold(
        title = stringResource(R.string.forecast_title),
        state = state,
        onRefresh = vm::refresh,
        onBack = nav::back,
        events = vm.events,
        onEvent = {
            when (it) {
                UiEvent.Saved -> sheet = ForecastSheet.Closed
                is UiEvent.Navigate -> nav.openWebPath(it.webPath, replace = true)
                is UiEvent.Message -> Unit
            }
        },
        actions = {
            if (page != null && page.forecast.accounts.isNotEmpty()) HorizonMenu(page.days, page.horizons, vm::selectDays)
        },
        floatingActionButton = {
            if (page != null && page.forecast.accounts.isNotEmpty()) {
                FloatingActionButton(onClick = { open(ForecastSheet.Planned(null)) }) {
                    Icon(Icons.Outlined.Add, contentDescription = stringResource(R.string.forecast_add_planned))
                }
            }
        },
    ) { data, padding ->
        val forecast = data.forecast
        val names = forecast.accounts.associate { it.accountId to it.name }
        ScrollColumn(padding) {
            if (forecast.accounts.isEmpty()) {
                MessagePane(
                    icon = Icons.AutoMirrored.Outlined.TrendingUp,
                    title = stringResource(R.string.forecast_empty_title),
                    text = stringResource(R.string.forecast_empty_text),
                    action = stringResource(R.string.forecast_go_accounts),
                    onAction = { nav.open(Routes.ACCOUNTS) },
                )
            } else {
                AnswerCard(answer(data), forecast.to, data.days, nav) { open(ForecastSheet.Settings(it, asPayer = true)) }
            }
            if (forecast.accounts.isNotEmpty() || data.planned.isNotEmpty()) {
                ComingUpCard(
                    comingUp(forecast.items, data.planned),
                    names,
                    data.days,
                    forecast.to,
                    nav,
                    onEdit = { open(ForecastSheet.Planned(it)) },
                    onDelete = { deleting = it },
                )
            }
            if (forecast.accounts.isNotEmpty()) {
                AccountsCard(accountGroups(forecast)) { open(ForecastSheet.Account(it)) }
            }
        }
        when (val current = sheet) {
            ForecastSheet.Closed -> Unit
            is ForecastSheet.Planned ->
                PlannedSheet(
                    item = current.item,
                    today = data.today,
                    accounts = forecast.accounts,
                    busy = busy,
                    errors = errors,
                    onDismiss = { sheet = ForecastSheet.Closed },
                    onSubmit = { vm.savePlanned(current.item?.id, it) },
                )
            is ForecastSheet.Account ->
                forecast.accounts.firstOrNull { it.accountId == current.accountId }?.let { account ->
                    AccountSheet(
                        account = account,
                        to = forecast.to,
                        onDismiss = { sheet = ForecastSheet.Closed },
                        onSettings = { open(ForecastSheet.Settings(account.accountId)) },
                        onOpenAccount = {
                            sheet = ForecastSheet.Closed
                            nav.open(Routes.account(account.accountId))
                        },
                    )
                }
            is ForecastSheet.Settings ->
                forecast.accounts.firstOrNull { it.accountId == current.accountId }?.let { account ->
                    SettingsSheet(
                        account = account,
                        settings = data.settings.firstOrNull { it.accountId == account.accountId },
                        asPayer = current.asPayer,
                        busy = busy,
                        errors = errors,
                        onDismiss = { sheet = ForecastSheet.Closed },
                        onSubmit = vm::saveSettings,
                    )
                }
        }
    }

    deleting?.let { item ->
        ConfirmDialog(
            title = stringResource(R.string.forecast_delete_title, item.label),
            text = stringResource(R.string.forecast_delete_text),
            confirmLabel = stringResource(R.string.delete),
            onConfirm = { vm.deletePlanned(item.id) },
            onDismiss = { deleting = null },
        )
    }
}

/** How far ahead to look. */
@Composable
private fun HorizonMenu(
    days: Int,
    horizons: List<Int>,
    onDays: (Int) -> Unit,
) {
    var open by remember { mutableStateOf(false) }
    Box {
        TextButton(onClick = { open = true }) {
            Text(stringResource(R.string.forecast_horizon, days))
            Icon(Icons.Outlined.ArrowDropDown, contentDescription = null)
        }
        DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
            horizons.forEach { horizon ->
                DropdownMenuItem(
                    text = { Text(stringResource(R.string.forecast_horizon, horizon)) },
                    onClick = {
                        open = false
                        onDays(horizon)
                    },
                )
            }
        }
    }
}
