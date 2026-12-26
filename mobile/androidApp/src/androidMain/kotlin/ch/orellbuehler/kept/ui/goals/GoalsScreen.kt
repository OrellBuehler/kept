package ch.orellbuehler.kept.ui.goals

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Flag
import androidx.compose.material3.FloatingActionButton
import androidx.compose.material3.Icon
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
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import ch.orellbuehler.kept.Amounts
import ch.orellbuehler.kept.FormBody
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.Goal
import ch.orellbuehler.kept.model.GoalAccount
import ch.orellbuehler.kept.model.GoalsPage
import ch.orellbuehler.kept.model.load
import ch.orellbuehler.kept.ui.common.Load
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.common.PageViewModel
import ch.orellbuehler.kept.ui.common.UiEvent
import ch.orellbuehler.kept.ui.common.keptViewModel
import ch.orellbuehler.kept.ui.components.AmountField
import ch.orellbuehler.kept.ui.components.Choice
import ch.orellbuehler.kept.ui.components.ChoiceField
import ch.orellbuehler.kept.ui.components.ConfirmDialog
import ch.orellbuehler.kept.ui.components.DateField
import ch.orellbuehler.kept.ui.components.FormSheet
import ch.orellbuehler.kept.ui.components.FormTextField
import ch.orellbuehler.kept.ui.components.MessagePane
import ch.orellbuehler.kept.ui.components.PageScaffold
import ch.orellbuehler.kept.ui.components.ProgressBar
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.ScrollColumn
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes
import ch.orellbuehler.kept.ui.theme.kept

private const val PATH = "goals"

class GoalsViewModel(
    sdk: KeptSdk,
) : PageViewModel<GoalsPage>(sdk, { it.load(PATH) }) {
    fun save(
        id: String?,
        name: String,
        accountId: String,
        target: String,
        targetDate: String,
    ) = submit(
        PATH,
        if (id == null) "create" else "update",
        FormBody()
            .set("id", id)
            .set("name", name)
            .set("accountId", accountId)
            .set("target", target)
            .set("targetDate", targetDate),
    )

    fun delete(id: String) = submit(PATH, "delete", FormBody().set("id", id), showRefusal = true)
}

private class GoalEditing(
    val goal: Goal?,
)

/** Amounts to reach with the balance of an account. */
@Composable
fun GoalsScreen(nav: Navigator) {
    val vm = keptViewModel { GoalsViewModel(it) }
    val state by vm.state.collectAsStateWithLifecycle()
    val busy by vm.busy.collectAsStateWithLifecycle()
    val errors by vm.formErrors.collectAsStateWithLifecycle()
    var editing by remember { mutableStateOf<GoalEditing?>(null) }
    val data = (state as? Load.Ready)?.value

    fun openForm(goal: Goal?) {
        vm.clearFormErrors()
        editing = GoalEditing(goal)
    }

    PageScaffold(
        title = stringResource(R.string.goals_title),
        state = state,
        onRefresh = vm::refresh,
        onBack = nav::back,
        events = vm.events,
        onEvent = {
            when (it) {
                UiEvent.Saved -> editing = null
                is UiEvent.Navigate -> nav.openWebPath(it.webPath, replace = true)
                is UiEvent.Message -> Unit
            }
        },
        floatingActionButton = {
            if (data != null && data.goals.isNotEmpty() && data.accounts.isNotEmpty()) {
                FloatingActionButton(onClick = { openForm(null) }) {
                    Icon(Icons.Outlined.Add, contentDescription = stringResource(R.string.goals_add))
                }
            }
        },
    ) { page, padding ->
        val canAdd = page.accounts.isNotEmpty()
        ScrollColumn(padding) {
            if (page.goals.isEmpty()) {
                MessagePane(
                    icon = Icons.Outlined.Flag,
                    title = stringResource(R.string.goals_empty_title),
                    text = stringResource(if (canAdd) R.string.goals_empty_text else R.string.goals_empty_no_account),
                    action = stringResource(if (canAdd) R.string.goals_add else R.string.goals_to_accounts),
                    onAction = { if (canAdd) openForm(null) else nav.open(Routes.ACCOUNTS) },
                )
            } else {
                if (!canAdd) {
                    Hint(stringResource(R.string.goals_no_account))
                    OutlinedButton(onClick = { nav.open(Routes.ACCOUNTS) }) { Text(stringResource(R.string.goals_to_accounts)) }
                }
                SectionCard(contentPadding = false) {
                    page.goals.forEachIndexed { index, goal ->
                        if (index > 0) RowDivider()
                        GoalRow(goal) { openForm(goal) }
                    }
                }
                if (goalsShareAnAccount(page.goals)) Hint(stringResource(R.string.goals_shared_account))
            }
        }
        editing?.let {
            GoalFormSheet(
                goal = it.goal,
                accounts = page.accounts,
                busy = busy,
                errors = errors,
                onDismiss = { editing = null },
                onSubmit = { name, accountId, target, date -> vm.save(it.goal?.id, name, accountId, target, date) },
                onDelete = { id -> vm.delete(id) },
            )
        }
    }
}

@Composable
private fun Hint(text: String) {
    Text(text, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
}

@Composable
private fun GoalRow(
    goal: Goal,
    onClick: () -> Unit,
) {
    val formats = LocalFormats.current
    val reached = goal.status == "reached"
    val muted = MaterialTheme.colorScheme.onSurfaceVariant
    val progressLabel = stringResource(R.string.goals_progress, goal.name)
    Column(
        Modifier
            .fillMaxWidth()
            .clickable(onClickLabel = stringResource(R.string.goals_edit_title), onClick = onClick)
            .padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Column {
            Text(
                goal.name,
                style = MaterialTheme.typography.titleMedium,
                color = if (reached) muted else MaterialTheme.colorScheme.onSurface,
            )
            Text(
                if (goal.accountArchived) stringResource(R.string.goals_archived, goal.accountName) else goal.accountName,
                style = MaterialTheme.typography.bodySmall,
                color = muted,
            )
        }
        ProgressBar(
            goal.percent / 100f,
            Modifier.semantics {
                contentDescription = progressLabel
                progressBarRangeInfo = ProgressBarRangeInfo((goal.percent / 100f).coerceIn(0f, 1f), 0f..1f)
            },
            color = MaterialTheme.colorScheme.primary.copy(alpha = if (reached) 0.6f else 1f),
        )
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(
                stringResource(
                    R.string.goals_saved_of,
                    formats.money(goal.saved, goal.currency),
                    formats.money(goal.target, goal.currency),
                ),
                modifier = Modifier.weight(1f),
                style = MaterialTheme.typography.bodyMedium,
            )
            Text(stringResource(R.string.goals_percent, goal.percent), style = MaterialTheme.typography.bodyMedium, color = muted)
        }
        when (val line = goalLine(goal)) {
            GoalLine.Reached -> Text(stringResource(R.string.goals_reached), style = MaterialTheme.typography.bodyMedium, color = muted)
            is GoalLine.Overdue ->
                Text(
                    stringResource(R.string.goals_overdue, formats.date(line.date), formats.money(line.remaining, goal.currency)),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.kept.warning,
                )
            is GoalLine.Monthly ->
                Text(
                    stringResource(R.string.goals_monthly, formats.money(line.amount, goal.currency), formats.month(line.month)),
                    style = MaterialTheme.typography.bodyMedium,
                    fontWeight = FontWeight.Medium,
                )
            is GoalLine.ToGo ->
                Text(
                    line.date?.let {
                        stringResource(R.string.goals_to_go_by, formats.money(line.remaining, goal.currency), formats.date(it))
                    } ?: stringResource(R.string.goals_to_go, formats.money(line.remaining, goal.currency)),
                    style = MaterialTheme.typography.bodyMedium,
                    fontWeight = FontWeight.Medium,
                )
        }
    }
}

@Composable
private fun GoalFormSheet(
    goal: Goal?,
    accounts: List<GoalAccount>,
    busy: Boolean,
    errors: Map<String, String>,
    onDismiss: () -> Unit,
    onSubmit: (name: String, accountId: String, target: String, targetDate: String) -> Unit,
    onDelete: (id: String) -> Unit,
) {
    val archived = stringResource(R.string.goals_archived)
    val options = goalAccountOptions(goal, accounts) { archived.format(it) }
    var name by rememberSaveable { mutableStateOf(goal?.name.orEmpty()) }
    var accountId by rememberSaveable { mutableStateOf(goal?.accountId ?: accounts.firstOrNull()?.id.orEmpty()) }
    var target by rememberSaveable { mutableStateOf(goal?.let { Amounts.toInput(it.target, it.currency) }.orEmpty()) }
    var targetDate by rememberSaveable { mutableStateOf(goal?.targetDate.orEmpty()) }
    var deleting by rememberSaveable { mutableStateOf(false) }
    val account = options.firstOrNull { it.id == accountId }
    val formats = LocalFormats.current
    val free =
        account?.free?.let {
            val text = stringResource(R.string.goals_free, formats.money(it, account.currency))
            if (account.joint) "$text. ${stringResource(R.string.goals_free_joint)}" else text
        }
    FormSheet(
        title = stringResource(if (goal == null) R.string.goals_add else R.string.goals_edit_title),
        onDismiss = onDismiss,
        onSubmit = { onSubmit(name, accountId, target, targetDate) },
        busy = busy,
        error = errors["form"],
        submitLabel = stringResource(if (goal == null) R.string.goals_add else R.string.save),
    ) {
        Hint(stringResource(R.string.goals_form_hint))
        FormTextField(
            label = stringResource(R.string.goals_name),
            value = name,
            onValueChange = { name = it.take(100) },
            error = errors["name"],
            placeholder = stringResource(R.string.goals_name_placeholder),
        )
        ChoiceField(
            label = stringResource(R.string.goals_account),
            options = options.map { Choice(it.id, it.name) },
            selected = accountId,
            onSelect = { accountId = it },
            error = errors["accountId"],
            hint = free,
        )
        AmountField(
            label =
                account?.let { stringResource(R.string.goals_target_in, it.currency) }
                    ?: stringResource(R.string.goals_target),
            value = target,
            onValueChange = { target = it },
            error = errors["target"],
        )
        DateField(
            label = stringResource(R.string.goals_date),
            value = targetDate,
            onValueChange = { targetDate = it },
            error = errors["targetDate"],
            optional = true,
        )
        if (goal != null) {
            TextButton(onClick = { deleting = true }, enabled = !busy) {
                Text(stringResource(R.string.delete), color = MaterialTheme.colorScheme.error)
            }
        }
    }
    if (deleting && goal != null) {
        ConfirmDialog(
            title = stringResource(R.string.goals_delete_title, goal.name),
            text = stringResource(R.string.goals_delete_text),
            confirmLabel = stringResource(R.string.delete),
            onConfirm = { onDelete(goal.id) },
            onDismiss = { deleting = false },
        )
    }
}
