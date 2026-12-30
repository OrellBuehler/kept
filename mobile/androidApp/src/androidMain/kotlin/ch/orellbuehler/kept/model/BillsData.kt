package ch.orellbuehler.kept.model

import kotlinx.serialization.Serializable

/** What the PDF reader found in a document: "qr", "text" or "none", and the problems it noticed. */
@Serializable
data class BillExtraction(
    val source: String = "none",
    val warnings: List<String> = emptyList(),
)

/** One bill with its status, as the web's `BillWithStatus`. Amounts are minor units of [currency]. */
@Serializable
data class BillItem(
    val id: String,
    val kind: String = "invoice",
    val creditorName: String? = null,
    val creditorIban: String? = null,
    val amount: Long? = null,
    val currency: String = "",
    val issueDate: String? = null,
    val dueDate: String? = null,
    val reference: String? = null,
    val referenceType: String? = null,
    val message: String? = null,
    val invoiceNumber: String? = null,
    val cancelled: Boolean = false,
    val documentId: String? = null,
    val expectedAccountId: String? = null,
    val notes: String? = null,
    val taxYear: Int? = null,
    val externalUrl: String? = null,
    val extraction: BillExtraction? = null,
    val status: String = "open",
    val settled: Long = 0,
    val remaining: Long? = null,
    val overdue: Boolean = false,
    val dueInDays: Int? = null,
    val lastPaymentDate: String? = null,
    val allocationCount: Int = 0,
) {
    val isCreditNote: Boolean get() = kind == "credit_note"
}

/** A transaction as the bill pages show it. */
@Serializable
data class BillTransaction(
    val id: String,
    val accountId: String = "",
    val accountName: String = "",
    val bookingDate: String = "",
    val amount: Long = 0,
    val currency: String = "",
    val counterpartyName: String? = null,
    val description: String? = null,
    val reference: String? = null,
)

@Serializable
data class BillSuggestedBill(
    val id: String,
    val kind: String = "invoice",
    val creditorName: String? = null,
    val invoiceNumber: String? = null,
    val amount: Long? = null,
    val currency: String = "",
    val dueDate: String? = null,
)

/** A payment the server proposes for a bill. [amount] is signed in the bill's direction (negative: a refund). */
@Serializable
data class BillSuggestion(
    val billId: String,
    val transactionId: String,
    val rule: String = "reference",
    val confidence: String = "",
    val amount: Long = 0,
    val ambiguous: Boolean = false,
    /** Why it is ambiguous. Null from servers before 0.7, which do not say. */
    val otherBills: Int? = null,
    val otherPayments: Int? = null,
    val ibanMismatch: Boolean? = null,
    val auto: Boolean = false,
    val bill: BillSuggestedBill,
    val transaction: BillTransaction,
)

@Serializable
data class BillGroups(
    val overdue: List<BillItem> = emptyList(),
    val dueSoon: List<BillItem> = emptyList(),
    val awaitingRefund: List<BillItem> = emptyList(),
)

@Serializable
data class BillCounts(
    val total: Int = 0,
)

@Serializable
data class BillListQuery(
    val q: String = "",
    val status: String = "all",
    val page: Int = 1,
)

@Serializable
data class BillList(
    val items: List<BillItem> = emptyList(),
    val total: Int = 0,
    val page: Int = 1,
    val pageSize: Int = 25,
    val pageCount: Int = 1,
)

/** `GET pages/bills`. */
@Serializable
data class BillsPage(
    val today: String = "",
    val groups: BillGroups = BillGroups(),
    val suggestions: List<BillSuggestion> = emptyList(),
    val suggestionsTruncated: Boolean = false,
    val matchingFailed: Boolean = false,
    val counts: BillCounts = BillCounts(),
    val autoMatchPending: Int = 0,
    val query: BillListQuery = BillListQuery(),
    val list: BillList = BillList(),
    /** Still to pay, but not due soon. */
    val openLater: List<BillItem> = emptyList(),
) : PagedPage<BillsPage> {
    override val part: Int get() = list.page
    override val partCount: Int get() = list.pageCount

    override fun append(next: BillsPage): BillsPage {
        val items = (list.items + next.list.items).distinctBy { it.id }
        return copy(list = next.list.copy(items = items))
    }
}

@Serializable
data class BillAccountRef(
    val id: String,
    val name: String = "",
    val currency: String = "",
)

/** The bill fields read from a document, as the strings of the form (every one may be missing). */
@Serializable
data class BillDraft(
    val kind: String? = null,
    val creditorName: String? = null,
    val creditorIban: String? = null,
    val amount: String? = null,
    val currency: String? = null,
    val issueDate: String? = null,
    val dueDate: String? = null,
    val reference: String? = null,
    val referenceType: String? = null,
    val message: String? = null,
    val invoiceNumber: String? = null,
    val creditorStreet: String? = null,
    val creditorHouseNumber: String? = null,
    val creditorPostalCode: String? = null,
    val creditorTown: String? = null,
    val creditorCountry: String? = null,
)

/** What `endpoints/bills/read-code` makes of the text in a bill's QR code. */
@Serializable
data class BillCodeResult(
    val draft: BillDraft = BillDraft(),
    val extraction: BillExtraction? = null,
)

/** One payment slip of a PDF that has several; [number] is the `slip` query parameter of the new bill page. */
@Serializable
data class BillSlipOption(
    val number: Int,
    val page: Int = 0,
    val amount: Long? = null,
    val currency: String = "",
    val creditorName: String = "",
    val reference: String? = null,
    val message: String? = null,
    /** The slip the draft is filled in from. */
    val selected: Boolean = false,
    /** The bill already made from this slip. */
    val billId: String? = null,
)

/** `GET pages/bills/new`, with `?document=<id>` once a document was uploaded. */
@Serializable
data class BillNewPage(
    val accounts: List<BillAccountRef> = emptyList(),
    val draft: BillDraft? = null,
    val documentId: String? = null,
    val extraction: BillExtraction? = null,
    /** Empty unless the PDF has more than one slip. */
    val slips: List<BillSlipOption> = emptyList(),
)

@Serializable
data class BillLink(
    val id: String = "",
    val label: String = "",
    val url: String = "",
    val source: String = "",
)

@Serializable
data class BillAllocation(
    val id: String,
    val billId: String = "",
    val amount: Long = 0,
    val origin: String = "user",
    val transaction: BillTransaction,
)

/** A transaction that could pay the bill. [suggestedAmount] is what the form is pre-filled with. */
@Serializable
data class BillCandidate(
    val id: String,
    val accountId: String = "",
    val accountName: String = "",
    val bookingDate: String = "",
    val amount: Long = 0,
    val currency: String = "",
    val counterpartyName: String? = null,
    val description: String? = null,
    val reference: String? = null,
    val unallocated: Long = 0,
    val suggestedAmount: Long = 0,
    /** Why the server ranks it high. Not sent by older servers. */
    val sameAmount: Boolean = false,
    val sameCreditor: Boolean = false,
)

@Serializable
data class BillCandidates(
    val items: List<BillCandidate> = emptyList(),
    val total: Int = 0,
    val page: Int = 1,
    val pageSize: Int = 20,
    val pageCount: Int = 1,
)

@Serializable
data class BillDocument(
    val id: String,
    val fileName: String = "",
    val mimeType: String = "",
    val size: Long = 0,
)

/** `GET pages/bills/<id>`. */
@Serializable
data class BillDetailPage(
    val bill: BillItem,
    val links: List<BillLink> = emptyList(),
    val allocations: List<BillAllocation> = emptyList(),
    val suggestions: List<BillSuggestion> = emptyList(),
    val dismissed: List<BillTransaction> = emptyList(),
    val candidates: BillCandidates = BillCandidates(),
    val candidateQuery: String = "",
    val accounts: List<BillAccountRef> = emptyList(),
    val document: BillDocument? = null,
    /** How many payment slips of the bill's PDF no bill was made from yet. */
    val slipsWithoutBill: Int = 0,
) : PagedPage<BillDetailPage> {
    override val part: Int get() = candidates.page
    override val partCount: Int get() = candidates.pageCount

    override fun append(next: BillDetailPage): BillDetailPage {
        val items = (candidates.items + next.candidates.items).distinctBy { it.id }
        return copy(candidates = next.candidates.copy(items = items))
    }
}

/** The `data` of the `reextract` action: what the PDF yielded this time. */
@Serializable
data class BillReextractResult(
    val draft: BillDraft? = null,
    val extraction: BillExtraction? = null,
)

/** The `data` of the `matchNow` action. */
@Serializable
data class BillMatchResult(
    val matched: Int = 0,
)
