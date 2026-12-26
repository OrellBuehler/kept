package ch.orellbuehler.kept.model

import kotlinx.serialization.Serializable

/** `GET pages/payments?…`: every transaction of every account, what is expected, and the totals. Amounts are minor units. */
@Serializable
data class PaymentsPage(
    val today: String = "",
    val transactions: PaymentsList = PaymentsList(),
    /** Money in and out of everything the filters match, one entry per currency. */
    val totals: List<PaymentsTotal> = emptyList(),
    val upcoming: List<PaymentsUpcoming> = emptyList(),
    val upcomingDays: Int = 90,
    val accounts: List<PaymentsAccount> = emptyList(),
    val categories: List<PaymentsCategory> = emptyList(),
    val filterErrors: Map<String, List<String>> = emptyMap(),
    val filters: PaymentsFilterEcho = PaymentsFilterEcho(),
) : PagedPage<PaymentsPage> {
    override val part: Int get() = transactions.page
    override val partCount: Int get() = transactions.pageCount

    override fun append(next: PaymentsPage): PaymentsPage {
        val items = (transactions.items + next.transactions.items).distinctBy { it.id }
        return copy(transactions = next.transactions.copy(items = items))
    }
}

@Serializable
data class PaymentsList(
    val items: List<PaymentsTx> = emptyList(),
    val total: Int = 0,
    val page: Int = 1,
    val pageSize: Int = 50,
    val pageCount: Int = 1,
)

@Serializable
data class PaymentsTx(
    val id: String = "",
    val accountId: String = "",
    val accountName: String = "",
    val accountType: String = "",
    val bookingDate: String = "",
    val amount: Long = 0,
    val currency: String = "",
    val counterpartyName: String? = null,
    val description: String? = null,
    val categoryId: String? = null,
    val categoryName: String? = null,
    val splits: List<PaymentsSplit> = emptyList(),
    /** How many files are attached. */
    val receipts: Int = 0,
)

@Serializable
data class PaymentsSplit(
    val id: String = "",
)

@Serializable
data class PaymentsTotal(
    val currency: String = "",
    val count: Int = 0,
    val inflow: Long = 0,
    val outflow: Long = 0,
    /** Transfers between own accounts counted in the figures above; null from older servers. */
    val transfers: PaymentsTransfers? = null,
)

@Serializable
data class PaymentsTransfers(
    val count: Int = 0,
    val inflow: Long = 0,
    val outflow: Long = 0,
)

/** What the server read from the plain amount filters; null from older servers, which do not know them. */
@Serializable
data class PaymentsFilterEcho(
    val atLeast: String? = null,
    val atMost: String? = null,
)

/** Not booked yet: [source] is "bill" ([ref] is the bill id), "recurring" or "planned". */
@Serializable
data class PaymentsUpcoming(
    val date: String = "",
    val amount: Long = 0,
    val currency: String = "",
    val accountId: String? = null,
    val accountName: String? = null,
    val source: String = "",
    val label: String = "",
    val ref: String? = null,
)

@Serializable
data class PaymentsAccount(
    val id: String = "",
    val name: String = "",
    val type: String = "",
    val currency: String = "",
    val archived: Boolean = false,
)

@Serializable
data class PaymentsCategory(
    val id: String = "",
    val name: String = "",
    val parentId: String? = null,
)

/** What the action `categorize` answers. */
@Serializable
data class PaymentsCategorized(
    val categorized: Int = 0,
)
