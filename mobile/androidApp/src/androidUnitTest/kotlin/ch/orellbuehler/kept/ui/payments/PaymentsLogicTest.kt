package ch.orellbuehler.kept.ui.payments

import ch.orellbuehler.kept.model.PaymentsCategory
import ch.orellbuehler.kept.model.PaymentsTx
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class PaymentsLogicTest {
    @Test
    fun theDefaultQueryAsksForNewestFirstAndNothingElse() {
        val query = PaymentsQuery()
        assertEquals(mapOf("sort" to "date", "order" to "desc"), query.toParams())
        assertFalse(query.hasFilters)
    }

    @Test
    fun filtersAreSentAsTheWebReadsThem() {
        val query =
            PaymentsQuery(
                accountIds = listOf("a1", "a2"),
                category = " c1 ",
                from = "2026-01-01",
                to = "2026-02-01",
                q = " shop ",
                min = "-10",
                max = "5.50",
                direction = "out",
                sort = PaymentsSort.AMOUNT,
                descending = false,
                page = 3,
            )
        assertEquals(
            mapOf(
                "account" to "a1,a2",
                "category" to "c1",
                "from" to "2026-01-01",
                "to" to "2026-02-01",
                "q" to "shop",
                "min" to "-10",
                "max" to "5.50",
                "direction" to "out",
                "sort" to "amount",
                "order" to "asc",
                "page" to "3",
            ),
            query.toParams(),
        )
        assertEquals(8, query.filterCount)
    }

    @Test
    fun uncategorizedIsLeftOutWhileACategoryIsChosen() {
        assertEquals("true", PaymentsQuery(uncategorized = true).toParams()["uncategorized"])
        val both = PaymentsQuery(category = "c1", uncategorized = true).toParams()
        assertNull(both["uncategorized"])
        assertEquals("c1", both["category"])
    }

    @Test
    fun theCategoryChoiceRoundTrips() {
        val none = PaymentsQuery().withCategoryChoice(UNCATEGORIZED)
        assertTrue(none.uncategorized)
        assertEquals(UNCATEGORIZED, categoryChoice(none))
        val one = none.withCategoryChoice("c1")
        assertFalse(one.uncategorized)
        assertEquals("c1", categoryChoice(one))
        assertEquals("", categoryChoice(one.withCategoryChoice("")))
    }

    @Test
    fun pickingASortStartsInItsNaturalDirectionOnTheFirstPage() {
        val byName = PaymentsQuery(page = 4).sortedBy(PaymentsSort.COUNTERPARTY)
        assertEquals("counterparty", byName.toParams()["sort"])
        assertEquals("asc", byName.toParams()["order"])
        assertNull(byName.toParams()["page"])
        assertEquals("desc", byName.sortedBy(PaymentsSort.AMOUNT).toParams()["order"])
    }

    @Test
    fun clearingKeepsTheSort() {
        val cleared = PaymentsQuery(q = "x", direction = "in", sort = PaymentsSort.ACCOUNT, descending = true).cleared()
        assertFalse(cleared.hasFilters)
        assertEquals(PaymentsSort.ACCOUNT, cleared.sort)
        assertTrue(cleared.descending)
    }

    @Test
    fun aRowIsCalledAfterTheCounterpartyElseTheDescription() {
        assertEquals("Shop", paymentTitle(PaymentsTx(counterpartyName = "Shop", description = "Weekly")))
        assertEquals("Weekly", paymentTitle(PaymentsTx(counterpartyName = " ", description = "Weekly")))
        assertEquals("Weekly", paymentTitle(PaymentsTx(description = "Weekly")))
        assertNull(paymentTitle(PaymentsTx()))
    }

    @Test
    fun categoriesAreListedUnderTheirParent() {
        val categories =
            listOf(
                PaymentsCategory("g", "Groceries", "f"),
                PaymentsCategory("h", "Health"),
                PaymentsCategory("f", "Food"),
                PaymentsCategory("r", "Restaurants", "f"),
                PaymentsCategory("o", "Orphan", "gone"),
            )
        assertEquals(
            listOf("Food", "Food / Groceries", "Food / Restaurants", "Health", "Orphan"),
            categoryOptions(categories).map { it.label },
        )
        assertEquals("Food / Groceries", categoryLabel("g", categories))
        assertEquals("", categoryLabel("missing", categories))
    }

    @Test
    fun accountsToggleInAndOut() {
        assertEquals(listOf("a"), emptyList<String>().toggled("a"))
        assertEquals(listOf("a", "b"), listOf("a").toggled("b"))
        assertEquals(listOf("b"), listOf("a", "b").toggled("a"))
    }
}
