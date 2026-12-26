package ch.orellbuehler.kept.ui.bills

import ch.orellbuehler.kept.Amounts
import ch.orellbuehler.kept.model.BillCandidate
import ch.orellbuehler.kept.model.BillDraft
import ch.orellbuehler.kept.model.BillItem
import ch.orellbuehler.kept.model.BillSuggestion
import ch.orellbuehler.kept.model.BillsPage

/** The values the bill list can be filtered by, in the order the web offers them. */
val billStatusFilters = listOf("all", "open", "overdue", "paid", "refund", "cancelled")

val billReferenceTypes = listOf("", "QRR", "SCOR", "NON")

val billKinds = listOf("invoice", "credit_note")

/** The query string of `GET pages/bills`: only what differs from the defaults, like the web's URL. */
fun billListQuery(
    q: String,
    status: String,
    page: Int,
): Map<String, String> =
    buildMap {
        if (q.isNotBlank()) put("q", q.trim())
        if (status != "all") put("status", status)
        if (page > 1) put("page", page.toString())
    }

/** The query string of `GET pages/bills/<id>`: the search and page of the payment candidates. */
fun candidateQuery(
    q: String,
    page: Int,
): Map<String, String> =
    buildMap {
        if (q.isNotBlank()) put("q", q.trim())
        if (page > 1) put("page", page.toString())
    }

/** How soon a bill is due, as the web's `dueHint`; null when it would add nothing. */
sealed interface DueHint {
    data class Overdue(
        val days: Int,
    ) : DueHint

    data object Today : DueHint

    data object Tomorrow : DueHint

    data class InDays(
        val days: Int,
    ) : DueHint
}

fun dueHint(bill: BillItem): DueHint? {
    val days = bill.dueInDays ?: return null
    if (bill.overdue) return DueHint.Overdue(-days)
    if (bill.status != "open" && bill.status != "partially_paid") return null
    return when {
        days == 0 -> DueHint.Today
        days == 1 -> DueHint.Tomorrow
        days > 1 -> DueHint.InDays(days)
        else -> null
    }
}

/** True when the bill still has to be paid, and a remaining amount is shown next to a partial payment. */
fun showsRemaining(bill: BillItem): Boolean = bill.remaining != null && bill.amount != null && bill.status == "partially_paid"

fun isRefundDue(bill: BillItem): Boolean = bill.status == "credit_due" || bill.status == "overpaid"

/** What to pay: what is left of the bill, or its amount while nothing is matched; null for an open amount. */
fun amountToPay(bill: BillItem): Long? = (bill.remaining ?: bill.amount)?.takeIf { it > 0 }

/** What the PDF reader noticed stays on a bill while money is still owed either way. */
fun billWarnings(bill: BillItem): List<String> =
    if (bill.status in setOf("open", "partially_paid", "credit_due")) bill.extraction?.warnings.orEmpty() else emptyList()

/** The warnings of a new bill without the one the slip picker says already. */
fun warningsBesidesSlips(
    warnings: List<String>,
    slips: Int,
): List<String> = if (slips < 2) warnings else warnings.filterNot { it.startsWith("The PDF has $slips payment slips.") }

/** What is still to pay, most urgent first, as the web's "To pay" view. */
fun billsToPay(page: BillsPage): List<BillItem> = (page.groups.overdue + page.groups.dueSoon + page.openLater).distinctBy { it.id }

/** One group per payment, listing every bill it could have paid. */
fun suggestionGroups(suggestions: List<BillSuggestion>): List<List<BillSuggestion>> =
    suggestions.groupBy { it.transactionId }.values.toList()

/** Two of the bills a payment fits look like one bill entered twice. */
fun sameBillTwice(group: List<BillSuggestion>): Boolean =
    group.map { Triple(it.bill.creditorName, it.bill.amount, it.bill.currency) }.distinct().size < group.size

/** What linking a payment is called for this bill. */
enum class FindLabel {
    REFUND,
    ANOTHER,
    THE_PAYMENT,
    LINK_ANOTHER,
    LINK,
}

fun findLabel(bill: BillItem): FindLabel =
    when {
        isRefundDue(bill) -> FindLabel.REFUND
        bill.status == "partially_paid" -> FindLabel.ANOTHER
        bill.status == "open" -> FindLabel.THE_PAYMENT
        bill.allocationCount > 0 -> FindLabel.LINK_ANOTHER
        else -> FindLabel.LINK
    }

/** True while money is still to be paid or to come back: linking a payment is then the next step. */
fun isUnsettled(bill: BillItem): Boolean = bill.status != "paid" && bill.status != "cancelled"

fun isToPay(bill: BillItem): Boolean = bill.status == "open" || bill.status == "partially_paid"

/** Where a bill stands, as the sentence at the top of its page says it. */
sealed interface BillState {
    data class Paid(
        val date: String?,
        val creditNote: Boolean,
    ) : BillState

    data object Cancelled : BillState

    data class RefundWaiting(
        val amount: Long?,
    ) : BillState

    data class Overpaid(
        val extra: Long,
        val creditNote: Boolean,
    ) : BillState

    data class PartlyPaid(
        val remaining: Long,
    ) : BillState

    data class Unpaid(
        val overdue: Boolean,
    ) : BillState
}

fun billState(bill: BillItem): BillState =
    when {
        bill.status == "paid" -> BillState.Paid(bill.lastPaymentDate, bill.isCreditNote)
        bill.status == "cancelled" -> BillState.Cancelled
        bill.status == "credit_due" -> BillState.RefundWaiting(bill.remaining?.takeIf { bill.settled != 0L })
        bill.status == "overpaid" -> BillState.Overpaid(bill.settled - (bill.amount ?: 0), bill.isCreditNote)
        bill.status == "partially_paid" && bill.remaining != null -> BillState.PartlyPaid(bill.remaining)
        else -> BillState.Unpaid(bill.overdue)
    }

/** Why the server thinks a payment is the one. */
enum class CandidateMatch {
    AMOUNT,
    PAYEE,
}

fun candidateMatches(candidate: BillCandidate): List<CandidateMatch> =
    listOfNotNull(
        CandidateMatch.AMOUNT.takeIf { candidate.sameAmount },
        CandidateMatch.PAYEE.takeIf { candidate.sameCreditor },
    )

/** Why a suggested payment needs a look. */
enum class SuggestionNote {
    IBAN_MISMATCH,
    OTHER_PAYMENTS,
    OTHER_BILLS,

    /** Ambiguous, on a server too old to say why. */
    SEVERAL_MATCHES,
}

fun suggestionNotes(suggestion: BillSuggestion): List<SuggestionNote> {
    if (suggestion.ibanMismatch == null && suggestion.otherPayments == null && suggestion.otherBills == null) {
        return if (suggestion.ambiguous) listOf(SuggestionNote.SEVERAL_MATCHES) else emptyList()
    }
    return buildList {
        if (suggestion.ibanMismatch == true) add(SuggestionNote.IBAN_MISMATCH)
        if ((suggestion.otherPayments ?: 0) > 0) add(SuggestionNote.OTHER_PAYMENTS)
        if ((suggestion.otherBills ?: 0) > 0) add(SuggestionNote.OTHER_BILLS)
    }
}

/** "CH44 3199 …": an IBAN in groups of four. */
fun formatIban(input: String): String = compact(input).chunked(4).joinToString(" ")

/** Country, check digits and the last four characters visible; short inputs are masked completely. */
fun maskIban(input: String): String {
    val iban = compact(input)
    if (iban.length < 12) return formatIban("•".repeat(iban.length))
    return formatIban(iban.take(4) + "•".repeat(iban.length - 8) + iban.takeLast(4))
}

/** A payment reference for reading: QRR as 2 + 5x5 digits, SCOR in fours. */
fun formatReference(input: String): String {
    val ref = compact(input)
    if (Regex("^\\d{27}$").matches(ref)) {
        return ref.take(2) + " " + ref.drop(2).chunked(5).joinToString(" ")
    }
    if (Regex("^RF[0-9A-Z]{2,}$").matches(ref)) return ref.chunked(4).joinToString(" ")
    return input.trim()
}

/** Without spaces, upper case: how banking apps take an IBAN or a reference. */
fun compact(input: String): String = input.filterNot { it.isWhitespace() }.uppercase()

/** What `bills/new` is loaded with: the document, and which of its payment slips to fill in. */
fun newBillQuery(
    documentId: String?,
    slip: Int?,
): Map<String, String> =
    buildMap {
        documentId?.let { put("document", it) }
        slip?.let { put("slip", it.toString()) }
    }

/** The document id of a redirect such as "/bills/new?document=abc"; null for any other path. */
fun documentIdOfRedirect(webPath: String): String? {
    if (webPath.substringBefore('?').trim('/') != "bills/new") return null
    val query = webPath.substringAfter('?', "")
    return query
        .split('&')
        .map { it.substringBefore('=') to it.substringAfter('=', "") }
        .firstOrNull { it.first == "document" }
        ?.second
        ?.let { java.net.URLDecoder.decode(it, "UTF-8") }
        ?.takeIf { it.isNotEmpty() }
}

/** The address read from a document. It belongs to [iban] and to no other. */
data class CreditorAddress(
    val iban: String,
    val street: String,
    val houseNumber: String,
    val postalCode: String,
    val town: String,
    val country: String,
)

/** Where the creditor is, for payment files; null when the document does not say or the server is older. */
fun creditorAddress(draft: BillDraft): CreditorAddress? =
    draft.creditorTown?.takeIf { it.isNotEmpty() }?.let { town ->
        CreditorAddress(
            iban = compact(draft.creditorIban.orEmpty()),
            street = draft.creditorStreet.orEmpty(),
            houseNumber = draft.creditorHouseNumber.orEmpty(),
            postalCode = draft.creditorPostalCode.orEmpty(),
            town = town,
            country = draft.creditorCountry.orEmpty(),
        )
    }

/** The form fields of a bill, as the strings typed into the inputs. */
data class BillFormValues(
    val kind: String = "invoice",
    val creditorName: String = "",
    val creditorIban: String = "",
    val amount: String = "",
    val currency: String = "CHF",
    val issueDate: String = "",
    val dueDate: String = "",
    val reference: String = "",
    val referenceType: String = "",
    val message: String = "",
    val invoiceNumber: String = "",
    val expectedAccountId: String = "",
    val notes: String = "",
    val taxYear: String = "",
    /** Not shown in the form; sent while the IBAN is still the one it was read with. */
    val address: CreditorAddress? = null,
) {
    /** The fields the web form submits, in the names of the server's schema. */
    fun fields(): List<Pair<String, String>> = shownFields() + addressFields()

    private fun addressFields(): List<Pair<String, String>> =
        if (address == null || address.iban != compact(creditorIban)) {
            emptyList()
        } else {
            listOf(
                "creditorStreet" to address.street,
                "creditorHouseNumber" to address.houseNumber,
                "creditorPostalCode" to address.postalCode,
                "creditorTown" to address.town,
                "creditorCountry" to address.country,
            )
        }

    private fun shownFields(): List<Pair<String, String>> =
        listOf(
            "kind" to kind,
            "creditorName" to creditorName,
            "creditorIban" to creditorIban,
            "amount" to amount,
            "currency" to currency,
            "issueDate" to issueDate,
            "dueDate" to dueDate,
            "reference" to reference,
            "referenceType" to referenceType,
            "message" to message,
            "invoiceNumber" to invoiceNumber,
            "expectedAccountId" to expectedAccountId,
            "notes" to notes,
            "taxYear" to taxYear,
        )

    fun toList(): List<String> =
        shownFields().map { it.second } +
            listOfNotNull(address).flatMap { listOf(it.iban, it.street, it.houseNumber, it.postalCode, it.town, it.country) }

    companion object {
        fun of(list: List<String>): BillFormValues =
            BillFormValues(
                kind = list[0],
                creditorName = list[1],
                creditorIban = list[2],
                amount = list[3],
                currency = list[4],
                issueDate = list[5],
                dueDate = list[6],
                reference = list[7],
                referenceType = list[8],
                message = list[9],
                invoiceNumber = list[10],
                expectedAccountId = list[11],
                notes = list[12],
                taxYear = list[13],
                address = if (list.size < 20) null else CreditorAddress(list[14], list[15], list[16], list[17], list[18], list[19]),
            )
    }
}

/** The names of the fields the form shows errors under; other error keys are folded into the form error. */
val billFormFieldNames =
    setOf(
        "kind",
        "creditorName",
        "creditorIban",
        "amount",
        "currency",
        "issueDate",
        "dueDate",
        "reference",
        "referenceType",
        "message",
        "invoiceNumber",
        "expectedAccountId",
        "notes",
        "taxYear",
        "documentId",
    )

/** The form-level error: the one of no field, or the first error of a field the form has no input for. */
fun billFormError(errors: Map<String, String>): String? =
    errors["form"] ?: errors.entries.firstOrNull { it.key !in billFormFieldNames }?.value

fun billToFormValues(bill: BillItem): BillFormValues =
    BillFormValues(
        kind = bill.kind,
        creditorName = bill.creditorName.orEmpty(),
        creditorIban = bill.creditorIban?.let(::formatIban).orEmpty(),
        amount = bill.amount?.let { Amounts.toInput(it, bill.currency) }.orEmpty(),
        currency = bill.currency,
        issueDate = bill.issueDate.orEmpty(),
        dueDate = bill.dueDate.orEmpty(),
        reference = bill.reference?.let(::formatReference).orEmpty(),
        referenceType = bill.referenceType.orEmpty(),
        message = bill.message.orEmpty(),
        invoiceNumber = bill.invoiceNumber.orEmpty(),
        expectedAccountId = bill.expectedAccountId.orEmpty(),
        notes = bill.notes.orEmpty(),
        taxYear = bill.taxYear?.toString().orEmpty(),
    )

/** The form of a new bill: empty, or filled with what was read from an uploaded document. */
fun draftToFormValues(
    draft: BillDraft?,
    defaultCurrency: String,
): BillFormValues {
    val empty = BillFormValues(currency = defaultCurrency)
    if (draft == null) return empty
    return empty.copy(
        kind = draft.kind?.takeIf { it.isNotEmpty() } ?: empty.kind,
        creditorName = draft.creditorName.orEmpty(),
        creditorIban = draft.creditorIban?.let(::formatIban).orEmpty(),
        amount = draft.amount.orEmpty(),
        currency = draft.currency?.takeIf { it.isNotEmpty() } ?: defaultCurrency,
        issueDate = draft.issueDate.orEmpty(),
        dueDate = draft.dueDate.orEmpty(),
        reference = draft.reference?.let(::formatReference).orEmpty(),
        referenceType = draft.referenceType.orEmpty(),
        message = draft.message.orEmpty(),
        invoiceNumber = draft.invoiceNumber.orEmpty(),
        address = creditorAddress(draft),
    )
}

/**
 * Lays the values of a re-read document over the stored bill, for review. Only what the document
 * yielded replaces stored values; the kind never changes, and the currency changes only when it
 * came from a QR code and no payment is matched yet.
 */
fun mergeRereadDraft(
    base: BillFormValues,
    draft: BillDraft,
    source: String,
    hasAllocations: Boolean,
): BillFormValues {
    fun pick(
        value: String?,
        stored: String,
    ) = value?.takeIf { it.isNotEmpty() } ?: stored
    val merged =
        base.copy(
            creditorName = pick(draft.creditorName, base.creditorName),
            creditorIban = pick(draft.creditorIban, base.creditorIban),
            amount = pick(draft.amount, base.amount),
            issueDate = pick(draft.issueDate, base.issueDate),
            dueDate = pick(draft.dueDate, base.dueDate),
            reference = pick(draft.reference, base.reference),
            referenceType = pick(draft.referenceType, base.referenceType),
            message = pick(draft.message, base.message),
            invoiceNumber = pick(draft.invoiceNumber, base.invoiceNumber),
            address = creditorAddress(draft) ?: base.address,
        )
    return merged.copy(
        creditorIban = if (merged.creditorIban.isNotEmpty()) formatIban(merged.creditorIban) else "",
        reference = if (merged.reference.isNotEmpty()) formatReference(merged.reference) else "",
        currency =
            if (source == "qr" && !hasAllocations && !draft.currency.isNullOrEmpty()) draft.currency else merged.currency,
    )
}
