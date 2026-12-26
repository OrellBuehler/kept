package ch.orellbuehler.kept.model

import kotlinx.serialization.Serializable

/** `GET pages/bills/pay`: what can go into a payment file. Amounts are minor units of the bill's currency. */
@Serializable
data class PayBillsPage(
    val today: String = "",
    val bills: List<PayableBill> = emptyList(),
    val paidCheckFailed: Boolean = false,
    val preselected: List<String> = emptyList(),
    val accounts: List<PayingAccount> = emptyList(),
    val defaultAccountId: String? = null,
    val debtorName: String = "",
    val recentFiles: List<PaymentFileItem> = emptyList(),
)

@Serializable
data class PayableBill(
    val id: String,
    val creditorName: String? = null,
    val creditorIban: String? = null,
    val creditorStreet: String? = null,
    val creditorHouseNumber: String? = null,
    val creditorPostalCode: String? = null,
    val creditorTown: String? = null,
    val creditorCountry: String? = null,
    val documentId: String? = null,
    val currency: String = "CHF",
    val remaining: Long? = null,
    val dueDate: String? = null,
    val overdue: Boolean = false,
    /** What is missing before the bill can go into a file. */
    val problems: List<BillProblem> = emptyList(),
    val lastFile: LastPaymentFile? = null,
    val maybePaid: Boolean = false,
)

@Serializable
data class BillProblem(
    val code: String = "",
    val message: String = "",
)

@Serializable
data class LastPaymentFile(
    val createdAt: Long = 0,
)

@Serializable
data class PayingAccount(
    val id: String,
    val name: String = "",
    val currency: String = "CHF",
)

@Serializable
data class PaymentFileItem(
    val id: String,
    val createdAt: Long = 0,
    val accountName: String = "",
    val count: Int = 0,
)

/** What `fillAddresses` answers with. */
@Serializable
data class FilledAddresses(
    val filled: Int = 0,
    val notFound: Int = 0,
)
