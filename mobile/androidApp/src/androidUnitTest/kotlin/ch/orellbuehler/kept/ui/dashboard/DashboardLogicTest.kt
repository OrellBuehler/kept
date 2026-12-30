package ch.orellbuehler.kept.ui.dashboard

import ch.orellbuehler.kept.model.BillBucket
import ch.orellbuehler.kept.model.CancelDeadline
import ch.orellbuehler.kept.model.CurrencyAmount
import ch.orellbuehler.kept.model.Dashboard
import ch.orellbuehler.kept.model.DashboardAccount
import ch.orellbuehler.kept.model.DashboardBills
import ch.orellbuehler.kept.model.DashboardPage
import ch.orellbuehler.kept.model.InstitutionRef
import ch.orellbuehler.kept.model.NeedsAmount
import ch.orellbuehler.kept.model.Unmatched
import ch.orellbuehler.kept.model.UpcomingBill
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class DashboardLogicTest {
    private val stale = DashboardAccount("s", stale = true, lastImportAt = 1, staleDays = 50)
    private val empty = DashboardAccount("e", type = "current", noData = true)
    private val loan = DashboardAccount("l", type = "mortgage", noData = true)

    private fun page(
        bills: DashboardBills = DashboardBills(),
        unmatched: Int = 0,
        accounts: List<DashboardAccount> = emptyList(),
        needs: List<NeedsAmount> = emptyList(),
    ) = DashboardPage(
        today = "2026-03-10",
        needsAmount = needs,
        dashboard = Dashboard(bills = bills, unmatched = Unmatched(count = unmatched), accounts = accounts),
    )

    @Test
    fun nothingToDoIsAnEmptyList() {
        assertEquals(emptyList(), attentionItems(page(), true))
    }

    @Test
    fun attentionFollowsTheWebsOrderAndWording() {
        val bills =
            DashboardBills(
                overdue = BillBucket(2, listOf(CurrencyAmount("CHF", 100), CurrencyAmount("EUR", 0)), 1),
                unmatchedSuggestions = 2,
            )
        val needs = listOf(NeedsAmount("1", targetAccountId = "t"), NeedsAmount("2", targetAccountId = "t"))
        val deadline = CancelDeadline("s", "Example Streaming", "2026-03-20", 10)
        val page = page(bills, unmatched = 3, accounts = listOf(stale, empty, loan), needs = needs).copy(cancelDeadlines = listOf(deadline))
        val items = attentionItems(page, true)
        assertEquals(
            listOf(
                Attention.Overdue(2, 1, listOf(CurrencyAmount("CHF", 100))),
                Attention.Cancel(deadline),
                Attention.Transfers("t", "", 2),
                Attention.Matches(2),
                Attention.Unlinked(3),
                Attention.Stale(stale, StaleNote(StaleNote.Kind.IMPORT, 50)),
                Attention.Empty(empty, true),
                Attention.Empty(loan, false),
            ),
            items,
        )
    }

    @Test
    fun unlinkedPaymentsOnlyWhenTheMatchesDoNotExplainThem() {
        val bills = DashboardBills(unmatchedSuggestions = 3)
        assertEquals(listOf<Attention>(Attention.Matches(3)), attentionItems(page(bills, unmatched = 3), true))
        assertEquals(emptyList(), attentionItems(page(accounts = listOf(empty)), false))
    }

    @Test
    fun staleNotes() {
        val today = "2026-03-10"
        assertEquals(StaleNote(StaleNote.Kind.CHECKED, 3), staleNote(stale.copy(lastCheckedAt = 2, staleDays = 3), today))
        assertEquals(StaleNote(StaleNote.Kind.BALANCE, 9), staleNote(DashboardAccount("a", lastSnapshotDate = "2026-03-01"), today))
        assertEquals(StaleNote(StaleNote.Kind.NONE), staleNote(DashboardAccount("a"), today))
    }

    @Test
    fun foldsOnlyWhenMoreThanOneRowWouldHide() {
        assertEquals(4, attentionShown(4, false))
        assertEquals(3, attentionShown(5, false))
        assertEquals(5, attentionShown(5, true))
    }

    @Test
    fun dueWording() {
        assertEquals(Due.Unknown, due(UpcomingBill("a")))
        assertEquals(Due.Today, due(UpcomingBill("a", dueDate = "2026-03-10", dueInDays = 0)))
        assertEquals(Due.Tomorrow, due(UpcomingBill("a", dueDate = "2026-03-11", dueInDays = 1)))
        assertEquals(Due.In(5, "2026-03-15"), due(UpcomingBill("a", dueDate = "2026-03-15", dueInDays = 5)))
    }

    @Test
    fun startStepsAreTickedOff() {
        assertEquals(false, isStarted(listOf(empty)))
        assertEquals(true, isStarted(listOf(empty.copy(balance = 1))))
        assertEquals(listOf(true, false, false), startSteps(Dashboard(accounts = listOf(empty))).map { it.done })
    }

    @Test
    fun gainsBarsAndOrder() {
        assertEquals(2500, gainBasisPoints(20, 100))
        assertNull(gainBasisPoints(100, 100))
        assertEquals(0.02f, barFraction(1, 1000))
        val accounts =
            listOf(
                DashboardAccount("1", name = "B"),
                DashboardAccount("2", name = "Z", institution = InstitutionRef("i", "Example Bank")),
                DashboardAccount("3", name = "A"),
            )
        assertEquals(listOf("2", "3", "1"), sortedAccounts(accounts).map { it.id })
    }
}
