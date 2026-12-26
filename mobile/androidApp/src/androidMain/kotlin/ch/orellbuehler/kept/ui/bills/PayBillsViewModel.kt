package ch.orellbuehler.kept.ui.bills

import androidx.lifecycle.viewModelScope
import ch.orellbuehler.kept.FormBody
import ch.orellbuehler.kept.KeptErrorKind
import ch.orellbuehler.kept.KeptException
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.model.ApiJson
import ch.orellbuehler.kept.model.FilledAddresses
import ch.orellbuehler.kept.model.PayBillsPage
import ch.orellbuehler.kept.model.PayableBill
import ch.orellbuehler.kept.model.load
import ch.orellbuehler.kept.ui.common.Load
import ch.orellbuehler.kept.ui.common.PageViewModel
import ch.orellbuehler.kept.ui.reports.clearExports
import ch.orellbuehler.kept.ui.reports.exportDirectory
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File
import java.io.IOException

private const val PATH = "bills/pay"

/** What the user chose; null or blank means what the page suggests. */
data class PayChoice(
    val selected: Set<String>? = null,
    val accountId: String? = null,
    val onOneDate: Boolean = false,
    val date: String? = null,
    val debtorName: String? = null,
)

/** A payment file written to the export folder. */
class CreatedPaymentFile(
    val file: File,
    val contentType: String,
)

/** Why no file came; [message] is null when it may have been made all the same. */
class PayError(
    val message: String?,
)

class PayBillsViewModel(
    sdk: KeptSdk,
) : PageViewModel<PayBillsPage>(sdk, { it.load(PATH) }) {
    private val mutableChoice = MutableStateFlow(PayChoice())
    val choice: StateFlow<PayChoice> = mutableChoice.asStateFlow()

    private val mutableCreating = MutableStateFlow(false)
    val creating: StateFlow<Boolean> = mutableCreating.asStateFlow()

    private val mutableError = MutableStateFlow<PayError?>(null)
    val error: StateFlow<PayError?> = mutableError.asStateFlow()

    private val mutableCreated = MutableStateFlow<CreatedPaymentFile?>(null)
    val created: StateFlow<CreatedPaymentFile?> = mutableCreated.asStateFlow()

    private val shares = Channel<CreatedPaymentFile>(Channel.BUFFERED)

    /** A new file to open the share sheet for, once each. */
    val share: Flow<CreatedPaymentFile> = shares.receiveAsFlow()

    /** Bills whose address was asked for, to be ticked when the reloaded page has them ready. */
    private var filling = emptyList<String>()

    init {
        viewModelScope.launch {
            state.collect { current ->
                if (current !is Load.Ready || current.refreshing || current.asOf != null) return@collect
                val page = current.value
                val ready = page.bills.filter { it.id in filling && tickedByDefault(it, page.today) }.map { it.id }
                filling = emptyList()
                mutableChoice.update { it.copy(selected = selection(it, page) + ready) }
            }
        }
    }

    fun selection(
        choice: PayChoice,
        page: PayBillsPage,
    ): Set<String> = choice.selected ?: initialSelection(page.bills, page.preselected, page.today)

    fun change(choice: PayChoice) {
        mutableError.value = null
        mutableChoice.value = choice
    }

    fun create(
        page: PayBillsPage,
        chosen: List<PayableBill>,
        accountId: String,
        cacheDir: File,
    ) {
        if (mutableCreating.value || chosen.isEmpty()) return
        mutableCreating.value = true
        mutableError.value = null
        val choice = mutableChoice.value
        val form = FormBody()
        paymentFields(
            accountId = accountId,
            chosen = chosen,
            debtorName = choice.debtorName ?: page.debtorName,
            onOneDate = choice.onOneDate,
            date = choice.date ?: nextWorkingDay(page.today),
        ).forEach { (name, value) -> form.add(name, value) }
        viewModelScope.launch {
            try {
                val download = sdk.createFile("$PATH/file", form)
                val file =
                    withContext(Dispatchers.IO) {
                        clearExports(cacheDir)
                        val directory = exportDirectory(cacheDir).apply { mkdirs() }
                        File(directory, paymentFileName(download.fileName)).apply { writeBytes(download.bytes) }
                    }
                val made = CreatedPaymentFile(file, download.contentType.substringBefore(';').trim())
                mutableCreated.value = made
                mutableChoice.update { it.copy(selected = emptySet()) }
                shares.trySend(made)
            } catch (e: KeptException) {
                mutableError.value = PayError(e.message.takeUnless { e.kind == KeptErrorKind.NETWORK })
            } catch (e: IOException) {
                mutableError.value = PayError(null)
            } finally {
                mutableCreating.value = false
                // The bills may have changed, and a new file is listed.
                refresh()
            }
        }
    }

    fun saveAddress(
        bill: PayableBill,
        iban: String,
        street: String,
        houseNumber: String,
        postalCode: String,
        town: String,
        country: String,
    ) = submit(
        PATH,
        "saveAddress",
        FormBody()
            .set("billId", bill.id)
            .set("creditorIban", iban)
            .set("creditorStreet", street)
            .set("creditorHouseNumber", houseNumber)
            .set("creditorPostalCode", postalCode)
            .set("creditorTown", town)
            .set("creditorCountry", country),
    ) {
        // A bill that may be paid already is never ticked for the user.
        if (!bill.maybePaid && bill.lastFile == null) {
            mutableChoice.update { choice -> choice.copy(selected = choice.selected.orEmpty() + bill.id) }
        }
    }

    fun fillAddresses(
        ids: List<String>,
        report: (FilledAddresses) -> List<String>,
    ) {
        val form = FormBody()
        ids.forEach { form.add("billIds", it) }
        submit(PATH, "fillAddresses", form, showRefusal = true) { result ->
            filling = ids
            val counts = runCatching { ApiJson.decodeFromString<FilledAddresses>(result.json) }.getOrDefault(FilledAddresses())
            report(counts).forEach(::message)
        }
    }

    fun discardFile(id: String) =
        submit(PATH, "discardFile", FormBody().set("id", id), showRefusal = true) {
            mutableCreated.value = null
        }

    fun notify(text: String) = message(text)
}
