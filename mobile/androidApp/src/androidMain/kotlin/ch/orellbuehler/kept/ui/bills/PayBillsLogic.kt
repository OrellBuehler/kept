package ch.orellbuehler.kept.ui.bills

import ch.orellbuehler.kept.model.PayableBill
import java.time.DayOfWeek
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeParseException

/** How far ahead a due date still counts as "pay it now". */
const val DUE_SOON_DAYS = 30L

private fun day(date: String): LocalDate? =
    try {
        LocalDate.parse(date)
    } catch (e: DateTimeParseException) {
        null
    }

/** The Monday a weekend date moves to; null for a working day or no date. */
fun weekendMove(date: String): String? {
    val day = day(date) ?: return null
    return when (day.dayOfWeek) {
        DayOfWeek.SATURDAY -> day.plusDays(2).toString()
        DayOfWeek.SUNDAY -> day.plusDays(1).toString()
        else -> null
    }
}

fun nextWorkingDay(today: String): String {
    val next = day(today)?.plusDays(1)?.toString() ?: return today
    return weekendMove(next) ?: next
}

fun payableOnes(bills: List<PayableBill>): List<PayableBill> = bills.filter { it.problems.isEmpty() }

fun blockedOnes(bills: List<PayableBill>): List<PayableBill> = bills.filter { it.problems.isNotEmpty() }

/** The bills whose address can be read from their PDF. */
fun readableAddresses(bills: List<PayableBill>): List<String> =
    blockedOnes(bills)
        .filter { bill -> bill.documentId != null && bill.problems.all { it.code == "no_address" } }
        .map { it.id }

fun tickedByDefault(
    bill: PayableBill,
    today: String,
): Boolean {
    if (bill.problems.isNotEmpty() || bill.maybePaid || bill.lastFile != null) return false
    if (bill.overdue) return true
    val due = bill.dueDate ?: return false
    val last = day(today)?.plusDays(DUE_SOON_DAYS)?.toString() ?: return false
    return due <= last
}

fun initialSelection(
    bills: List<PayableBill>,
    preselected: List<String>,
    today: String,
): Set<String> = preselected.ifEmpty { bills.filter { tickedByDefault(it, today) }.map { it.id } }.toSet()

/** One total per currency, in the order the currencies first appear. */
fun currencyTotals(bills: List<PayableBill>): List<Pair<String, Long>> =
    bills.groupBy { it.currency }.map { (currency, of) -> currency to of.sumOf { it.remaining ?: 0 } }

/** The currencies the bank has to convert when paying from this account. */
fun convertedCurrencies(
    bills: List<PayableBill>,
    accountCurrency: String,
): List<String> = bills.map { it.currency }.distinct().filter { it != accountCurrency }

/** The fields of the web's download form, in order; `billIds` and `repeatBillIds` repeat. */
fun paymentFields(
    accountId: String,
    chosen: List<PayableBill>,
    debtorName: String,
    onOneDate: Boolean,
    date: String,
): List<Pair<String, String>> =
    buildList {
        add("accountId" to accountId)
        chosen.forEach { bill ->
            add("billIds" to bill.id)
            if (bill.lastFile != null) add("repeatBillIds" to bill.id)
        }
        add("debtorName" to debtorName)
        add("when" to if (onOneDate) "date" else "due")
        if (onOneDate) add("date" to date)
    }

/** The server's file name as a plain name that stays in its folder. */
fun paymentFileName(name: String?): String =
    name
        .orEmpty()
        .substringAfterLast('/')
        .substringAfterLast('\\')
        .replace(Regex("[^A-Za-z0-9._ -]"), "_")
        .trim(' ', '.')
        .takeLast(100)
        .ifEmpty { "kept-payments.xml" }

/** The day of an instant on this device, as `YYYY-MM-DD`. */
fun localDay(
    millis: Long,
    zone: ZoneId = ZoneId.systemDefault(),
): String =
    Instant
        .ofEpochMilli(millis)
        .atZone(zone)
        .toLocalDate()
        .toString()
