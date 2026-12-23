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
)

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
)

@Serializable
data class PaymentsTotal(
    val currency: String = "",
    val count: Int = 0,
    val inflow: Long = 0,
    val outflow: Long = 0,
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
