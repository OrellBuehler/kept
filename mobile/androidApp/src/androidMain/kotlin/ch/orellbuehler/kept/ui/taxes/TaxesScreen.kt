package ch.orellbuehler.kept.ui.taxes

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Balance
import androidx.compose.material3.FloatingActionButton
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import ch.orellbuehler.kept.FormBody
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.TaxYearSummary
import ch.orellbuehler.kept.model.TaxesPage
import ch.orellbuehler.kept.model.load
import ch.orellbuehler.kept.ui.common.Load
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.common.PageViewModel
import ch.orellbuehler.kept.ui.common.UiEvent
import ch.orellbuehler.kept.ui.common.keptViewModel
import ch.orellbuehler.kept.ui.components.MessagePane
import ch.orellbuehler.kept.ui.components.PageScaffold
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.ScrollColumn
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes

class TaxesViewModel(
    sdk: KeptSdk,
) : PageViewModel<TaxesPage>(sdk, { it.load("taxes") }) {
    fun create(values: TaxYearFormValues) {
        val form = FormBody()
        values.fields().forEach { (name, value) -> form.set(name, value) }
        submit("taxes", "create", form)
    }
}

/** The tax years, each compared with what the tax office counted. */
@Composable
fun TaxesScreen(nav: Navigator) {
    val vm = keptViewModel { TaxesViewModel(it) }
    val state by vm.state.collectAsStateWithLifecycle()
    val busy by vm.busy.collectAsStateWithLifecycle()
    val errors by vm.formErrors.collectAsStateWithLifecycle()
    val page = (state as? Load.Ready)?.value
    var formOpen by rememberSaveable { mutableStateOf(false) }
    var formKey by rememberSaveable { mutableIntStateOf(0) }

    fun openForm() {
        vm.clearFormErrors()
        formKey++
        formOpen = true
    }

    PageScaffold(
        title = stringResource(R.string.more_taxes),
        state = state,
        onRefresh = vm::refresh,
        onBack = nav::back,
        events = vm.events,
        onEvent = {
            when (it) {
                UiEvent.Saved -> formOpen = false
                is UiEvent.Navigate -> nav.openWebPath(it.webPath)
                else -> Unit
            }
        },
        floatingActionButton = {
            if (page != null) {
                FloatingActionButton(onClick = ::openForm) {
                    Icon(Icons.Outlined.Add, contentDescription = stringResource(R.string.taxes_add_year))
                }
            }
        },
    ) { data, padding ->
        if (data.years.isEmpty()) {
            MessagePane(
                icon = Icons.Outlined.Balance,
                title = stringResource(R.string.taxes_empty_title),
                text = stringResource(R.string.taxes_empty_text),
                action = stringResource(R.string.taxes_add_year),
                onAction = ::openForm,
            )
        } else {
            ScrollColumn(padding) {
                SectionCard(contentPadding = false) {
                    data.years.forEachIndexed { index, year ->
                        if (index > 0) RowDivider()
                        YearRow(year) { nav.open(Routes.taxYear(year.year)) }
                    }
                }
                TaxHint(stringResource(R.string.taxes_hint))
            }
        }
    }

    if (page != null && formOpen) {
        TaxYearFormSheet(
            key = formKey,
            title = stringResource(R.string.taxes_add_year),
            submitLabel = stringResource(R.string.taxes_add_year_submit),
            initial = TaxYearFormValues.forNewYear(page.defaultYear, page.defaultCurrency),
            yearEditable = true,
            busy = busy,
            errors = errors,
            onDismiss = { formOpen = false },
            onSubmit = vm::create,
        )
    }
}

@Composable
private fun YearRow(
    year: TaxYearSummary,
    onClick: () -> Unit,
) {
    val formats = LocalFormats.current
    Row(
        Modifier.fillMaxWidth().clickable(onClick = onClick).padding(16.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        Text(year.year.toString(), style = MaterialTheme.typography.titleLarge)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            OutcomeText(year.balance, year.currency)
            val paid = stringResource(R.string.taxes_you_paid, formats.money(year.balance.paidByMe, year.currency))
            TaxHint(listOfNotNull(paid, year.authority).joinToString(" · "))
            if (year.balance.byPayments) {
                if (year.balance.outcome != "unknown") TaxHint(stringResource(R.string.taxes_unconfirmed))
            } else if (year.discrepancies > 0) {
                TaxHint(
                    pluralStringResource(R.plurals.taxes_to_check, year.discrepancies, year.discrepancies),
                    color = MaterialTheme.colorScheme.error,
                )
            }
        }
        Icon(
            Icons.AutoMirrored.Filled.KeyboardArrowRight,
            contentDescription = null,
            tint = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}
