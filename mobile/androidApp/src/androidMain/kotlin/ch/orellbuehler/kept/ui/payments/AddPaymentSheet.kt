package ch.orellbuehler.kept.ui.payments

import android.content.Context
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.unit.dp
import androidx.lifecycle.ViewModelStore
import androidx.lifecycle.ViewModelStoreOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.LocalViewModelStoreOwner
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.PaymentsAccount
import ch.orellbuehler.kept.model.PaymentsPage
import ch.orellbuehler.kept.model.load
import ch.orellbuehler.kept.ui.accounts.TxDraft
import ch.orellbuehler.kept.ui.accounts.serverToday
import ch.orellbuehler.kept.ui.common.Load
import ch.orellbuehler.kept.ui.common.LocalSession
import ch.orellbuehler.kept.ui.common.PageViewModel
import ch.orellbuehler.kept.ui.common.keptViewModel
import ch.orellbuehler.kept.ui.components.AmountField
import ch.orellbuehler.kept.ui.components.Choice
import ch.orellbuehler.kept.ui.components.ChoiceField
import ch.orellbuehler.kept.ui.components.DateField
import ch.orellbuehler.kept.ui.components.FormSheet
import ch.orellbuehler.kept.ui.components.FormTextField

private const val PREFS = "kept.forms"
private const val LAST_ACCOUNT = "lastPaymentAccount"

/** The accounts a new payment can go to: the active ones, or all when every account is archived. */
fun paymentAccounts(accounts: List<PaymentsAccount>): List<PaymentsAccount> = accounts.filterNot { it.archived }.ifEmpty { accounts }

/** The account the form starts with: the one last used here, else the first; empty without accounts. */
fun defaultAccountId(
    accounts: List<PaymentsAccount>,
    last: String?,
): String {
    val offered = paymentAccounts(accounts)
    return (offered.firstOrNull { it.id == last } ?: offered.firstOrNull())?.id.orEmpty()
}

/** The accounts and categories of the form, and the action of the chosen account's page. */
class AddPaymentViewModel(
    sdk: KeptSdk,
) : PageViewModel<PaymentsPage>(sdk, { it.load("payments", mapOf("pageSize" to "1")) }) {
    fun add(
        accountId: String,
        draft: TxDraft,
        onRefused: (String) -> Unit,
        onAdded: () -> Unit,
    ) = submit(
        "accounts/$accountId",
        "addTransaction",
        draft.toForm(null, noteOnly = false),
        reload = false,
        onRefused = onRefused,
    ) { onAdded() }
}

/** "Add payment" from anywhere in the app. */
@Composable
fun AddPaymentSheet(
    onDismiss: () -> Unit,
    onAdded: () -> Unit,
) {
    // Each opening has its own view model, so nothing of an earlier one is shown.
    val owner =
        remember {
            object : ViewModelStoreOwner {
                override val viewModelStore = ViewModelStore()
            }
        }
    DisposableEffect(owner) { onDispose { owner.viewModelStore.clear() } }
    CompositionLocalProvider(LocalViewModelStoreOwner provides owner) { AddPaymentForm(onDismiss, onAdded) }
}

@Composable
private fun AddPaymentForm(
    onDismiss: () -> Unit,
    onAdded: () -> Unit,
) {
    val vm = keptViewModel { AddPaymentViewModel(it) }
    val state by vm.state.collectAsStateWithLifecycle()
    val busy by vm.busy.collectAsStateWithLifecycle()
    val errors by vm.formErrors.collectAsStateWithLifecycle()
    val prefs = LocalContext.current.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
    val today = serverToday(LocalSession.current?.today)
    var draft by remember { mutableStateOf(TxDraft(bookingDate = today)) }
    var picked by remember { mutableStateOf<String?>(null) }
    var failure by remember { mutableStateOf<String?>(null) }
    val page = (state as? Load.Ready)?.value
    val accountId = picked ?: defaultAccountId(page?.accounts.orEmpty(), prefs.getString(LAST_ACCOUNT, null))
    val account = page?.accounts?.firstOrNull { it.id == accountId }

    FormSheet(
        title = stringResource(R.string.payments_add),
        onDismiss = onDismiss,
        onSubmit = {
            failure = null
            vm.add(accountId, draft, onRefused = { failure = it }) {
                prefs.edit().putString(LAST_ACCOUNT, accountId).apply()
                onAdded()
            }
        },
        busy = busy,
        error = errors["form"] ?: failure.takeIf { errors.isEmpty() },
        submitLabel = stringResource(R.string.payments_add),
        submitEnabled = account != null,
    ) {
        when {
            state is Load.Failed -> {
                Text((state as Load.Failed).message, color = MaterialTheme.colorScheme.error)
                TextButton(onClick = vm::refresh) { Text(stringResource(R.string.retry)) }
            }
            page == null -> CircularProgressIndicator()
            account == null -> Text(stringResource(R.string.payments_add_no_account))
            else ->
                AddPaymentFields(
                    draft,
                    { draft = it },
                    account.currency,
                    categoryOptions(page.categories).map { Choice(it.id, it.label) },
                    errors,
                ) {
                    ChoiceField(
                        label = stringResource(R.string.payments_add_account),
                        options = paymentAccounts(page.accounts).map { Choice(it.id, it.name) },
                        selected = accountId,
                        onSelect = { picked = it },
                    )
                }
        }
    }
}

/**
 * The short form of a new payment, also used on an account's page, where the account is fixed. Fields
 * that are rarely needed wait under "More options".
 */
@Composable
internal fun AddPaymentFields(
    draft: TxDraft,
    onChange: (TxDraft) -> Unit,
    currency: String,
    categories: List<Choice>,
    errors: Map<String, String>,
    accountField: @Composable () -> Unit = {},
) {
    var more by remember { mutableStateOf(false) }
    val refused = listOf("valueDate", "counterpartyIban", "description", "reference", "note").any { it in errors }
    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        FilterChip(
            selected = draft.outgoing,
            onClick = { onChange(draft.copy(outgoing = true)) },
            label = { Text(stringResource(R.string.payments_money_out)) },
        )
        FilterChip(
            selected = !draft.outgoing,
            onClick = { onChange(draft.copy(outgoing = false)) },
            label = { Text(stringResource(R.string.payments_money_in)) },
        )
    }
    AmountField(
        label = stringResource(R.string.accounts_amount),
        value = draft.amount,
        onValueChange = { onChange(draft.withAmountInput(it)) },
        error = errors["amount"],
        currency = currency,
    )
    FormTextField(
        label = stringResource(R.string.payments_add_payee),
        value = draft.counterpartyName,
        onValueChange = { onChange(draft.copy(counterpartyName = it)) },
        error = errors["counterpartyName"],
        capitalization = KeyboardCapitalization.Sentences,
    )
    DateField(
        label = stringResource(R.string.payments_add_date),
        value = draft.bookingDate,
        onValueChange = { onChange(draft.copy(bookingDate = it)) },
        error = errors["bookingDate"],
    )
    accountField()
    if (categories.isNotEmpty()) {
        ChoiceField(
            label = stringResource(R.string.payments_category),
            options = listOf(Choice("", stringResource(R.string.accounts_category_automatic))) + categories,
            selected = draft.categoryId,
            onSelect = { onChange(draft.copy(categoryId = it)) },
            error = errors["categoryId"],
        )
    }
    TextButton(onClick = { more = !more }) {
        Icon(if (more || refused) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore, contentDescription = null)
        Text(stringResource(R.string.payments_add_more))
    }
    if (!more && !refused) return
    DateField(
        label = stringResource(R.string.accounts_value_date_optional),
        value = draft.valueDate,
        onValueChange = { onChange(draft.copy(valueDate = it)) },
        error = errors["valueDate"],
        optional = true,
    )
    FormTextField(
        label = stringResource(R.string.accounts_counterparty_iban_optional),
        value = draft.counterpartyIban,
        onValueChange = { onChange(draft.copy(counterpartyIban = it)) },
        error = errors["counterpartyIban"],
        capitalization = KeyboardCapitalization.Characters,
    )
    FormTextField(
        label = stringResource(R.string.accounts_description_optional),
        value = draft.description,
        onValueChange = { onChange(draft.copy(description = it)) },
        error = errors["description"],
        capitalization = KeyboardCapitalization.Sentences,
    )
    FormTextField(
        label = stringResource(R.string.accounts_reference_optional),
        value = draft.reference,
        onValueChange = { onChange(draft.copy(reference = it)) },
        error = errors["reference"],
    )
    FormTextField(
        label = stringResource(R.string.accounts_note_optional),
        value = draft.note,
        onValueChange = { onChange(draft.copy(note = it)) },
        error = errors["note"],
        singleLine = false,
        capitalization = KeyboardCapitalization.Sentences,
    )
}
