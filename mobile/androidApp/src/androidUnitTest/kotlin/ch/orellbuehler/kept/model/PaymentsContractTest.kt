package ch.orellbuehler.kept.model

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class PaymentsContractTest {
    @Test
    fun decodesThePayments() {
        val page = Contract.page<PaymentsPage>("payments")
        assertEquals(10, page.today.length)
        val list = page.transactions
        assertTrue(list.items.isNotEmpty())
        assertTrue(list.total >= list.items.size)
        assertTrue(list.page >= 1 && list.pageSize > 0 && list.pageCount >= 1)
        assertTrue(
            list.items.all {
                it.id.isNotEmpty() &&
                    it.accountId.isNotEmpty() &&
                    it.accountName.isNotEmpty() &&
                    it.currency.isNotEmpty()
            },
        )
        assertTrue(list.items.any { it.amount < 0 })
        assertTrue(list.items.any { it.counterpartyName == null && it.description != null })
        assertTrue(list.items.any { it.categoryName != null && it.categoryId != null })
        assertTrue(list.items.any { it.categoryId == null && it.categoryName == null })
        assertTrue(list.items.any { it.splits.isNotEmpty() && it.receipts == 1 })
        assertTrue(list.items.any { it.splits.isEmpty() && it.receipts == 0 })
        assertTrue(page.totals.size >= 2)
        assertTrue(page.totals.all { it.currency.isNotEmpty() && it.count > 0 && it.inflow >= 0 && it.outflow <= 0 })
        assertEquals(90, page.upcomingDays)
        assertTrue(page.upcoming.any { it.source == "bill" && it.ref != null })
        assertTrue(page.upcoming.any { it.source == "planned" })
        assertNotNull(page.upcoming.first().accountName)
        assertTrue(page.accounts.any { it.type == "credit_card" })
        assertTrue(page.accounts.all { it.id.isNotEmpty() && it.name.isNotEmpty() })
        assertTrue(page.categories.any { it.parentId != null })
        assertNull(page.categories.first { it.parentId == null }.parentId)
        assertTrue(page.filterErrors.isEmpty())
        assertEquals("", page.filters.atLeast)
        assertEquals("", page.filters.atMost)
        assertTrue(page.totals.any { (it.transfers?.count ?: 0) > 0 })
    }

    @Test
    fun readsThePlainAmountsAndTheTransfersOfNewerServers() {
        val page =
            ApiJson.decodeFromString<PaymentsPage>(
                """{"filters":{"atLeast":"50","atMost":""},""" +
                    """"totals":[{"currency":"CHF","count":3,"inflow":500,"outflow":-200,""" +
                    """"transfers":{"count":1,"inflow":100,"outflow":0}}]}""",
            )
        assertEquals("50", page.filters.atLeast)
        assertEquals("", page.filters.atMost)
        assertEquals(
            1,
            page.totals
                .single()
                .transfers
                ?.count,
        )
        val older = ApiJson.decodeFromString<PaymentsPage>("""{"filters":{},"totals":[{"currency":"CHF"}]}""")
        assertNull(older.filters.atLeast)
        assertNull(older.totals.single().transfers)
    }
}
