package ch.orellbuehler.kept.ui.budgets

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowLeft
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.Savings
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.FilterChip
import androidx.compose.material3.FloatingActionButton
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
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import ch.orellbuehler.kept.Amounts
import ch.orellbuehler.kept.FormBody
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.BudgetCategory
import ch.orellbuehler.kept.model.BudgetRow
import ch.orellbuehler.kept.model.BudgetSection
import ch.orellbuehler.kept.model.BudgetUnbudgetedRow
import ch.orellbuehler.kept.model.BudgetsPage
import ch.orellbuehler.kept.model.load
import ch.orellbuehler.kept.ui.common.Load
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.common.PageViewModel
import ch.orellbuehler.kept.ui.common.UiEvent
import ch.orellbuehler.kept.ui.common.keptViewModel
import ch.orellbuehler.kept.ui.components.AmountField
import ch.orellbuehler.kept.ui.components.AmountText
import ch.orellbuehler.kept.ui.components.Choice
import ch.orellbuehler.kept.ui.components.ChoiceField
import ch.orellbuehler.kept.ui.components.ConfirmDialog
import ch.orellbuehler.kept.ui.components.FormSheet
import ch.orellbuehler.kept.ui.components.FormTextField
import ch.orellbuehler.kept.ui.components.ListRow
import ch.orellbuehler.kept.ui.components.MessagePane
import ch.orellbuehler.kept.ui.components.PageScaffold
import ch.orellbuehler.kept.ui.components.ProgressBar
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.ScrollColumn
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.components.parseColor
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes
import ch.orellbuehler.kept.ui.theme.kept
import kotlinx.coroutines.flow.MutableStateFlow

private const val PATH = "budgets"

class BudgetsViewModel(
    sdk: KeptSdk,
    private val month: MutableStateFlow<String?> = MutableStateFlow(null),
    private val basis: MutableStateFlow<String?> = MutableStateFlow(null),
) : PageViewModel<BudgetsPage>(sdk, { it.load(PATH, budgetsQuery(month.value, basis.value)) }) {
    fun goTo(value: String) {
        if (value.isBlank() || month.value == value) return
        month.value = value
        refresh()
    }

    fun setBasis(value: String) {
        if (basis.value == value) return
        basis.value = value
        refresh()
    }

    fun save(
        id: String?,
        categoryId: String,
        currency: String,
        amount: String,
        period: String?,
    ) {
        val action = if (id == null) "createBudget" else "updateBudget"
        submit(PATH, action, budgetFields(id, categoryId, currency, amount, period).toFormBody())
    }

    fun delete(id: String) = submit(PATH, "deleteBudget", FormBody().set("id", id), showRefusal = true)
}

private sealed interface BudgetSheet {
    data object Closed : BudgetSheet

    data class Editing(
        val row: BudgetRow?,
        val currency: String,
        val categoryId: String? = null,
        val period: String = MONTH,
    ) : BudgetSheet
}

/** Monthly and yearly budgets per category: spent against the limit, by currency. */
@Composable
fun BudgetsScreen(nav: Navigator) {
    val vm = keptViewModel { BudgetsViewModel(it) }
    val state by vm.state.collectAsStateWithLifecycle()
    val busy by vm.busy.collectAsStateWithLifecycle()
    val errors by vm.formErrors.collectAsStateWithLifecycle()
    var sheet by remember { mutableStateOf<BudgetSheet>(BudgetSheet.Closed) }
    var deleting by remember { mutableStateOf<BudgetRow?>(null) }
    val canAdd = (state as? Load.Ready)?.value?.let { expenseCategories(it.categories).isNotEmpty() } == true

    fun openForm(
        row: BudgetRow?,
        currency: String,
        categoryId: String? = null,
        period: String = MONTH,
    ) {
        vm.clearFormErrors()
        sheet = BudgetSheet.Editing(row, currency, categoryId, period)
    }

    PageScaffold(
        title = stringResource(R.string.nav_budgets),
        state = state,
        onRefresh = vm::refresh,
        onBack = nav::back,
        events = vm.events,
        onEvent = {
            when (it) {
                UiEvent.Saved -> sheet = BudgetSheet.Closed
                is UiEvent.Navigate -> nav.openWebPath(it.webPath, replace = true)
                is UiEvent.Message -> Unit
            }
        },
        floatingActionButton = {
            if (canAdd) {
                FloatingActionButton(onClick = { openForm(null, "") }) {
                    Icon(Icons.Outlined.Add, contentDescription = stringResource(R.string.budgets_add))
                }
            }
        },
    ) { page, padding ->
        val expense = expenseCategories(page.categories)
        ScrollColumn(padding) {
            MonthBar(page, vm::goTo)
            if (page.hasShared) BasisBar(page.basis, vm::setBasis)
            when {
                expense.isEmpty() ->
                    MessagePane(
                        icon = Icons.Outlined.Savings,
                        title = stringResource(R.string.budgets_no_categories_title),
                        text = stringResource(R.string.budgets_no_categories_text),
                        action = stringResource(R.string.budgets_manage_categories),
                        onAction = { nav.open(Routes.SETTINGS_CATEGORIES) },
                    )
                page.report.currencies.isEmpty() ->
                    MessagePane(
                        icon = Icons.Outlined.Savings,
                        title = stringResource(R.string.budgets_empty_title),
                        text = stringResource(R.string.budgets_empty_text),
                        action = stringResource(R.string.budgets_add),
                        onAction = { openForm(null, "") },
                    )
                else ->
                    page.report.currencies.forEach { report ->
                        val yearly = report.yearly?.rows.orEmpty()
                        if (yearly.isEmpty() || report.rows.isNotEmpty() || report.unbudgeted.isNotEmpty()) {
                            SectionOfBudgets(
                                report.monthly,
                                MONTH,
                                report.currency,
                                page.month,
                                report.unbudgeted,
                                yearly,
                                nav::open,
                                onAdd = { openForm(null, report.currency, it) },
                                onEdit = { openForm(it, report.currency) },
                                onDelete = { deleting = it },
                            )
                        }
                        if (yearly.isNotEmpty()) {
                            SectionOfBudgets(
                                report.yearly ?: BudgetSection(),
                                YEAR,
                                report.currency,
                                page.month,
                                emptyList(),
                                emptyList(),
                                nav::open,
                                onAdd = {},
                                onEdit = { openForm(it, report.currency, period = YEAR) },
                                onDelete = { deleting = it },
                            )
                        }
                    }
            }
        }
        (sheet as? BudgetSheet.Editing)?.let { editing ->
            BudgetFormSheet(
                editing = editing,
                categories = expense,
                preset = editing.categoryId ?: unusedCategory(page.report, expense, editing.currency),
                currencies = page.currencies,
                periods = YEAR in page.periods,
                busy = busy,
                errors = errors,
                onDismiss = { sheet = BudgetSheet.Closed },
                onSubmit = { categoryId, currency, amount, period ->
                    vm.save(editing.row?.budgetId, categoryId, currency, amount, period)
                },
            )
        }
    }

    deleting?.let { row ->
        ConfirmDialog(
            title = stringResource(R.string.budgets_delete_title, row.categoryName),
            text = stringResource(R.string.budgets_delete_text),
            confirmLabel = stringResource(R.string.delete),
            onConfirm = { vm.delete(row.budgetId) },
            onDismiss = { deleting = null },
        )
    }
}

@Composable
private fun MonthBar(
    page: BudgetsPage,
    onMonth: (String) -> Unit,
) {
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        IconButton(onClick = { onMonth(page.previousMonth) }) {
            Icon(Icons.AutoMirrored.Filled.KeyboardArrowLeft, contentDescription = stringResource(R.string.budgets_previous_month))
        }
        Text(
            LocalFormats.current.month(page.month),
            style = MaterialTheme.typography.titleMedium,
            modifier = Modifier.weight(1f),
            textAlign = TextAlign.Center,
        )
        IconButton(onClick = { onMonth(page.nextMonth) }) {
            Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, contentDescription = stringResource(R.string.budgets_next_month))
        }
        if (page.month != page.currentMonth) {
            TextButton(onClick = { onMonth(page.currentMonth) }) { Text(stringResource(R.string.budgets_this_month), maxLines = 1) }
        }
    }
}

@Composable
private fun BasisBar(
    basis: String,
    onBasis: (String) -> Unit,
) {
    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
        FilterChip(
            selected = basis == "share",
            onClick = { onBasis("share") },
            label = { Text(stringResource(R.string.budgets_basis_share)) },
        )
        FilterChip(
            selected = basis == "total",
            onClick = { onBasis("total") },
            label = { Text(stringResource(R.string.budgets_basis_total)) },
        )
    }
}

/**
 * What is left of the budgets of one period first, then each of them; spending without one is folded away.
 * [apart] are the yearly budgets a monthly one on their parent leaves out.
 */
@Composable
private fun SectionOfBudgets(
    section: BudgetSection,
    period: String,
    currency: String,
    month: String,
    unbudgeted: List<BudgetUnbudgetedRow>,
    apart: List<BudgetRow>,
    onOpen: (String) -> Unit,
    onAdd: (categoryId: String?) -> Unit,
    onEdit: (BudgetRow) -> Unit,
    onDelete: (BudgetRow) -> Unit,
) {
    val formats = LocalFormats.current
    val yearly = period == YEAR
    val left = section.totalBudget - section.totalSpent
    val over = section.rows.filter { it.over }
    var unbudgetedOpen by rememberSaveable(currency) { mutableStateOf(section.rows.isEmpty()) }
    SectionCard(contentPadding = false) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            if (section.rows.isEmpty()) {
                Text(
                    stringResource(if (apart.isEmpty()) R.string.budgets_no_budgets else R.string.budgets_no_monthly, currency),
                    style = MaterialTheme.typography.titleMedium,
                )
                TextButton(onClick = { onAdd(null) }) { Text(stringResource(R.string.budgets_add)) }
            } else {
                Text(
                    stringResource(
                        when {
                            left < 0 -> if (yearly) R.string.budgets_spent_more_year else R.string.budgets_spent_more
                            else -> if (yearly) R.string.budgets_left_label_year else R.string.budgets_left_label
                        },
                    ),
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Text(
                    if (left < 0) {
                        stringResource(R.string.budgets_over, formats.money(-left, currency))
                    } else {
                        formats.money(left, currency)
                    },
                    style = MaterialTheme.typography.headlineMedium,
                    fontWeight = FontWeight.SemiBold,
                    color = if (left < 0) MaterialTheme.kept.negative else MaterialTheme.colorScheme.onSurface,
                )
                ProgressBar(
                    budgetPercent(section.totalSpent, section.totalBudget) / 100f,
                    color = if (left < 0) MaterialTheme.kept.negative else MaterialTheme.colorScheme.primary,
                )
                Text(
                    stringResource(
                        if (yearly) R.string.budgets_spent_of_year else R.string.budgets_spent_of,
                        formats.money(section.totalSpent, currency),
                        formats.money(section.totalBudget, currency),
                        formats.month(month),
                    ),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                if (over.isNotEmpty()) {
                    Text(
                        stringResource(
                            R.string.budgets_over_names,
                            over.joinToString(", ") { budgetRowName(it.categoryName, it.parentName) },
                        ),
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.kept.negative,
                    )
                }
            }
        }
        closestToLimit(section.rows).forEach { row ->
            RowDivider()
            val route = budgetRoute(row, currency, month, period)
            BudgetRowItem(row, currency, leftOut(row, apart), route?.let { { onOpen(it) } }, onEdit, onDelete)
        }
        if (unbudgeted.isNotEmpty()) {
            RowDivider()
            ListRow(
                title = stringResource(R.string.budgets_unbudgeted, formats.money(unbudgeted.sumOf { it.spent }, currency)),
                leading = {
                    Icon(if (unbudgetedOpen) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore, contentDescription = null)
                },
                onClick = { unbudgetedOpen = !unbudgetedOpen },
            )
            if (unbudgetedOpen) {
                unbudgeted.forEach { row ->
                    ListRow(
                        title = budgetRowName(row.categoryName, row.parentName),
                        leading = { ColorDot(row.color) },
                        onClick = unbudgetedRoute(row, currency, month)?.let { { onOpen(it) } },
                    ) {
                        AmountText(row.spent, currency)
                        TextButton(onClick = { onAdd(row.categoryId) }) { Text(stringResource(R.string.budgets_set)) }
                    }
                }
            }
        }
    }
}

@Composable
private fun ColorDot(color: String?) {
    Box(Modifier.size(10.dp).clip(CircleShape).background(parseColor(color, MaterialTheme.colorScheme.outline)))
}

@Composable
private fun BudgetRowItem(
    row: BudgetRow,
    currency: String,
    without: String,
    onOpen: (() -> Unit)?,
    onEdit: (BudgetRow) -> Unit,
    onDelete: (BudgetRow) -> Unit,
) {
    val formats = LocalFormats.current
    var menu by remember { mutableStateOf(false) }
    val tone = if (row.over) MaterialTheme.kept.negative else MaterialTheme.colorScheme.primary
    Row(
        Modifier
            .fillMaxWidth()
            .then(if (onOpen != null) Modifier.clickable(onClick = onOpen) else Modifier)
            .padding(start = 16.dp, top = 8.dp, bottom = 8.dp),
        verticalAlignment = Alignment.Top,
    ) {
        Column(Modifier.weight(1f).padding(top = 8.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                ColorDot(row.color)
                Text(
                    budgetRowName(row.categoryName, row.parentName),
                    modifier = Modifier.weight(1f).padding(horizontal = 8.dp),
                    style = MaterialTheme.typography.bodyLarge,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    if (row.over) {
                        stringResource(R.string.budgets_over, formats.money(-row.remaining, currency))
                    } else {
                        stringResource(R.string.budgets_left, formats.money(row.remaining, currency))
                    },
                    style = MaterialTheme.typography.bodyMedium,
                    color = if (row.over) MaterialTheme.kept.negative else MaterialTheme.colorScheme.onSurface,
                )
            }
            ProgressBar(budgetPercent(row.spent, row.budget) / 100f, Modifier.padding(top = 6.dp), color = tone)
            Text(
                stringResource(
                    if (without.isEmpty()) R.string.budgets_of else R.string.budgets_of_without,
                    formats.money(row.spent, currency),
                    formats.money(row.budget, currency),
                    without,
                ),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(top = 4.dp),
            )
        }
        Box {
            IconButton(onClick = { menu = true }) {
                Icon(Icons.Outlined.MoreVert, contentDescription = stringResource(R.string.more_actions))
            }
            DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                DropdownMenuItem(
                    text = { Text(stringResource(R.string.edit)) },
                    leadingIcon = { Icon(Icons.Outlined.Edit, contentDescription = null) },
                    onClick = {
                        menu = false
                        onEdit(row)
                    },
                )
                DropdownMenuItem(
                    text = { Text(stringResource(R.string.delete), color = MaterialTheme.colorScheme.error) },
                    leadingIcon = { Icon(Icons.Outlined.Delete, contentDescription = null, tint = MaterialTheme.colorScheme.error) },
                    onClick = {
                        menu = false
                        onDelete(row)
                    },
                )
            }
        }
    }
}

@Composable
private fun BudgetFormSheet(
    editing: BudgetSheet.Editing,
    categories: List<BudgetCategory>,
    /** The category a new budget starts with. */
    preset: String?,
    currencies: List<String>,
    /** Whether the server knows yearly budgets. */
    periods: Boolean,
    busy: Boolean,
    errors: Map<String, String>,
    onDismiss: () -> Unit,
    onSubmit: (categoryId: String, currency: String, amount: String, period: String?) -> Unit,
) {
    val row = editing.row
    var categoryId by rememberSaveable { mutableStateOf(row?.categoryId ?: preset ?: categories.firstOrNull()?.id.orEmpty()) }
    var currency by rememberSaveable { mutableStateOf(editing.currency.ifBlank { currencies.firstOrNull().orEmpty() }) }
    var period by rememberSaveable { mutableStateOf(editing.period) }
    var amount by rememberSaveable { mutableStateOf(row?.let { Amounts.toInput(it.budget, editing.currency) }.orEmpty()) }
    FormSheet(
        title = stringResource(if (row == null) R.string.budgets_add else R.string.budgets_edit_title),
        onDismiss = onDismiss,
        onSubmit = { onSubmit(categoryId, currency, amount, period.takeIf { periods }) },
        busy = busy,
        error = errors["form"],
        submitLabel = stringResource(if (row == null) R.string.budgets_add else R.string.save),
    ) {
        Text(
            stringResource(if (period == YEAR) R.string.budgets_form_hint_year else R.string.budgets_form_hint),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        ChoiceField(
            label = stringResource(R.string.budgets_category),
            options = categories.map { Choice(it.id, budgetCategoryLabel(it, categories)) },
            selected = categoryId,
            onSelect = { categoryId = it },
            error = errors["categoryId"],
        )
        if (periods) {
            ChoiceField(
                label = stringResource(R.string.budgets_period),
                options =
                    listOf(
                        Choice(MONTH, stringResource(R.string.budgets_period_month)),
                        Choice(YEAR, stringResource(R.string.budgets_period_year)),
                    ),
                selected = period,
                onSelect = { period = it },
                error = errors["period"],
            )
        }
        FormTextField(
            label = stringResource(R.string.budgets_currency),
            value = currency,
            onValueChange = { currency = it.uppercase().take(3) },
            error = errors["currency"],
            hint = currencies.takeIf { it.isNotEmpty() }?.joinToString(", "),
        )
        AmountField(
            label = stringResource(if (period == YEAR) R.string.budgets_amount_year else R.string.budgets_amount),
            value = amount,
            onValueChange = { amount = it },
            error = errors["amount"],
            currency = currency.ifBlank { null },
        )
    }
}
