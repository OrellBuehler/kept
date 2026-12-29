package ch.orellbuehler.kept.ui.payments

import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.PaymentsAccount
import ch.orellbuehler.kept.model.PaymentsCategory
import ch.orellbuehler.kept.model.PaymentsList
import ch.orellbuehler.kept.model.PaymentsPage
import ch.orellbuehler.kept.model.PaymentsTotal
import ch.orellbuehler.kept.model.PaymentsTransfers
import ch.orellbuehler.kept.model.PaymentsTx
import ch.orellbuehler.kept.ui.nav.Routes
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class PaymentsLogicTest {
    @Test
    fun anUpcomingRecurringPaymentIsNamedAndLeadsToTheRecurringOnes() {
        assertEquals(R.string.payments_source_recurring, upcomingSourceLabel("recurring"))
        assertEquals(Routes.RECURRING, upcomingRoute("recurring", "series-1"))
        assertEquals(Routes.bill("b1"), upcomingRoute("bill", "b1"))
        assertNull(upcomingRoute("planned", "p1"))
    }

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
    fun pickingASortStartsInItsNaturalDirection() {
        val byName = PaymentsQuery().sortedBy(PaymentsSort.COUNTERPARTY)
        assertEquals("counterparty", byName.toParams()["sort"])
        assertEquals("asc", byName.toParams()["order"])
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
    fun rowsAreGroupedByDayOnlyWhenSortedByDate() {
        val rows = listOf("2026-01-03", "2026-01-03", "2026-01-01").mapIndexed { i, day -> PaymentsTx(id = "$i", bookingDate = day) }
        assertEquals(listOf("2026-01-03" to 2, "2026-01-01" to 1), paymentGroups(rows, byDay = true).map { it.day to it.items.size })
        assertEquals(listOf(null to 3), paymentGroups(rows, byDay = false).map { it.day to it.items.size })
    }

    @Test
    fun theNextPartGoesBelowTheRowsAlreadyShown() {
        fun part(
            number: Int,
            vararg ids: String,
        ) = PaymentsPage(
            transactions =
                PaymentsList(
                    ids.map {
                        PaymentsTx(id = it)
                    },
                    total = 3,
                    page = number,
                    pageCount = 2,
                ),
            upcomingDays = number,
        )
        val both = part(1, "a", "b").append(part(2, "b", "c"))
        assertEquals(listOf("a", "b", "c"), both.transactions.items.map { it.id })
        assertEquals(2, both.part)
        assertEquals(1, both.upcomingDays)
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

    @Test
    fun sendsOneFieldPerPickedPayment() {
        assertEquals(
            listOf("transactionId" to "a", "transactionId" to "b", "categoryId" to "c1"),
            categorizeFields(listOf("a", "b"), "c1"),
        )
        assertEquals(listOf("transactionId" to "a", "categoryId" to ""), categorizeFields(listOf("a"), null))
    }

    @Test
    fun readsHowManyPaymentsGotTheCategory() {
        assertEquals(2, categorizedCount("""{"success":true,"action":"categorize","categorized":2}"""))
        assertNull(categorizedCount("not json"))
    }

    /** What the list asks for after a row was tapped, without the default sort. */
    private fun linked(route: String?) = linkedQuery(route!!.removePrefix("payments/filtered/")).toParams() - "sort" - "order"

    @Test
    fun aSpendingOrBudgetRowLeadsToItsCategoryInOneCurrencyWithoutOwnTransfers() {
        assertEquals(
            mapOf("category" to "c1", "currency" to "CHF", "transfers" to "false", "from" to "2026-02-01", "to" to "2026-02-28"),
            linked(monthCategoryRoute("c1", "CHF", "2026-02")),
        )
        assertNull(monthCategoryRoute("c1", "CHF", ""))
    }

    @Test
    fun theDashboardsUncategorizedLineLeadsToTheMoneyOutOfTheMonth() {
        assertEquals(
            mapOf("uncategorized" to "true", "direction" to "out", "from" to "2026-02-01", "to" to "2026-02-28"),
            linked(monthUncategorizedRoute("2026-02")),
        )
        assertNull(monthUncategorizedRoute(""))
    }

    @Test
    fun sortingSearchingAndExportingKeepTheLinksFilters() {
        val link = PaymentsQuery(category = "c1", currency = "CHF", direct = true, transfers = false)
        val kept = mapOf("category" to "c1", "currency" to "CHF", "direct" to "true", "transfers" to "false")
        listOf(link, link.sortedBy(PaymentsSort.AMOUNT), link.copy(q = "shop")).forEach {
            assertEquals(kept, it.toParams().filterKeys { key -> key in kept })
        }
        assertEquals(4, link.filterCount)
        assertEquals(PaymentsQuery(), link.cleared())
    }

    @Test
    fun anotherCategoryDropsWithoutSubcategoriesButKeepsTheOtherFilters() {
        val link = PaymentsQuery(category = "c1", currency = "CHF", direct = true, transfers = false)
        assertEquals(link, link.withCategoryChoice("c1"))
        listOf("c2", "", UNCATEGORIZED).forEach {
            val other = link.withCategoryChoice(it)
            assertFalse(other.direct)
            assertEquals("CHF", other.currency)
            assertFalse(other.transfers)
        }
        assertNull(PaymentsQuery(direct = true).toParams()["direct"])
    }

    @Test
    fun theTotalsSayWhatHappensToOwnTransfers() {
        assertEquals(R.string.payments_totals_note, totalsNote(PaymentsQuery()))
        assertEquals(R.string.payments_totals_note_no_transfers, totalsNote(PaymentsQuery(transfers = false)))
        assertEquals(R.string.payments_totals_note_uncategorized, totalsNote(PaymentsQuery(uncategorized = true)))
    }

    @Test
    fun aMonthRunsFromItsFirstToItsLastDay() {
        assertEquals("2028-02-01" to "2028-02-29", monthRange("2028-02"))
        assertEquals("2026-12-01" to "2026-12-31", monthRange("2026-12"))
        assertNull(monthRange(""))
    }

    @Test
    fun plainAmountsAreSentAndCountAsFilters() {
        val query = PaymentsQuery(atLeast = " 50 ", atMost = "100")
        assertEquals(mapOf("atLeast" to "50", "atMost" to "100", "sort" to "date", "order" to "desc"), query.toParams())
        assertEquals(2, query.filterCount)
        assertEquals(PaymentsQuery(), query.cleared())
    }

    @Test
    fun everySortChoiceRoundTrips() {
        PaymentsOrder.entries.forEach { assertEquals(it, orderOf(PaymentsQuery().ordered(it))) }
        assertTrue(PaymentsQuery().defaultSort)
        assertFalse(PaymentsQuery().ordered(PaymentsOrder.OLDEST).defaultSort)
    }

    @Test
    fun theDatePresetsRunOverWholeMonthsAndYears() {
        assertEquals("2028-02-01" to "2028-02-29", presetRange(DatePreset.THIS_MONTH, "2028-02-10"))
        assertEquals("2025-12-01" to "2025-12-31", presetRange(DatePreset.LAST_MONTH, "2026-01-31"))
        assertEquals("2026-01-01" to "2026-12-31", presetRange(DatePreset.THIS_YEAR, "2026-06-15"))
        assertNull(presetRange(DatePreset.THIS_MONTH, ""))
    }

    @Test
    fun ownTransfersAreTakenOutOfTheTotals() {
        val total =
            PaymentsTotal("CHF", count = 5, inflow = 1_000, outflow = -900, transfers = PaymentsTransfers(2, 300, -300))
        val shown = withoutTransfers(total)
        assertEquals(700L to -600L, shown.inflow to shown.outflow)
        assertEquals(2, transfersLeftOut(listOf(total)))
        assertFalse(showsTotalsNote(listOf(total), PaymentsQuery()))
        assertTrue(showsTotalsNote(listOf(total), PaymentsQuery(transfers = false)))

        val older = total.copy(transfers = null)
        assertEquals(older, withoutTransfers(older))
        assertEquals(0, transfersLeftOut(listOf(older)))
        assertTrue(showsTotalsNote(listOf(older), PaymentsQuery()))
    }

    @Test
    fun aNewPaymentStartsWithTheLastUsedActiveAccount() {
        val accounts =
            listOf(PaymentsAccount("old", archived = true), PaymentsAccount("a"), PaymentsAccount("b"))
        assertEquals("b", defaultAccountId(accounts, "b"))
        assertEquals("a", defaultAccountId(accounts, "old"))
        assertEquals("a", defaultAccountId(accounts, null))
        assertEquals("old", defaultAccountId(accounts.take(1), null))
        assertEquals("", defaultAccountId(emptyList(), "a"))
        assertEquals(listOf("a", "b"), paymentAccounts(accounts).map { it.id })
        assertEquals(listOf("old", "a", "b"), paymentAccounts(accounts, keep = "old").map { it.id })
    }
}
