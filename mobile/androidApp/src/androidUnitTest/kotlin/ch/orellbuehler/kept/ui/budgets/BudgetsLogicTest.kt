package ch.orellbuehler.kept.ui.budgets

import ch.orellbuehler.kept.model.BudgetCategory
import ch.orellbuehler.kept.model.BudgetCurrencyReport
import ch.orellbuehler.kept.model.BudgetReport
import ch.orellbuehler.kept.model.BudgetRow
import ch.orellbuehler.kept.model.BudgetUnbudgetedRow
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class BudgetsLogicTest {
    private val food = BudgetCategory("a", "Food")
    private val groceries = BudgetCategory("b", "Groceries", parentId = "a")
    private val salary = BudgetCategory("c", "Salary", kind = "income")

    @Test
    fun percentIsClamped() {
        assertEquals(0, budgetPercent(0, 100))
        assertEquals(50, budgetPercent(50, 100))
        assertEquals(100, budgetPercent(250, 100))
        assertEquals(0, budgetPercent(10, 0))
        assertEquals(0, budgetPercent(-10, 100))
    }

    @Test
    fun listsTheBudgetsClosestToTheirLimitFirst() {
        val rows =
            listOf(
                BudgetRow("1", "a", budget = 100, spent = 20),
                BudgetRow("2", "b", budget = 100, spent = 130, over = true),
                BudgetRow("3", "c", budget = 200, spent = 180),
            )
        assertEquals(listOf("2", "3", "1"), closestToLimit(rows).map { it.budgetId })
    }

    @Test
    fun aNewBudgetStartsWithACategoryThatHasNone() {
        val report = BudgetReport(currencies = listOf(BudgetCurrencyReport("CHF", rows = listOf(BudgetRow("1", "a")))))
        assertEquals("b", unusedCategory(report, listOf(food, groceries), "CHF"))
        assertEquals("a", unusedCategory(report, listOf(food, groceries), "EUR"))
        assertEquals("b", unusedCategory(report, listOf(food, groceries), ""))
        assertNull(unusedCategory(report, listOf(food), "CHF"))
    }

    @Test
    fun labelsSubcategoriesWithTheirParent() {
        val all = listOf(food, groceries, salary)
        assertEquals("Food / Groceries", budgetCategoryLabel(groceries, all))
        assertEquals("Food", budgetCategoryLabel(food, all))
    }

    @Test
    fun onlyExpenseCategoriesCanBeBudgeted() {
        assertEquals(listOf(food, groceries), expenseCategories(listOf(food, groceries, salary)))
    }

    @Test
    fun anUnbudgetedRowWithoutAParentLeadsToTheCategoryAlone() {
        val period = "&from=2026-02-01&to=2026-02-28"
        assertEquals(
            "payments/filtered/category=a&transfers=false&direct=true&currency=CHF$period",
            unbudgetedRoute(BudgetUnbudgetedRow("a"), "CHF", "2026-02"),
        )
        assertEquals(
            "payments/filtered/category=b&transfers=false&currency=CHF$period",
            unbudgetedRoute(BudgetUnbudgetedRow("b", parentName = "Food"), "CHF", "2026-02"),
        )
    }

    @Test
    fun queryOmitsWhatIsNotSet() {
        assertEquals(emptyMap(), budgetsQuery(null, null))
        assertEquals(mapOf("month" to "2026-10"), budgetsQuery("2026-10", ""))
        assertEquals(mapOf("month" to "2026-10", "basis" to "total"), budgetsQuery("2026-10", "total"))
    }

    @Test
    fun formSendsWhatTheWebFormSends() {
        assertEquals(
            mapOf("id" to null, "categoryId" to "cat", "currency" to "CHF", "amount" to "400.00"),
            budgetFields(null, "cat", " chf ", " 400.00 "),
        )
        assertEquals("id1", budgetFields("id1", "cat", "CHF", "1")["id"])
    }
}
