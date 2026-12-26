package ch.orellbuehler.kept

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.IO
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.Serializable
import kotlinx.serialization.encodeToString
import kotlin.uuid.Uuid

/** A payment by card that the phone reported and the server does not have yet. */
@Serializable
data class CardPayment(
    /** The `requestId` it is sent with, so that a second try does not save it twice. */
    val id: String,
    val accountId: String,
    val accountName: String,
    /** The currency of the account. */
    val currency: String,
    /** In [currency]; null when it was paid in another one. */
    val minor: Long?,
    /** The amount as the phone wrote it. */
    val paid: String,
    /** Empty when the phone did not say. */
    val merchant: String,
    val date: String,
    val note: String = "",
    /** Why it is not sent until the user looked at it. */
    val problem: String? = null,
)

/**
 * Payments by card on their way to the server. Each is kept on the device first: the server is often out of reach where
 * something is bought. They outlive a session that ended by itself, but not signing out, and only their owner sees them.
 */
class CardPayments internal constructor(
    private val sdk: KeptSdk,
    private val files: SecretFiles,
    private val timeoutMillis: Long = 10_000,
) {
    private val lock = Mutex()
    private val sending = Mutex()

    @Serializable
    private data class Kept(
        val owner: String,
        val payments: List<CardPayment>,
    )

    /**
     * Keeps a payment and tries to send it. Null when the server has it, else what waits on the device: until the server
     * can be reached, or for the user when it has a [CardPayment.problem].
     *
     * @param amount as the phone writes it: "CHF 12.50", "12,50 €"
     * @param localSymbol the currency symbol of the phone's region, which stands for [localCurrency]
     */
    @Throws(KeptException::class, CancellationException::class)
    suspend fun log(
        accountId: String,
        accountName: String,
        currency: String,
        amount: String,
        merchant: String,
        date: String,
        localSymbol: String?,
        localCurrency: String?,
    ): CardPayment? {
        if (owner() == null) throw KeptException(KeptErrorKind.UNAUTHORIZED, "Sign in to continue.", 401)
        val paid =
            readPaidAmount(amount, currency, localSymbol, localCurrency)
                ?: throw KeptException(KeptErrorKind.REJECTED, "The phone did not pass on a readable amount. Add the payment by hand.")
        val sameCurrency = paid.currency == currency.uppercase()
        val text = amount.trim()
        val payment =
            CardPayment(
                id = Uuid.random().toString(),
                accountId = accountId,
                accountName = accountName,
                currency = currency.uppercase(),
                minor = paid.minor.takeIf { sameCurrency },
                paid = text,
                merchant = merchant.trim().take(MAX_NAME),
                date = date,
                note = if (sameCurrency) "" else text,
                problem = if (sameCurrency) null else "Paid in another currency. Enter the amount in ${currency.uppercase()}.",
            )
        val kept = change { it + payment }
        if (!kept) {
            if (payment.problem == null && deliver(payment) == Delivery.Saved) return null
            throw KeptException(KeptErrorKind.NETWORK, "The payment could not be sent or kept on this device. Add it by hand.")
        }
        send()
        // The server may just have ended the session: then the payment waits for the next sign-in.
        return if (owner() == null) payment else list().find { it.id == payment.id }
    }

    /** What is not on the server yet, the oldest first. */
    suspend fun list(): List<CardPayment> = withContext(Dispatchers.IO) { lock.withLock { read() } }

    /** Sends what waits for the server; stops when it cannot be reached. */
    suspend fun send() {
        sending.withLock {
            for (payment in list()) {
                if (payment.problem != null) continue
                when (val delivery = deliver(payment)) {
                    Delivery.Saved -> change { all -> all.filter { it.id != payment.id } }
                    Delivery.Failed -> continue
                    Delivery.NoAnswer -> return
                    is Delivery.Refused ->
                        change { all -> all.map { if (it.id == payment.id) it.copy(problem = delivery.reason) else it } }
                }
            }
        }
    }

    /** Sends a payment that has a problem with the amount the user typed. */
    @Throws(KeptException::class, CancellationException::class)
    suspend fun complete(
        id: String,
        currency: String,
        amount: String,
    ) {
        val minor =
            Amounts.parse(amount, currency)?.takeIf { it > 0 }
                ?: throw KeptException(KeptErrorKind.REJECTED, "Enter an amount above zero, for example 12.50.")
        change { all -> all.map { if (it.id == id) it.copy(minor = minor, problem = null) else it } }
        send()
    }

    suspend fun remove(id: String) {
        change { all -> all.filter { it.id != id } }
    }

    internal fun clear() = files.clear()

    private sealed interface Delivery {
        data object Saved : Delivery

        /** The server had a problem of its own; the next payment may still get through. */
        data object Failed : Delivery

        data object NoAnswer : Delivery

        data class Refused(
            val reason: String,
        ) : Delivery
    }

    private suspend fun deliver(payment: CardPayment): Delivery {
        val minor = payment.minor ?: return Delivery.Refused("The amount is missing.")
        val form =
            FormBody()
                .set("requestId", payment.id)
                .set("bookingDate", payment.date)
                .set("amount", "-" + Amounts.toInput(minor, payment.currency))
                .set("counterpartyName", payment.merchant)
                .set("description", if (payment.merchant.isEmpty()) "Card payment" else "")
                .set("note", payment.note)
        return try {
            val response =
                withContext(Dispatchers.IO) {
                    withTimeoutOrNull(timeoutMillis) { sdk.action("accounts/${payment.accountId}", "addTransaction", form) }
                }
            when {
                response == null -> Delivery.NoAnswer
                response.ok -> Delivery.Saved
                else -> Delivery.Refused(response.message ?: "The server did not accept this payment.")
            }
        } catch (e: KeptException) {
            when (e.kind) {
                KeptErrorKind.NOT_FOUND -> Delivery.Refused("This account does not exist any more.")
                KeptErrorKind.FORBIDDEN, KeptErrorKind.REJECTED -> Delivery.Refused(e.message ?: "The server did not accept this payment.")
                KeptErrorKind.SERVER -> Delivery.Failed
                else -> Delivery.NoAnswer
            }
        }
    }

    private fun owner(): String? = sdk.userId?.let { "${sdk.serverUrl}|$it" }

    /** False when the device could not keep the change. */
    private suspend fun change(edit: (List<CardPayment>) -> List<CardPayment>): Boolean =
        withContext(Dispatchers.IO) {
            lock.withLock {
                val owner = owner() ?: return@withLock false
                val before = read()
                val after = edit(before)
                when {
                    after == before -> true
                    after.isEmpty() -> {
                        files.remove(NAME)
                        true
                    }
                    else -> files.write(NAME, KeptJson.encodeToString(Kept(owner, after)))
                }
            }
        }

    private fun read(): List<CardPayment> {
        val owner = owner() ?: return emptyList()
        val kept =
            files.read(NAME)?.let { runCatching { KeptJson.decodeFromString<Kept>(it) }.getOrNull() } ?: return emptyList()
        if (kept.owner == owner) return kept.payments
        files.remove(NAME)
        return emptyList()
    }

    private companion object {
        const val NAME = "card-payments"

        /** What the server takes as a counterparty. */
        const val MAX_NAME = 140
    }
}

internal data class PaidAmount(
    /** An ISO 4217 code, or the symbol as it stands when it is not known. */
    val currency: String,
    val minor: Long,
)

private const val SPACES = " \u00A0\u202F\u2009"
private val numberInText = Regex("\\d(?:[\\d.,'’$SPACES]*\\d)?")
private val symbols =
    mapOf(
        "€" to "EUR",
        "£" to "GBP",
        "$" to "USD",
        "¥" to "JPY",
        "FR" to "CHF",
        "SFR" to "CHF",
        "US$" to "USD",
        "CA$" to "CAD",
        "A$" to "AUD",
        "AU$" to "AUD",
        "NZ$" to "NZD",
        "HK$" to "HKD",
    )

/**
 * Reads an amount that a phone wrote in the format of its region. Null when it holds no amount above zero. Without a
 * currency it counts as [accountCurrency].
 */
internal fun readPaidAmount(
    text: String,
    accountCurrency: String,
    localSymbol: String?,
    localCurrency: String?,
): PaidAmount? {
    val number = numberInText.find(text) ?: return null
    val rest = text.removeRange(number.range)
    if (rest.any { it.isDigit() || it in "-−(" }) return null
    val symbol = plainSymbol(rest)
    val currency =
        when {
            symbol.isEmpty() -> accountCurrency.uppercase()
            localCurrency != null && localSymbol != null && symbol == plainSymbol(localSymbol) -> localCurrency.uppercase()
            else -> symbols[symbol] ?: symbol
        }
    val minor = minorUnits(number.value, Amounts.exponent(currency)) ?: return null
    return PaidAmount(currency, minor)
}

/** Without spaces, dots ("Fr.") and the marks that set the direction of writing. */
private fun plainSymbol(text: String): String =
    text.filterNot { it.isWhitespace() || it in SPACES || it in ".\u200E\u200F\u061C" }.uppercase()

private fun minorUnits(
    number: String,
    decimals: Int,
): Long? {
    val compact = number.filter { it.isDigit() || it == '.' || it == ',' }
    val last = compact.indexOfLast { !it.isDigit() }
    val separators = compact.filterNot { it.isDigit() }
    // "1,234" and "1.234.567" group thousands; "1.234,50" ends in decimals.
    val grouped = separators.toSet().size == 1 && (separators.length > 1 || (compact.length - last == 4 && decimals != 3))
    val decimalAt = if (last < 0 || grouped) compact.length else last
    val whole = compact.substring(0, decimalAt).filter { it.isDigit() }
    val fraction = compact.substring(decimalAt).filter { it.isDigit() }.trimEnd('0')
    if (fraction.length > decimals || whole.length > 12) return null
    return (whole + fraction.padEnd(decimals, '0')).toLongOrNull()?.takeIf { it > 0 }
}
