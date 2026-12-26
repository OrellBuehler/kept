package ch.orellbuehler.kept.ui.forecast

import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.Forecast
import ch.orellbuehler.kept.model.ForecastAccount
import ch.orellbuehler.kept.model.ForecastItem
import ch.orellbuehler.kept.model.ForecastPage
import ch.orellbuehler.kept.model.ForecastPlanned
import ch.orellbuehler.kept.model.ForecastPoint
import ch.orellbuehler.kept.model.ForecastUnassigned
import ch.orellbuehler.kept.model.ForecastWarning
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class ForecastLogicTest {
    @Test
    fun recurringPaymentsAreNamedLikeTheOtherSources() {
        assertEquals(R.string.forecast_source_recurring, sourceLabelRes("recurring"))
        assertEquals(R.string.forecast_source_bill, sourceLabelRes("bill"))
        assertNull(sourceLabelRes("something-new"))
    }

    @Test
    fun dailyBalancesKeepEvenSeries() {
        val points = listOf(ForecastPoint("2026-11-21", 10), ForecastPoint("2026-11-22", 20), ForecastPoint("2026-11-23", 5))
        assertEquals(listOf(10L, 20L, 5L), dailyBalances(points))
    }

    @Test
    fun dailyBalancesFillGapsWithThePreviousBalance() {
        val points = listOf(ForecastPoint("2026-11-30", 10), ForecastPoint("2026-12-03", 40), ForecastPoint("2026-12-04", 50))
        assertEquals(listOf(10L, 10L, 10L, 40L, 50L), dailyBalances(points))
    }

    @Test
    fun dailyBalancesSortAndIgnoreUnparsableDates() {
        val points = listOf(ForecastPoint("2026-11-22", 2), ForecastPoint("broken", 99), ForecastPoint("2026-11-21", 1))
        assertEquals(listOf(1L, 2L), dailyBalances(points))
        assertEquals(emptyList(), dailyBalances(emptyList()))
    }

    private fun page(
        accounts: List<ForecastAccount>,
        items: List<ForecastItem> = emptyList(),
        unassigned: List<ForecastUnassigned> = emptyList(),
    ) = ForecastPage(forecast = Forecast(from = "2026-11-22", accounts = accounts, items = items, unassigned = unassigned))

    private val fine = ForecastAccount("fine", currency = "CHF", hasBalance = true, startBalance = 100)
    private val short =
        ForecastAccount(
            "short",
            currency = "CHF",
            hasBalance = true,
            startBalance = 10,
            points = listOf(ForecastPoint("2026-11-26", -5)),
            warning = ForecastWarning("2026-11-24", -5, 0, true),
            negativeDate = "2026-11-26",
        )
    private val low =
        ForecastAccount(
            "low",
            hasBalance = true,
            startBalance = 5,
            threshold = 10,
            warning = ForecastWarning("2026-11-22", 5, 10, false),
        )

    @Test
    fun theAnswerNamesTheFirstTroubleBelowZeroBeforeBelowTheLimit() {
        val answer = answer(page(listOf(fine, low, short)))
        assertEquals(AnswerTone.DANGER, answer.tone)
        assertEquals(listOf("short", "low"), answer.risks.map { it.account.accountId })
        assertEquals(Risk(short, "2026-11-26", -5, true, false, false), answer.risks[0])
        assertEquals(Risk(low, "2026-11-22", 5, false, true, true), answer.risks[1])
        assertEquals(AnswerTone.WARN, answer(page(listOf(fine, low))).tone)
    }

    @Test
    fun theAnswerSaysWhatItCannotKnow() {
        assertEquals(AnswerTone.OK, answer(page(listOf(fine))).tone)
        val none = ForecastAccount("none", currency = "CHF")
        val unknown = answer(page(listOf(none)))
        assertEquals(AnswerTone.UNKNOWN, unknown.tone)
        assertEquals(emptyList(), unknown.withoutBalance)
        assertEquals(AnswerTone.INCOMPLETE, answer(page(listOf(fine, none))).tone)
        val answer =
            answer(
                page(
                    listOf(fine),
                    items = listOf(ForecastItem(currency = "CHF", source = "bill")),
                    unassigned = listOf(ForecastUnassigned("CHF", count = 3, outflow = -1)),
                ),
            )
        assertEquals(AnswerTone.INCOMPLETE, answer.tone)
        assertEquals(1, answer.uncounted.single().bills)
        assertEquals(2, answer.uncounted.single().planned)
        assertEquals(listOf(fine), answer.uncounted.single().payers)
    }

    @Test
    fun accountsAtRiskComeFirstAndQuietOnesAreApart() {
        val moving = ForecastAccount("moving")
        val groups = accountGroups(page(listOf(fine, moving, low, short), listOf(ForecastItem(accountId = "moving"))).forecast)
        assertEquals(listOf("short", "low", "moving"), groups.changing.map { it.accountId })
        assertEquals(listOf("fine"), groups.quiet.map { it.accountId })
    }

    @Test
    fun comingUpKeepsLaterAndPastPlannedPaymentsApart() {
        val planned =
            listOf(
                ForecastPlanned("in", date = "2026-11-20"),
                ForecastPlanned("after", date = "2027-09-01"),
                ForecastPlanned("gone", date = "2026-01-01", over = true),
            )
        val items =
            listOf(
                ForecastItem("2026-12-01", source = "bill", ref = "b"),
                // An overdue planned payment counts today but keeps its own date.
                ForecastItem("2026-11-22", source = "planned", ref = "in"),
            )
        val coming = comingUp(items, planned)
        assertEquals(listOf("2026-11-20", "2026-12-01"), coming.rows.map { it.date })
        assertEquals("in", coming.rows[0].planned?.id)
        assertNull(coming.rows[1].planned)
        assertEquals(listOf("after"), coming.later.map { it.planned?.id })
        assertEquals(listOf("gone"), coming.past.map { it.planned?.id })
    }

    @Test
    fun plannedItemsAreSignedAndTheFormIsWhatTheWebSends() {
        assertEquals("income", plannedDirection(100))
        assertEquals("expense", plannedDirection(-100))
        assertEquals("expense", plannedDirection(0))
        val withAccount = plannedFields("id1", " Rent ", "2026-12-01", "expense", " 10.00 ", "acc", "chf")
        assertEquals(
            mapOf(
                "id" to "id1",
                "label" to "Rent",
                "date" to "2026-12-01",
                "direction" to "expense",
                "amount" to "10.00",
                "accountId" to "acc",
                "currency" to null,
            ),
            withAccount,
        )
        assertEquals("CHF", plannedFields(null, "x", "2026-12-01", "income", "1", "", "chf")["currency"])
    }

    @Test
    fun settingsSendTheCheckboxLikeABrowser() {
        assertEquals(mapOf("accountId" to "a", "threshold" to "5.00", "defaultPayment" to "on"), settingsFields("a", " 5.00 ", true))
        assertEquals(null, settingsFields("a", "", false)["defaultPayment"])
    }
}
