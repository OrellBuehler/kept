package ch.orellbuehler.kept.ui.bills

import ch.orellbuehler.kept.model.BillProblem
import ch.orellbuehler.kept.model.LastPaymentFile
import ch.orellbuehler.kept.model.PayableBill
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

private const val TODAY = "2026-12-24"

class PayBillsLogicTest {
    private val noAddress = BillProblem("no_address")
    private val noIban = BillProblem("no_iban")

    private fun bill(id: String) = PayableBill(id, remaining = 1000, dueDate = "2026-12-30")

    @Test
    fun ticksWhatIsOverdueOrDueWithin30Days() {
        val bills =
            listOf(
                bill("overdue").copy(overdue = true, dueDate = "2026-11-01"),
                bill("soon").copy(dueDate = "2027-01-23"),
                bill("later").copy(dueDate = "2027-01-24"),
                bill("undated").copy(dueDate = null),
                bill("paid").copy(maybePaid = true),
                bill("filed").copy(lastFile = LastPaymentFile()),
                bill("blocked").copy(problems = listOf(noIban)),
            )
        assertEquals(setOf("overdue", "soon"), initialSelection(bills, emptyList(), TODAY))
        assertEquals(setOf("later"), initialSelection(bills, listOf("later"), TODAY))
    }

    @Test
    fun groupsBillsAndFindsAddressesToRead() {
        val bills =
            listOf(
                bill("ok"),
                bill("pdf").copy(problems = listOf(noAddress), documentId = "d"),
                bill("typed").copy(problems = listOf(noAddress)),
                bill("more").copy(problems = listOf(noAddress, noIban), documentId = "d"),
            )
        assertEquals(listOf("ok"), payableOnes(bills).map { it.id })
        assertEquals(listOf("pdf", "typed", "more"), blockedOnes(bills).map { it.id })
        assertEquals(listOf("pdf"), readableAddresses(bills))
    }

    @Test
    fun addsUpEachCurrency() {
        val bills = listOf(bill("a"), bill("b").copy(currency = "EUR", remaining = 5), bill("c").copy(remaining = 20))
        assertEquals(listOf("CHF" to 1020L, "EUR" to 5L), currencyTotals(bills))
        assertEquals(emptyList(), currencyTotals(emptyList()))
        assertEquals(listOf("EUR"), convertedCurrencies(bills, "CHF"))
    }

    @Test
    fun movesWeekendsToMonday() {
        assertEquals("2026-12-28", weekendMove("2026-12-26"))
        assertEquals("2026-12-28", weekendMove("2026-12-27"))
        assertNull(weekendMove("2026-12-28"))
        assertNull(weekendMove(""))
        assertEquals("2026-12-28", nextWorkingDay("2026-12-25"))
        assertEquals("2026-12-29", nextWorkingDay("2026-12-28"))
    }

    @Test
    fun sendsTheFieldsOfTheWebForm() {
        val chosen = listOf(bill("a"), bill("b").copy(lastFile = LastPaymentFile()))
        assertEquals(
            listOf("accountId" to "x", "billIds" to "a", "billIds" to "b", "repeatBillIds" to "b", "debtorName" to "n", "when" to "due"),
            paymentFields("x", chosen, "n", onOneDate = false, date = TODAY),
        )
        assertEquals(
            listOf("when" to "date", "date" to TODAY),
            paymentFields("x", emptyList(), "n", onOneDate = true, date = TODAY).takeLast(2),
        )
    }

    @Test
    fun keepsTheFileNameInItsFolder() {
        assertEquals("payments-1.xml", paymentFileName("payments-1.xml"))
        assertEquals("a_b.xml", paymentFileName("../../a:b.xml"))
        assertEquals("kept-payments.xml", paymentFileName(".."))
        assertEquals("kept-payments.xml", paymentFileName(null))
    }
}
