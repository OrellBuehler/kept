package ch.orellbuehler.kept

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.IO
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.Serializable
import kotlinx.serialization.encodeToString
import kotlin.time.Clock
import kotlin.uuid.Uuid

/** A payment the server does not have yet: typed into the app, or a payment by card that the phone reported. */
@Serializable
data class QueuedPayment(
    /** The `requestId` it is sent with, so that a second try does not save it twice. */
    val id: String,
    val accountId: String,
    val accountName: String,
    /** The currency of the account. */
    val currency: String,
    /** What the form of a new payment sends. The amount is empty when the phone reported one in another currency. */
    val fields: Map<String, String>,
    /** The amount as the phone wrote it; null for a payment that was typed. */
    val paid: String? = null,
    /** Why it is not sent until the user looked at it. */
    val problem: String? = null,
) {
    val date: String get() = fields[DATE].orEmpty()

    /** Below zero for money out; null when it is not known in [currency]. */
    val minor: Long? get() = Amounts.parse(fields[AMOUNT].orEmpty(), currency)

    /** Who was paid, else what for; empty when the user gave neither. */
    val title: String get() = fields[PAYEE].orEmpty().ifBlank { fields[DESCRIPTION].orEmpty() }.trim()
}

data class PaymentQueueState(
    /** The oldest first. */
    val payments: List<QueuedPayment> = emptyList(),
    /** Counts the payments that got through later: a list of payments on screen is then out of date. */
    val sent: Int = 0,
) {
    /** Whether anything only waits for the server, and not for the user. */
    val unsent: Boolean get() = payments.any { it.problem == null }

    val problems: Int get() = payments.count { it.problem != null }
}

/**
 * New payments on their way to the server. Each is kept on the device first: the server is often out of reach where
 * something is bought. They outlive a session that ended by itself, but not signing out, and only their owner sees them.
 */
class PaymentQueue internal constructor(
    private val sdk: KeptSdk,
    private val files: SecretFiles,
    private val timeoutMillis: Long = 10_000,
    /** While the user waits and the last request found no server either. */
    private val shortTimeoutMillis: Long = 3_000,
) {
    private val lock = Mutex()
    private val sending = Mutex()
    private val mutableState = MutableStateFlow(PaymentQueueState())

    /** What waits, as [list] and every change since left it. */
    val state: StateFlow<PaymentQueueState> = mutableState.asStateFlow()

    @Serializable
    private data class Kept(
        val owner: String,
        val payments: List<QueuedPayment>,
    )

    /** What 0.10.0 wrote, when only payments by card were kept. */
    @Serializable
    private data class KeptCards(
        val owner: String,
        val payments: List<Card>,
    ) {
        @Serializable
        data class Card(
            val id: String,
            val accountId: String,
            val accountName: String,
            val currency: String,
            val minor: Long? = null,
            val paid: String,
            val merchant: String,
            val date: String,
            val note: String = "",
            val problem: String? = null,
        )

        fun upgraded() =
            Kept(
                owner,
                payments.map {
                    val fields = cardFields(it.minor, it.currency, it.merchant, it.date, it.note)
                    QueuedPayment(it.id, it.accountId, it.accountName, it.currency, fields, it.paid, it.problem)
                },
            )
    }

    /**
     * Adds what the form of a new payment holds, and keeps it on the device when the server cannot be reached
     * ([ActionResponse.waiting]). A refused form is a normal result, as with [KeptSdk.action].
     *
     * @param replaces the id of the waiting payment that was edited
     */
    @Throws(KeptException::class, CancellationException::class)
    suspend fun add(
        accountId: String,
        accountName: String,
        currency: String,
        form: FormBody,
        replaces: String? = null,
    ): ActionResponse =
        sending.withLock {
            val before = replaces?.let { id -> list().find { it.id == id } }
            if (replaces != null && before == null) return refusal("This payment is in Kept already. It was sent while you edited it.")
            // A new id: under the old one the server might have the payment as it was, and would leave it so.
            val id = Uuid.random().toString()
            val payment = QueuedPayment(id, accountId, accountName, currency.uppercase(), form.fields.toMap(), before?.paid)
            val problems = unreadable(payment)

            val kept = problems.isEmpty() && change { it.with(payment, inPlaceOf = before?.id) }
            val waitsUnder = if (kept) id else before?.id

            suspend fun leave(rest: QueuedPayment?) = waitsUnder?.let { waiting -> change { it.with(rest, inPlaceOf = waiting) } }

            val patience = if (sdk.reachable) timeoutMillis else shortTimeoutMillis
            when (val delivery = deliver(payment, patience, typedNow = before == null)) {
                is Delivery.Saved ->
                    delivery.response.also {
                        leave(null)
                        if (before != null) countSent()
                    }
                is Delivery.Refused -> delivery.response.also { leave(before) }
                is Delivery.Failed -> refusal(delivery.reason).also { leave(before) }
                Delivery.NoAnswer ->
                    when {
                        kept ->
                            ActionResponse(
                                ok = true,
                                message = null,
                                fieldErrors = emptyMap(),
                                json = "{}",
                                redirect = null,
                                waiting = true,
                            )
                        problems.isNotEmpty() -> refusal(problems.values.first(), problems)
                        else -> throw KeptException(KeptErrorKind.NETWORK, NOT_KEPT)
                    }
            }
        }

    /**
     * Keeps a payment by card and tries to send it. Null when the server has it, else what waits on the device: until the
     * server can be reached, or for the user when it has a [QueuedPayment.problem].
     *
     * @param amount as the phone writes it: "CHF 12.50", "12,50 €"
     * @param localSymbol the currency symbol of the phone's region, which stands for [localCurrency]
     */
    @Throws(KeptException::class, CancellationException::class)
    suspend fun logCard(
        accountId: String,
        accountName: String,
        currency: String,
        amount: String,
        merchant: String,
        date: String,
        localSymbol: String?,
        localCurrency: String?,
    ): QueuedPayment? {
        if (owner() == null) throw KeptException(KeptErrorKind.UNAUTHORIZED, "Sign in to continue.", 401)
        val paid =
            readPaidAmount(amount, currency, localSymbol, localCurrency)
                ?: throw KeptException(KeptErrorKind.REJECTED, "The phone did not pass on a readable amount. Add the payment by hand.")
        val own = currency.uppercase()
        val sameCurrency = paid.currency == own
        val text = amount.trim()
        val payment =
            QueuedPayment(
                id = Uuid.random().toString(),
                accountId = accountId,
                accountName = accountName,
                currency = own,
                fields =
                    cardFields(
                        paid.minor.takeIf { sameCurrency },
                        own,
                        merchant.trim().take(MAX_NAME),
                        date,
                        if (sameCurrency) "" else text,
                    ),
                paid = text,
                problem = if (sameCurrency) null else "Paid in another currency. Enter the amount in $own.",
            )
        val kept = change { it + payment }
        if (!kept) {
            if (payment.problem == null && deliver(payment) is Delivery.Saved) return null
            throw KeptException(KeptErrorKind.NETWORK, NOT_KEPT)
        }
        send()
        // The server may just have ended the session: then the payment waits for the next sign-in.
        return if (owner() == null) payment else list().find { it.id == payment.id }
    }

    /** What is not on the server yet, the oldest first. */
    suspend fun list(): List<QueuedPayment> = withContext(Dispatchers.IO) { lock.withLock { read().also(::show) } }

    /** Sends what waits for the server; stops when it cannot be reached. */
    suspend fun send() {
        sending.withLock {
            for (payment in list()) {
                if (payment.problem != null) continue
                when (val delivery = deliver(payment)) {
                    is Delivery.Saved -> {
                        change { all -> all.filter { it.id != payment.id } }
                        countSent()
                    }
                    is Delivery.Failed -> continue
                    Delivery.NoAnswer -> return
                    is Delivery.Refused -> {
                        val reason = delivery.response.message ?: REFUSED
                        change { all -> all.map { if (it.id == payment.id) it.copy(problem = reason) else it } }
                    }
                }
            }
        }
    }

    suspend fun remove(id: String) {
        change { all -> all.filter { it.id != id } }
    }

    /**
     * Renews the copy of what the form of a new payment offers, at most once a day, so that the form opens without a
     * connection even if it never was open before.
     */
    suspend fun prepareForm() {
        if (owner() == null) return
        val copy = sdk.copies.page(FORM_PATH, FORM_QUERY)
        if (copy != null && Clock.System.now().toEpochMilliseconds() - copy.loadedAtEpochMillis < DAY_MILLIS) return
        try {
            sdk.page(FORM_PATH, FORM_QUERY)
        } catch (e: KeptException) {
            // Out of reach or signed out: the next time the app comes to the front tries again.
        }
    }

    internal fun clear() {
        files.clear()
        show(emptyList())
    }

    private sealed interface Delivery {
        data class Saved(
            val response: ActionResponse,
        ) : Delivery

        /** The server had a problem of its own; the next payment may still get through. */
        data class Failed(
            val reason: String,
        ) : Delivery

        data object NoAnswer : Delivery

        data class Refused(
            val response: ActionResponse,
        ) : Delivery
    }

    /** @param typedNow the user is still at the form: one like it in a statement is then another payment */
    private suspend fun deliver(
        payment: QueuedPayment,
        patienceMillis: Long = timeoutMillis,
        typedNow: Boolean = false,
    ): Delivery {
        val form = FormBody()
        payment.fields.forEach { (name, value) -> form.set(name, value) }
        form.set("requestId", payment.id).check("typedNow", typedNow)
        return try {
            val response =
                withContext(Dispatchers.IO) {
                    withTimeoutOrNull(patienceMillis) { sdk.action("accounts/${payment.accountId}", "addTransaction", form) }
                }
            when {
                response == null -> Delivery.NoAnswer.also { sdk.gaveUpWaiting() }
                response.ok -> Delivery.Saved(response)
                else -> Delivery.Refused(response)
            }
        } catch (e: KeptException) {
            when (e.kind) {
                KeptErrorKind.NOT_FOUND -> Delivery.Refused(refusal("This account does not exist any more."))
                KeptErrorKind.FORBIDDEN, KeptErrorKind.REJECTED -> Delivery.Refused(refusal(e.message ?: REFUSED))
                KeptErrorKind.SERVER -> Delivery.Failed(e.message ?: REFUSED)
                else -> Delivery.NoAnswer
            }
        }
    }

    /** What the server would refuse in any case, by field. The rest has to wait for it. */
    private fun unreadable(payment: QueuedPayment): Map<String, String> =
        buildMap {
            if ((payment.minor ?: 0L) == 0L) put(AMOUNT, "Enter a valid amount, e.g. 12.50.")
            if (payment.date.isBlank()) put(DATE, "Enter a date.")
        }

    private fun refusal(
        message: String,
        fieldErrors: Map<String, String> = emptyMap(),
    ) = ActionResponse(ok = false, message = message, fieldErrors = fieldErrors, json = "{}", redirect = null)

    private fun owner(): String? = sdk.userId?.let { "${sdk.serverUrl}|$it" }

    /** False when the device could not keep the change. */
    private suspend fun change(edit: (List<QueuedPayment>) -> List<QueuedPayment>): Boolean =
        withContext(Dispatchers.IO) {
            lock.withLock {
                val owner = owner() ?: return@withLock false
                val before = read()
                val after = edit(before)
                val done =
                    when {
                        after == before -> true
                        after.isEmpty() -> {
                            files.remove(NAME)
                            true
                        }
                        else -> files.write(NAME, KeptJson.encodeToString(Kept(owner, after)))
                    }
                show(if (done) after else before)
                done
            }
        }

    private fun countSent() = mutableState.update { it.copy(sent = it.sent + 1) }

    private fun show(payments: List<QueuedPayment>) = mutableState.update { it.copy(payments = payments) }

    private fun read(): List<QueuedPayment> {
        val owner = owner() ?: return emptyList()
        val kept = files.read(NAME)?.let(::decode) ?: return emptyList()
        if (kept.owner == owner) return kept.payments
        files.remove(NAME)
        return emptyList()
    }

    private fun decode(text: String): Kept? =
        runCatching { KeptJson.decodeFromString<Kept>(text) }
            .recoverCatching { KeptJson.decodeFromString<KeptCards>(text).upgraded() }
            .getOrNull()

    companion object {
        /** The page with the accounts and categories of the form. Both apps load it exactly like this. */
        const val FORM_PATH = "payments"
        val FORM_QUERY = mapOf("pageSize" to "1")

        /** From when only payments by card were kept. */
        private const val NAME = "card-payments"

        /** What the server takes as a counterparty. */
        private const val MAX_NAME = 140
        private const val DAY_MILLIS = 24 * 60 * 60 * 1000L
        private const val REFUSED = "The server did not accept this payment."
        private const val NOT_KEPT = "The payment could not be sent or kept on this device. Try again later."
    }
}

private const val AMOUNT = "amount"
private const val DATE = "bookingDate"
private const val PAYEE = "counterpartyName"
private const val DESCRIPTION = "description"

/** With [new] where the payment [inPlaceOf] is, or at the end. */
private fun List<QueuedPayment>.with(
    new: QueuedPayment?,
    inPlaceOf: String?,
): List<QueuedPayment> = if (inPlaceOf == null) this + listOfNotNull(new) else mapNotNull { if (it.id == inPlaceOf) new else it }

private fun cardFields(
    minor: Long?,
    currency: String,
    merchant: String,
    date: String,
    note: String,
): Map<String, String> =
    mapOf(
        DATE to date,
        AMOUNT to if (minor == null) "" else "-" + Amounts.toInput(minor, currency),
        PAYEE to merchant,
        DESCRIPTION to if (merchant.isEmpty()) "Card payment" else "",
        "note" to note,
    )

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
