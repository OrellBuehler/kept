package ch.orellbuehler.kept.ui.investments

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.QueryStats
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExtendedFloatingActionButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import ch.orellbuehler.kept.FormBody
import ch.orellbuehler.kept.KeptException
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.ApiJson
import ch.orellbuehler.kept.model.InvestmentGroup
import ch.orellbuehler.kept.model.InvestmentTotal
import ch.orellbuehler.kept.model.InvestmentsPage
import ch.orellbuehler.kept.model.InvestmentsTradeAccount
import ch.orellbuehler.kept.model.SecurityItem
import ch.orellbuehler.kept.model.SecurityLookupResult
import ch.orellbuehler.kept.model.SecurityMatch
import ch.orellbuehler.kept.model.load
import ch.orellbuehler.kept.ui.common.Load
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.common.PageViewModel
import ch.orellbuehler.kept.ui.common.UiEvent
import ch.orellbuehler.kept.ui.common.keptViewModel
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.AmountTone
import ch.orellbuehler.kept.ui.components.ConfirmDialog
import ch.orellbuehler.kept.ui.components.FoldRow
import ch.orellbuehler.kept.ui.components.ListRow
import ch.orellbuehler.kept.ui.components.MessagePane
import ch.orellbuehler.kept.ui.components.PageScaffold
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.ScrollColumn
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

/** Which security's price history the page loads (`prices`), and whether all of it (`all=1`). */
data class PriceQuery(
    val securityId: String? = null,
    val all: Boolean = false,
) {
    fun params(): Map<String, String> =
        buildMap {
            if (securityId != null) {
                put("prices", securityId)
                if (all) put("all", "1")
            }
        }
}

sealed interface LookupState {
    data object Idle : LookupState

    data object Searching : LookupState

    data class Failed(
        val message: String,
    ) : LookupState

    data class Results(
        val matches: List<SecurityMatch>,
    ) : LookupState
}

class InvestmentsViewModel(
    sdk: KeptSdk,
    private val query: MutableStateFlow<PriceQuery> = MutableStateFlow(PriceQuery()),
) : PageViewModel<InvestmentsPage>(sdk, { it.load("investments", query.value.params()) }) {
    private val path = "investments"

    val priceQuery: StateFlow<PriceQuery> = query.asStateFlow()

    private val mutableLookup = MutableStateFlow<LookupState>(LookupState.Idle)
    val lookup: StateFlow<LookupState> = mutableLookup.asStateFlow()

    private val mutableSecuritySaved = MutableStateFlow(0)

    /** Counts saved security forms: a change closes the form sheet. */
    val securitySaved: StateFlow<Int> = mutableSecuritySaved.asStateFlow()

    private val mutablePriceSaved = MutableStateFlow(0)

    /** Counts saved prices: a change clears the price field. */
    val priceSaved: StateFlow<Int> = mutablePriceSaved.asStateFlow()

    fun showPrices(securityId: String?) {
        query.value = PriceQuery(securityId)
        clearFormErrors()
        if (securityId != null) refresh()
    }

    fun showAllPrices() {
        query.value = query.value.copy(all = true)
        refresh()
    }

    fun clearLookup() {
        mutableLookup.value = LookupState.Idle
    }

    fun search(text: String) {
        if (!canSearch(text) || mutableLookup.value == LookupState.Searching) return
        mutableLookup.value = LookupState.Searching
        viewModelScope.launch {
            mutableLookup.value =
                try {
                    val result = sdk.action(path, "lookup", FormBody().set("q", text.trim()))
                    if (result.ok) {
                        LookupState.Results(ApiJson.decodeFromString<SecurityLookupResult>(result.json).matches)
                    } else {
                        LookupState.Failed(result.message.orEmpty())
                    }
                } catch (e: KeptException) {
                    LookupState.Failed(e.message.orEmpty())
                } catch (e: kotlinx.serialization.SerializationException) {
                    LookupState.Failed(e.javaClass.simpleName)
                }
        }
    }

    fun save(
        id: String?,
        values: SecurityFormValues,
    ) {
        val form = FormBody()
        values.fields().forEach { (name, value) -> form.set(name, value) }
        if (id != null) form.set("securityId", id)
        submit(path, if (id == null) "createSecurity" else "updateSecurity", form) { mutableSecuritySaved.value++ }
    }

    fun delete(id: String) = submit(path, "deleteSecurity", FormBody().set("securityId", id), showRefusal = true)

    fun setPrice(
        securityId: String,
        date: String,
        price: String,
    ) {
        submit(
            path,
            "setPrice",
            FormBody().set("securityId", securityId).set("date", date).set("price", price),
        ) { mutablePriceSaved.value++ }
    }

    fun deletePrice(id: String) = submit(path, "deletePrice", FormBody().set("priceId", id), showRefusal = true)
}

/** What the investments are worth, what is held, and each security in its own sheet. */
@Composable
fun InvestmentsScreen(nav: Navigator) {
    val vm = keptViewModel { InvestmentsViewModel(it) }
    val state by vm.state.collectAsStateWithLifecycle()
    val busy by vm.busy.collectAsStateWithLifecycle()
    val errors by vm.formErrors.collectAsStateWithLifecycle()
    val lookup by vm.lookup.collectAsStateWithLifecycle()
    val priceQuery by vm.priceQuery.collectAsStateWithLifecycle()
    val securitySaved by vm.securitySaved.collectAsStateWithLifecycle()
    val priceSaved by vm.priceSaved.collectAsStateWithLifecycle()
    val page = (state as? Load.Ready)?.value

    var formOpen by rememberSaveable { mutableStateOf(false) }
    var editingId by rememberSaveable { mutableStateOf<String?>(null) }
    var formKey by rememberSaveable { mutableIntStateOf(0) }
    var deleting by remember { mutableStateOf<SecurityItem?>(null) }
    var menu by remember { mutableStateOf(false) }

    LaunchedEffect(securitySaved) { if (securitySaved > 0) formOpen = false }

    fun openForm(id: String?) {
        vm.clearFormErrors()
        vm.clearLookup()
        editingId = id
        formKey++
        formOpen = true
    }

    PageScaffold(
        title = stringResource(R.string.more_investments),
        state = state,
        onRefresh = vm::refresh,
        onBack = nav::back,
        events = vm.events,
        onEvent = { if (it is UiEvent.Navigate) nav.openWebPath(it.webPath, replace = true) },
        actions = {
            if (page != null) {
                IconButton(onClick = { menu = true }) {
                    Icon(Icons.Outlined.MoreVert, contentDescription = stringResource(R.string.more_actions))
                }
                DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                    DropdownMenuItem(
                        text = { Text(stringResource(R.string.investments_add)) },
                        onClick = {
                            menu = false
                            openForm(null)
                        },
                    )
                    DropdownMenuItem(
                        text = { Text(stringResource(R.string.investments_automatic_prices)) },
                        onClick = {
                            menu = false
                            nav.open(Routes.SETTINGS_MARKET_DATA)
                        },
                    )
                }
            }
        },
        floatingActionButton = {
            if (page != null && page.securities.isNotEmpty()) AddTradeButton(page.tradeAccounts) { nav.open(Routes.account(it)) }
        },
    ) { data, padding ->
        if (data.securities.isEmpty()) {
            val noAccount = data.tradeAccounts.isEmpty()
            MessagePane(
                icon = Icons.Outlined.QueryStats,
                title = stringResource(R.string.investments_empty_title),
                text = stringResource(if (noAccount) R.string.investments_empty_no_account else R.string.investments_empty_text),
                action = stringResource(if (noAccount) R.string.investments_go_to_accounts else R.string.investments_add),
                onAction = { if (noAccount) nav.open(Routes.ACCOUNTS) else openForm(null) },
            )
        } else {
            ScrollColumn(padding) {
                data.overview.totals.forEach { TotalCard(it, data.overview.totals.size > 1) }
                HoldingsCard(data, onOpen = vm::showPrices, onAccounts = { nav.open(Routes.ACCOUNTS) })
            }
        }
    }

    if (page != null && formOpen) {
        val security = page.securities.firstOrNull { it.id == editingId }
        SecurityFormSheet(
            key = formKey,
            security = security,
            market = page.marketData,
            lookup = lookup,
            busy = busy,
            errors = errors,
            onDismiss = { formOpen = false },
            onSearch = vm::search,
            onSubmit = { vm.save(security?.id, it) },
            onMarketData = {
                formOpen = false
                nav.open(Routes.SETTINGS_MARKET_DATA)
            },
            onPicked = vm::clearLookup,
        )
    }
    priceQuery.securityId?.let { id ->
        SecuritySheet(
            securityId = id,
            history = page?.priceHistory?.takeIf { it.security.id == id },
            holding = page?.overview?.securities?.firstOrNull { it.securityId == id },
            busy = busy,
            errors = errors,
            priceSaved = priceSaved,
            onDismiss = { vm.showPrices(null) },
            onSetPrice = vm::setPrice,
            onShowAll = vm::showAllPrices,
            onDeletePrice = vm::deletePrice,
            onEdit = {
                vm.showPrices(null)
                openForm(id)
            },
            onDelete = { deleting = it },
            onAccount = {
                vm.showPrices(null)
                nav.open(Routes.account(it))
            },
        )
    }
    deleting?.let { security ->
        ConfirmDialog(
            title = stringResource(R.string.investments_delete_title, security.name),
            text = stringResource(R.string.investments_delete_text),
            confirmLabel = stringResource(R.string.delete),
            onConfirm = {
                vm.showPrices(null)
                vm.delete(security.id)
            },
            onDismiss = { deleting = null },
        )
    }
}

/** The main action: trades are added on the page of their account. */
@Composable
private fun AddTradeButton(
    accounts: List<InvestmentsTradeAccount>,
    onAccount: (String) -> Unit,
) {
    if (accounts.isEmpty()) return
    var choosing by remember { mutableStateOf(false) }
    Box {
        ExtendedFloatingActionButton(
            onClick = { if (accounts.size == 1) onAccount(accounts.first().id) else choosing = true },
            icon = { Icon(Icons.Outlined.Add, contentDescription = null) },
            text = { Text(stringResource(R.string.investments_add_trade)) },
        )
        DropdownMenu(expanded = choosing, onDismissRequest = { choosing = false }) {
            accounts.forEach { account ->
                DropdownMenuItem(
                    text = { Text("${account.name} (${account.currency})") },
                    onClick = {
                        choosing = false
                        onAccount(account.id)
                    },
                )
            }
        }
    }
}

@Composable
private fun TotalCard(
    total: InvestmentTotal,
    several: Boolean,
) {
    val formats = LocalFormats.current
    SectionCard {
        HintLine(
            if (several) {
                stringResource(R.string.investments_value_in, total.currency)
            } else {
                stringResource(R.string.investments_value)
            },
        )
        AmountText(total.value, total.currency, style = MaterialTheme.typography.headlineMedium)
        Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(stringResource(R.string.investments_gain), style = MaterialTheme.typography.bodyMedium)
            AmountText(total.gain, total.currency, tone = AmountTone.SIGNED, showPlus = true, style = MaterialTheme.typography.bodyMedium)
            gainBasisPoints(total)?.let {
                Text("(${formats.signedPercent(it)})", style = MaterialTheme.typography.bodyMedium)
            }
        }
        HintLine(stringResource(R.string.investments_cost, formats.money(total.cost, total.currency)))
        if (total.estimated) HintLine(stringResource(R.string.investments_estimated_hint))
    }
}

@Composable
internal fun HintLine(text: String) {
    Text(text, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
}

@Composable
internal fun sourceLabel(source: String): String =
    stringResource(
        when (source) {
            "provider" -> R.string.investments_source_provider
            "trade" -> R.string.investments_source_trade
            else -> R.string.investments_source_manual
        },
    )

@Composable
internal fun kindLabel(kind: String): String =
    stringResource(
        when (kind) {
            "etf" -> R.string.investments_kind_etf
            "stock" -> R.string.investments_kind_stock
            "fund" -> R.string.investments_kind_fund
            "bond" -> R.string.investments_kind_bond
            else -> R.string.investments_kind_other
        },
    )

@Composable
private fun HoldingsCard(
    page: InvestmentsPage,
    onOpen: (String) -> Unit,
    onAccounts: () -> Unit,
) {
    var restOpen by rememberSaveable { mutableStateOf(false) }
    val rest = notHeld(page)
    SectionCard(title = stringResource(R.string.investments_holdings), contentPadding = false) {
        if (page.overview.securities.isEmpty()) {
            Column(Modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                val noAccount = page.tradeAccounts.isEmpty()
                HintLine(stringResource(if (noAccount) R.string.investments_no_account else R.string.investments_no_holdings_text))
                if (noAccount) OutlinedButton(onClick = onAccounts) { Text(stringResource(R.string.investments_go_to_accounts)) }
            }
        }
        page.overview.securities.forEachIndexed { index, group ->
            if (index > 0) RowDivider()
            HoldingRow(group) { onOpen(group.securityId) }
        }
        if (rest.isNotEmpty()) {
            RowDivider()
            FoldRow(stringResource(R.string.investments_not_held, rest.size), restOpen, { restOpen = !restOpen })
            if (restOpen) {
                rest.forEach { security ->
                    RowDivider()
                    ListRow(
                        title = security.name,
                        subtitle = kindLabel(security.kind) + " · " + security.currency,
                        onClick = { onOpen(security.id) },
                        showChevron = true,
                    )
                }
            }
        }
    }
}

@Composable
private fun HoldingRow(
    group: InvestmentGroup,
    onClick: () -> Unit,
) {
    val formats = LocalFormats.current
    ListRow(
        title = group.name,
        subtitle =
            stringResource(
                R.string.investments_quantity_price,
                formatFixed(group.quantity, formats.locale),
                formatFixed(group.price, formats.locale, 2),
                group.currency,
            ),
        onClick = onClick,
        trailing = {
            group.totals.forEach { total ->
                AmountText(total.value, total.currency, style = MaterialTheme.typography.bodyLarge)
                GainText(total.gain, total.currency, total.estimated)
            }
        },
    )
}

@Composable
internal fun GainText(
    gain: Long,
    currency: String,
    estimated: Boolean,
) {
    if (estimated) {
        HintLine(stringResource(R.string.investments_gain_unknown))
    } else {
        AmountText(gain, currency, tone = AmountTone.SIGNED, showPlus = true, style = MaterialTheme.typography.bodySmall)
    }
}
