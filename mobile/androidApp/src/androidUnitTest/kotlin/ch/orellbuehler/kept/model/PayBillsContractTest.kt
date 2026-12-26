package ch.orellbuehler.kept.model

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

class PayBillsContractTest {
    @Test
    fun decodesThePayableBills() {
        val page = Contract.page<PayBillsPage>("bills.pay")
        assertEquals(10, page.today.length)
        assertTrue(page.bills.any { it.problems.isEmpty() && it.documentId != null })
        assertTrue(page.bills.any { bill -> bill.problems.any { it.code == "no_address" && it.message.isNotEmpty() } })
        assertNotNull(page.bills.firstNotNullOfOrNull { it.lastFile })
        assertTrue(page.bills.any { it.maybePaid && it.overdue })
        assertNotNull(page.defaultAccountId)
        assertTrue(page.accounts.all { it.name.isNotEmpty() && it.currency.isNotEmpty() })
        assertTrue(page.debtorName.isNotEmpty())
        assertEquals(1, page.recentFiles.first().count)
    }
}
