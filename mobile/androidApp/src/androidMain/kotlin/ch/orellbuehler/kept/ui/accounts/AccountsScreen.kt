package ch.orellbuehler.kept.ui.accounts

import android.content.Context
import android.widget.Toast
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.OpenInNew
import androidx.compose.material.icons.outlined.AccountBalance
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.WarningAmber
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
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.AccountsAccount
import ch.orellbuehler.kept.model.AccountsInstitution
import ch.orellbuehler.kept.model.AccountsPage
import ch.orellbuehler.kept.model.load
import ch.orellbuehler.kept.ui.bills.openLink
import ch.orellbuehler.kept.ui.common.Load
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.common.PageViewModel
import ch.orellbuehler.kept.ui.common.UiEvent
import ch.orellbuehler.kept.ui.common.keptViewModel
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.AmountTone
import ch.orellbuehler.kept.ui.components.ConfirmDialog
import ch.orellbuehler.kept.ui.components.IconBadge
import ch.orellbuehler.kept.ui.components.MessagePane
import ch.orellbuehler.kept.ui.components.PageScaffold
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.components.parseColor
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes
import ch.orellbuehler.kept.ui.theme.kept

class AccountsViewModel(
    sdk: KeptSdk,
) : PageViewModel<AccountsPage>(sdk, { it.load("accounts") }) {
    fun createInstitution(draft: InstitutionDraft) = submit(PATH, "createInstitution", draft.toForm(null))

    fun updateInstitution(
        id: String,
        draft: InstitutionDraft,
    ) = submit(PATH, "updateInstitution", draft.toForm(id))

    fun deleteInstitution(id: String) = submit(PATH, "deleteInstitution", idForm("id" to id), showRefusal = true)

    fun createAccount(
        draft: AccountDraft,
        confirmRemoveMirrors: Boolean = false,
    ) = submit(PATH, "createAccount", draft.toForm(confirmRemoveMirrors = confirmRemoveMirrors))

    private companion object {
        const val PATH = "accounts"
    }
}

private sealed interface AccountsDialog {
    data class AddAccount(
        val institutionId: String,
    ) : AccountsDialog

    data object AddInstitution : AccountsDialog

    data class EditInstitution(
        val institution: AccountsInstitution,
    ) : AccountsDialog

    data class DeleteInstitution(
        val institution: AccountsInstitution,
    ) : AccountsDialog
}

/** The accounts under their institutions, with the totals per currency. */
@Composable
fun AccountsScreen(nav: Navigator) {
    val vm = keptViewModel { AccountsViewModel(it) }
    val state by vm.state.collectAsStateWithLifecycle()
    val busy by vm.busy.collectAsStateWithLifecycle()
    val errors by vm.formErrors.collectAsStateWithLifecycle()
    var dialog by remember { mutableStateOf<AccountsDialog?>(null) }
    var showArchived by remember { mutableStateOf(false) }
    var menu by remember { mutableStateOf(false) }

    PageScaffold(
        title = stringResource(R.string.nav_accounts),
        state = state,
        onRefresh = vm::refresh,
        events = vm.events,
        onEvent = { event ->
            when (event) {
                UiEvent.Saved -> dialog = null
                is UiEvent.Navigate -> nav.openWebPath(event.webPath)
                is UiEvent.Message -> Unit
            }
        },
        actions = {
            IconButton(
                onClick = {
                    vm.clearFormErrors()
                    dialog = AccountsDialog.AddAccount("")
                },
            ) {
                Icon(Icons.Outlined.Add, contentDescription = stringResource(R.string.accounts_add_account))
            }
            Box {
                IconButton(onClick = { menu = true }) {
                    Icon(Icons.Outlined.MoreVert, contentDescription = stringResource(R.string.more_actions))
                }
                DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                    DropdownMenuItem(
                        text = { Text(stringResource(R.string.accounts_add_institution)) },
                        onClick = {
                            menu = false
                            vm.clearFormErrors()
                            dialog = AccountsDialog.AddInstitution
                        },
                    )
                }
            }
        },
    ) { page, padding ->
        if (page.accounts.isEmpty()) {
            MessagePane(
                icon = Icons.Outlined.AccountBalance,
                title = stringResource(R.string.accounts_welcome_title),
                text = stringResource(R.string.accounts_welcome_text),
                action = stringResource(R.string.accounts_add_account),
                onAction = { dialog = AccountsDialog.AddAccount("") },
            )
        } else {
            AccountList(page, padding, showArchived, { showArchived = it }, nav) { dialog = it }
        }
    }

    when (val current = dialog) {
        null -> Unit
        is AccountsDialog.AddAccount ->
            AccountFormSheet(
                account = null,
                institutions =
                    (state as? Load.Ready)
                        ?.value
                        ?.institutions
                        .orEmpty()
                        .map { it.id to it.name },
                defaultInstitutionId = current.institutionId,
                busy = busy,
                errors = errors,
                onDismiss = { dialog = null },
                onSubmit = { draft, _, _, confirm -> vm.createAccount(draft, confirm) },
            )
        AccountsDialog.AddInstitution ->
            InstitutionFormSheet(
                institution = null,
                busy = busy,
                errors = errors,
                onDismiss = { dialog = null },
                onSubmit = vm::createInstitution,
            )
        is AccountsDialog.EditInstitution ->
            InstitutionFormSheet(
                institution = current.institution,
                busy = busy,
                errors = errors,
                onDismiss = { dialog = null },
                onSubmit = { vm.updateInstitution(current.institution.id, it) },
            )
        is AccountsDialog.DeleteInstitution ->
            ConfirmDialog(
                title = stringResource(R.string.accounts_delete_institution, current.institution.name),
                text = stringResource(R.string.accounts_delete_institution_text),
                confirmLabel = stringResource(R.string.delete),
                onConfirm = { vm.deleteInstitution(current.institution.id) },
                onDismiss = { dialog = null },
            )
    }
}

@Composable
private fun AccountList(
    page: AccountsPage,
    padding: PaddingValues,
    showArchived: Boolean,
    onShowArchived: (Boolean) -> Unit,
    nav: Navigator,
    onDialog: (AccountsDialog) -> Unit,
) {
    val archivedCount = page.accounts.count { it.archived }
    val totals = currencyTotals(page.accounts)
    val groups = groupByInstitution(page.institutions, page.accounts, showArchived)
    val now = remember { System.currentTimeMillis() }
    LazyColumn(contentPadding = padding, verticalArrangement = Arrangement.spacedBy(12.dp)) {
        items(totals, key = { "total-${it.currency}" }) { total ->
            SectionCard {
                Text(
                    if (totals.size > 1) {
                        stringResource(R.string.accounts_total, total.currency)
                    } else {
                        stringResource(R.string.accounts_total_label)
                    },
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                AmountText(
                    total.sum,
                    total.currency,
                    tone = AmountTone.NEGATIVE,
                    style = MaterialTheme.typography.headlineMedium,
                    fontWeight = FontWeight.SemiBold,
                )
                if (total.shared) {
                    Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text(
                            stringResource(R.string.accounts_my_share),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        AmountText(total.share, total.currency, style = MaterialTheme.typography.bodySmall)
                    }
                }
            }
        }
        if (!showArchived && archivedCount > 0 && archivedCount == page.accounts.size) {
            item(key = "all-archived") {
                Text(
                    stringResource(R.string.accounts_all_archived),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
        items(groups, key = { it.institution?.id ?: "other" }) { group ->
            InstitutionSection(group, now, nav, onDialog)
        }
        if (archivedCount > 0) {
            item(key = "archived") {
                TextButton(onClick = { onShowArchived(!showArchived) }) {
                    Text(
                        stringResource(
                            if (showArchived) R.string.accounts_hide_archived else R.string.accounts_show_archived,
                            archivedCount,
                        ),
                    )
                }
            }
        }
    }
}

@Composable
private fun InstitutionSection(
    group: InstitutionGroup,
    now: Long,
    nav: Navigator,
    onDialog: (AccountsDialog) -> Unit,
) {
    val institution = group.institution
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                Text(
                    institution?.name ?: stringResource(R.string.accounts_other),
                    style = MaterialTheme.typography.titleSmall,
                    maxLines = 1,
                )
            }
            if (institution != null) InstitutionMenu(institution, onDialog)
        }
        if (group.accounts.isEmpty()) {
            Text(
                stringResource(R.string.accounts_group_empty),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        } else {
            SectionCard(contentPadding = false) {
                group.accounts.forEachIndexed { index, account ->
                    if (index > 0) RowDivider()
                    AccountRow(account, now) { nav.open(Routes.account(account.id)) }
                }
            }
        }
    }
}

@Composable
private fun InstitutionMenu(
    institution: AccountsInstitution,
    onDialog: (AccountsDialog) -> Unit,
) {
    var open by remember { mutableStateOf(false) }
    val context = LocalContext.current
    Box {
        IconButton(onClick = { open = true }) {
            Icon(Icons.Outlined.MoreVert, contentDescription = stringResource(R.string.accounts_institution_actions, institution.name))
        }
        DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
            DropdownMenuItem(
                text = { Text(stringResource(R.string.accounts_add_account)) },
                leadingIcon = { Icon(Icons.Outlined.Add, contentDescription = null) },
                onClick = {
                    open = false
                    onDialog(AccountsDialog.AddAccount(institution.id))
                },
            )
            institution.websiteUrl?.let { url ->
                DropdownMenuItem(
                    text = { Text(stringResource(R.string.accounts_website)) },
                    leadingIcon = { Icon(Icons.AutoMirrored.Outlined.OpenInNew, contentDescription = null) },
                    onClick = {
                        open = false
                        openWebsite(context, url)
                    },
                )
            }
            DropdownMenuItem(
                text = { Text(stringResource(R.string.accounts_edit_institution)) },
                leadingIcon = { Icon(Icons.Outlined.Edit, contentDescription = null) },
                onClick = {
                    open = false
                    onDialog(AccountsDialog.EditInstitution(institution))
                },
            )
            DropdownMenuItem(
                text = { Text(stringResource(R.string.delete), color = MaterialTheme.colorScheme.error) },
                leadingIcon = { Icon(Icons.Outlined.Delete, contentDescription = null, tint = MaterialTheme.colorScheme.error) },
                onClick = {
                    open = false
                    onDialog(AccountsDialog.DeleteInstitution(institution))
                },
            )
        }
    }
}

@Composable
private fun AccountRow(
    account: AccountsAccount,
    now: Long,
    onClick: () -> Unit,
) {
    // Property and long-term debts have no statements to fall behind with.
    val stale =
        if (!account.archived && isSpendingAccount(account.type)) {
            staleImportDays(account.lastImportAt, account.lastCheckedAt, now)
        } else {
            null
        }
    Row(
        Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick)
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.Top,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        IconBadge(accountTypeIcon(account.type), tint = parseColor(account.institution?.color, MaterialTheme.colorScheme.primary))
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(account.name, style = MaterialTheme.typography.bodyLarge, fontWeight = FontWeight.Medium, maxLines = 2)
            val details = accountDetails(account)
            if (details.isNotEmpty()) {
                Text(details, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            if (stale != null) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    Icon(
                        Icons.Outlined.WarningAmber,
                        contentDescription = null,
                        tint = MaterialTheme.kept.warning,
                        modifier = Modifier.size(14.dp),
                    )
                    Text(
                        lastFreshLabel(account.lastImportAt, account.lastCheckedAt, daysAgo(stale)),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.kept.warning,
                    )
                }
            }
        }
        Column(horizontalAlignment = Alignment.End) {
            AmountText(account.balance, account.currency, tone = AmountTone.NEGATIVE, style = MaterialTheme.typography.titleMedium)
            if (account.shareBps < FULL_SHARE_BPS) {
                Text(
                    stringResource(R.string.accounts_my_share),
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                AmountText(account.shareBalance, account.currency, style = MaterialTheme.typography.bodySmall)
            }
        }
    }
}

/** The line under the name: only what says something about this account. */
@Composable
private fun accountDetails(account: AccountsAccount): String =
    listOfNotNull(
        if (account.type == "other") null else accountTypeName(account.type),
        if (account.shareBps < FULL_SHARE_BPS) {
            stringResource(R.string.accounts_shared_badge, formatShare(account.shareBps))
        } else {
            null
        },
        account.noticeMonths?.let { pluralStringResource(R.plurals.accounts_notice, it, it) },
        if (account.lastBookingDate == null && account.balance == 0L) {
            stringResource(if (isSpendingAccount(account.type)) R.string.accounts_no_transactions else R.string.accounts_no_balance)
        } else {
            null
        },
        if (account.archived) stringResource(R.string.accounts_archived) else null,
    ).joinToString(" · ")

/** Opens a portal link in the browser, and says so when the phone has none. */
internal fun openWebsite(
    context: Context,
    url: String,
) {
    if (!openLink(context, url)) Toast.makeText(context, R.string.accounts_no_browser, Toast.LENGTH_SHORT).show()
}

/** "Last import 3 months ago", or "Last checked …" when the user confirmed there was nothing new to import since. */
@Composable
internal fun lastFreshLabel(
    lastImportAt: Long?,
    lastCheckedAt: Long?,
    ago: String,
): String =
    stringResource(
        if (checkedAfterImport(lastImportAt, lastCheckedAt)) R.string.accounts_last_checked else R.string.accounts_last_import,
        ago,
    )

/** "3 months ago" style text for a number of days, in plural-aware resources. */
@Composable
internal fun daysAgo(days: Int): String =
    when {
        days < 60 -> pluralStringResource(R.plurals.accounts_days_ago, days, days)
        days < 730 -> pluralStringResource(R.plurals.accounts_months_ago, (days / 30.4).toInt(), (days / 30.4).toInt())
        else -> pluralStringResource(R.plurals.accounts_years_ago, days / 365, days / 365)
    }

/** "3 months' notice", with what can be withdrawn without it; null when the account has no notice period. */
@Composable
internal fun noticeText(account: AccountsAccount): String? {
    val notice = account.noticeMonths ?: return null
    val formats = LocalFormats.current
    val months = pluralStringResource(R.plurals.accounts_notice, notice, notice)
    val free = account.freeWithdrawal
    val period = account.freeWithdrawalPeriod
    if (free == null || period == null || formats.hideAmounts) return months
    return stringResource(
        R.string.accounts_notice_free,
        months,
        formats.money(free, account.currency),
        stringResource(if (period == "month") R.string.accounts_period_month_lower else R.string.accounts_period_year_lower),
    )
}
