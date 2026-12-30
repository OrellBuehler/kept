package ch.orellbuehler.kept.widgets

import ch.orellbuehler.kept.PageCopy
import ch.orellbuehler.kept.model.Contract
import ch.orellbuehler.kept.model.CurrencyAmount
import ch.orellbuehler.kept.model.UpcomingBill
import ch.orellbuehler.kept.ui.nav.Routes
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonObject
import java.time.Duration
import java.time.LocalDate
import java.time.ZonedDateTime
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

private const val LOADED_AT = 1_795_000_000_000

class WidgetFiguresTest {
    private val overview = overviewFigures(PageCopy(Contract.pageJson("dashboard"), LOADED_AT), "CHF")

    private fun budgetsPage(vararg changes: Pair<String, String>): PageCopy {
        val page = Json.parseToJsonElement(Contract.pageJson("budgets")).jsonObject
        return PageCopy(JsonObject(page + changes.associate { (name, value) -> name to JsonPrimitive(value) }).toString(), LOADED_AT)
    }

    @Test
    fun theOverviewGivesTheNextBillsAndWhatCanBeSpent() {
        assertEquals(LOADED_AT, overview.loadedAt)
        assertEquals(1, overview.overdue)
        assertEquals(listOf("Example Dental Clinic", "Example Supplier AG"), overview.bills.map { it.creditorName })
        assertEquals(35_000, overview.bills.first().remaining)
        assertEquals(listOf(CurrencyAmount("CHF", 2_930_710), CurrencyAmount("EUR", 118_650)), overview.available)
    }

    @Test
    fun theUsersOwnCurrencyComesFirst() {
        val euro = overviewFigures(PageCopy(Contract.pageJson("dashboard"), LOADED_AT), "EUR")
        assertEquals(listOf("EUR", "CHF"), euro.available.map { it.currency })
    }

    @Test
    fun aServerWithoutTheseFieldsGivesNoFigures() {
        val empty = overviewFigures(PageCopy("""{"dashboard":{}}""", LOADED_AT), "CHF")
        assertEquals(OverviewFigures(LOADED_AT, emptyList(), 0, emptyList()), empty)
    }

    @Test
    fun onlyTheBudgetsOfTheCurrentMonthAtTheUsersShareCount() {
        // The fixture is of an earlier month.
        assertNull(budgetFigures(budgetsPage(), "CHF"))
        assertNull(budgetFigures(budgetsPage("currentMonth" to "2026-10", "basis" to "total"), "CHF"))
        val budgets = assertNotNull(budgetFigures(budgetsPage("currentMonth" to "2026-10"), "CHF"))
        assertEquals("2026-10", budgets.month)
        assertTrue(budgets.isCurrent(LocalDate.of(2026, 10, 31)))
        assertFalse(budgets.isCurrent(LocalDate.of(2026, 11, 1)))
    }

    @Test
    fun theFullestCategoryComesFirst() {
        val budget = assertNotNull(budgetFigures(budgetsPage("currentMonth" to "2026-10"), "CHF")?.budget)
        assertEquals(265_000, budget.totalBudget)
        assertEquals(230_655, budget.totalSpent)
        assertEquals(listOf("Restaurants", "Housing", "Groceries", "Transport"), budget.rows.map { it.categoryName }.take(4))
        // Without a budget in the user's currency the first one is shown.
        assertEquals("CHF", budgetFigures(budgetsPage("currentMonth" to "2026-10"), "USD")?.budget?.currency)
    }

    @Test
    fun aBudgetFillsUpToItsLimit() {
        assertEquals(0.25f, budgetFill(50, 200))
        assertEquals(1f, budgetFill(300, 200))
        assertEquals(0f, budgetFill(-20, 200))
        assertEquals(0f, budgetFill(0, 0))
        assertEquals(1f, budgetFill(10, 0))
    }

    @Test
    fun aBillCountsDownAndBecomesOverdueWithoutNewData() {
        val bill = UpcomingBill(id = "1", dueDate = "2026-11-27")
        assertEquals(5, bill.daysLeft(LocalDate.of(2026, 11, 22)))
        assertEquals(0, bill.daysLeft(LocalDate.of(2026, 11, 27)))
        assertEquals(-1, bill.daysLeft(LocalDate.of(2026, 11, 28)))
        assertNull(UpcomingBill(id = "2").daysLeft(LocalDate.of(2026, 11, 28)))
        // The dates of the fixture move when it is written again.
        val due = LocalDate.parse(overview.bills.first().dueDate)
        assertEquals(1, overview.overdueBy(due))
        assertEquals(2, overview.overdueBy(due.plusDays(1)))
    }

    @Test
    fun figuresAreOldWhenOneIsMissingOrFromLongAgo() {
        val hour = 60 * 60 * 1000L
        val today = LocalDate.of(2026, 11, 18)
        val budgets = BudgetFigures(LOADED_AT, "2026-11", null)

        fun old(
            now: Long,
            overview: OverviewFigures? = this.overview,
            budgets: BudgetFigures? = null,
        ) = WidgetFigures(signedIn = true, now, today, overview = overview, budgets = budgets).isOld(hour)
        assertFalse(old(LOADED_AT + hour, budgets = budgets))
        assertTrue(old(LOADED_AT + hour + 1, budgets = budgets))
        assertTrue(old(LOADED_AT))
        assertTrue(old(LOADED_AT, overview = null, budgets = budgets))
    }

    /** The day summer time ends has 25 hours. */
    @Test
    fun theWidgetsAreDrawnAgainAfterMidnight() {
        assertEquals(Duration.ofMinutes(61), untilMidnight(ZonedDateTime.parse("2026-11-22T23:00+01:00[Europe/Zurich]")))
        assertEquals(Duration.ofMinutes(25 * 60 + 1), untilMidnight(ZonedDateTime.parse("2026-10-25T00:00+02:00[Europe/Zurich]")))
    }

    @Test
    fun aTapOpensAScreenAndNothingElse() {
        assertEquals(Routes.OVERVIEW, widgetRoute(TARGET_OVERVIEW)?.let(Routes::fromWebPath))
        assertEquals(Routes.BILLS, widgetRoute(TARGET_BILLS)?.let(Routes::fromWebPath))
        assertEquals(Routes.BUDGETS, widgetRoute(TARGET_BUDGETS)?.let(Routes::fromWebPath))
        assertNull(widgetRoute("settings/account"))
        assertNull(widgetRoute(null))
    }
}
