package ch.orellbuehler.kept.ui.accounts

import ch.orellbuehler.kept.model.AccountDetailPage
import ch.orellbuehler.kept.model.Contract
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class SplitLogicTest {
    private val page = Contract.page<AccountDetailPage>("accounts.id.checking")
    private val split = page.transactions.items.first { !it.splits.isNullOrEmpty() }

    private fun check(vararg rows: SplitRow) = checkSplit(-1000, "main", rows.toList(), "CHF")

    @Test
    fun takesTheParts() {
        val rows = listOf(SplitRow("a", "2.50"), SplitRow(), SplitRow("b", "3", "x"))
        val check = checkSplit(-1000, "main", rows, "CHF")
        assertEquals(450, check.rest)
        assertEquals(2, check.filled)
        assertTrue(canSaveSplit(check, rows))
        // Money coming in is split the same way.
        assertEquals(750, checkSplit(1000, null, listOf(SplitRow("a", "2.50")), "CHF").rest)
    }

    @Test
    fun saysWhatIsWrongWithARow() {
        assertEquals(SplitRowErrors(SplitCategoryError.MISSING), check(SplitRow(amount = "1")).rows.single())
        assertEquals(SplitCategoryError.TAKEN, check(SplitRow("main", "1")).rows.single().category)
        assertEquals(SplitCategoryError.TAKEN, check(SplitRow("a", "1"), SplitRow("a", "1")).rows[1].category)
        assertEquals(SplitAmountError.NOT_POSITIVE, check(SplitRow("a", "0")).rows.single().amount)
        assertEquals(SplitAmountError.NOT_POSITIVE, check(SplitRow("a", "-2")).rows.single().amount)
        assertEquals(SplitAmountError.INVALID, check(SplitRow("a", "")).rows.single().amount)
        assertEquals(SplitAmountError.INVALID, check(SplitRow("a", "two")).rows.single().amount)
        assertEquals(SplitAmountError.OUT_OF_RANGE, check(SplitRow("a", "1.234")).rows.single().amount)
    }

    @Test
    fun savesOnlyWhatTheServerWouldKeep() {
        val blank = listOf(SplitRow())
        val nothing = checkSplit(-1000, "main", blank, "CHF")
        assertFalse(canSaveSplit(nothing, blank))
        assertEquals(SplitRowErrors(SplitCategoryError.MISSING, SplitAmountError.NOT_POSITIVE), splitRowErrors(nothing, blank, 0))
        val usedUp = listOf(SplitRow("a", "10"))
        assertFalse(canSaveSplit(checkSplit(-1000, "main", usedUp, "CHF"), usedUp))
        assertTrue(canSaveSplit(checkSplit(-1000, "main", emptyList(), "CHF"), emptyList()))
        assertTrue(isBlankRow(SplitRow(amount = " ", note = " ")))
        assertFalse(isBlankRow(SplitRow(note = "x")))
    }

    @Test
    fun offersEachCategoryOnce() {
        val (main, first, second) = page.categories.map { it.id }
        val rows = listOf(SplitRow(first), SplitRow())
        val own = categoriesForRow(page.categories, main, rows, 0).map { it.id }
        val other = categoriesForRow(page.categories, main, rows, 1).map { it.id }
        assertTrue(first in own && main !in own)
        assertTrue(second in other && first !in other && main !in other)
        assertTrue(canAddSplitRow(page.categories, main, rows))
        assertFalse(canAddSplitRow(page.categories, main, List(MAX_SPLIT_PARTS) { SplitRow() }))
        assertFalse(canAddSplitRow(page.categories.take(2), main, rows))
    }

    @Test
    fun offersNoSplitForOwnTransfersAndOlderServers() {
        assertTrue(offersSplit(page, split))
        assertFalse(offersSplit(page.copy(ownTransferIds = listOf(split.id)), split))
        assertFalse(offersSplit(page, split.copy(source = "mirror")))
        assertFalse(offersSplit(page, split.copy(splits = null)))
        assertFalse(offersSplit(page.copy(categories = emptyList()), split))
    }

    @Test
    fun opensTheSavedPartsAndSendsAllFieldsPerRow() {
        val rows = splitRows(split, "CHF")
        assertEquals(split.splits?.size, rows.size)
        assertTrue(rows.none { it.amount.startsWith("-") })
        assertEquals(splitRest(split), -checkSplit(split.amount, split.categoryId, rows, "CHF").rest)
        assertEquals(listOf(SplitRow()), splitRows(split.copy(splits = emptyList()), "CHF"))
        assertEquals(
            listOf("partCategoryId" to "", "partAmount" to "", "partNote" to ""),
            splitFields(listOf(SplitRow())),
        )
    }
}
