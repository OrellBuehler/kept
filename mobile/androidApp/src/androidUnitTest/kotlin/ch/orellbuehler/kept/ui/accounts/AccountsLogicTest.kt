package ch.orellbuehler.kept.ui.accounts

import ch.orellbuehler.kept.model.AccountDetailCategory
import ch.orellbuehler.kept.model.AccountDetailFilters
import ch.orellbuehler.kept.model.AccountDetailPage
import ch.orellbuehler.kept.model.AccountDetailTransactions
import ch.orellbuehler.kept.model.AccountDetailTx
import ch.orellbuehler.kept.model.AccountImportImpact
import ch.orellbuehler.kept.model.AccountsAccount
import ch.orellbuehler.kept.model.AccountsInstitution
import ch.orellbuehler.kept.model.InstitutionRef
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class AccountsLogicTest {
    // Any string will do for the display functions: no account numbers in the tests.
    private val iban = "account-0123456789"

    @Test
    fun showsAnIbanAsThePreferenceSays() {
        assertEquals("ACCO UNT- 0123 4567 89", displayIban(iban, "full"))
        assertEquals("ACCO •••• •••• ••67 89", displayIban(iban, "masked"))
        assertNull(displayIban(iban, "hidden"))
    }

    @Test
    fun masksAllButTheEnds() {
        assertEquals("ACCO •••• •••• ••67 89", maskIban(iban))
        assertEquals("•••• •••• •", maskIban("ABC123456"))
        assertEquals(normalizeIban(iban).length, maskIban(iban).replace(" ", "").length)
    }

    @Test
    fun recognisesOnlyQrIbans() {
        assertFalse(isQrIban(iban))
        assertFalse(isQrIban(""))
    }

    @Test
    fun spacesPaymentReferences() {
        assertEquals("21 00000 00003 13947 14300 09017", formatReference("210000000003139471430009017"))
        assertEquals("not a reference", formatReference(" not a reference "))
    }

    @Test
    fun takesAShareOfAnAmountRoundingAwayFromZero() {
        assertEquals(3L, shareOf(5, 5000))
        assertEquals(-3L, shareOf(-5, 5000))
        assertEquals(1_000L, shareOf(1_000, 10_000))
        assertEquals(333L, shareOf(1_000, 3333))
        assertEquals(0L, shareOf(0, 5000))
        assertEquals(4_503_599_627_370_496L, shareOf(9_007_199_254_740_991L, 5000))
    }

    @Test
    fun writesTheShareAsTheFormTakesIt() {
        assertEquals("50", shareToInput(5000))
        assertEquals("33.33", shareToInput(3333))
        assertEquals("33.5", shareToInput(3350))
        assertEquals("100", shareToInput(10_000))
        assertEquals("0.05", shareToInput(5))
        assertEquals("33.33%", formatShare(3333))
    }

    private fun account(
        id: String,
        institution: String?,
        currency: String = "CHF",
        balance: Long = 100,
        archived: Boolean = false,
        shareBps: Int = 10_000,
        lastImportAt: Long? = null,
    ) = AccountsAccount(
        id = id,
        name = id,
        currency = currency,
        balance = balance,
        shareBalance = shareOf(balance, shareBps),
        archived = archived,
        shareBps = shareBps,
        institution = institution?.let { InstitutionRef(it, it) },
        lastImportAt = lastImportAt,
    )

    private val bank = AccountsInstitution(id = "bank", name = "Bank", accountCount = 2)
    private val empty = AccountsInstitution(id = "empty", name = "Empty")

    @Test
    fun groupsAccountsUnderTheirInstitutions() {
        val accounts = listOf(account("a", "bank"), account("b", "bank", archived = true), account("c", null))
        val groups = groupByInstitution(listOf(bank, empty), accounts, showArchived = false)
        assertEquals(listOf("bank", "empty", null), groups.map { it.institution?.id })
        val onlyArchived = groupByInstitution(listOf(bank), listOf(account("b", "bank", archived = true)), showArchived = false)
        assertTrue(onlyArchived.isEmpty())
        assertEquals(listOf("a"), groups[0].accounts.map { it.id })
        assertTrue(groups[1].accounts.isEmpty())
        assertEquals(listOf("c"), groups[2].accounts.map { it.id })
        val all = groupByInstitution(listOf(bank, empty), accounts, showArchived = true)
        assertEquals(listOf("a", "b"), all[0].accounts.map { it.id })
    }

    @Test
    fun leavesOutTheGroupOfAccountsWithoutInstitutionWhenThereAreNone() {
        val groups = groupByInstitution(listOf(bank), listOf(account("a", "bank")), showArchived = false)
        assertEquals(1, groups.size)
    }

    @Test
    fun sumsActiveAccountsPerCurrency() {
        val accounts =
            listOf(
                account("a", "bank", balance = 100),
                account("b", "bank", balance = 200, shareBps = 5000),
                account("c", "bank", currency = "EUR", balance = 50),
                account("d", "bank", balance = 1_000, archived = true),
            )
        val totals = currencyTotals(accounts)
        assertEquals(listOf("CHF", "EUR"), totals.map { it.currency })
        assertEquals(300L, totals[0].sum)
        assertEquals(200L, totals[0].share)
        assertTrue(totals[0].shared)
        assertEquals(50L, totals[1].sum)
        assertFalse(totals[1].shared)
    }

    @Test
    fun flagsOldImportsOnly() {
        val now = 1_000L * 86_400_000L
        assertNull(staleImportDays(null, null, now))
        assertNull(staleImportDays(now - 45L * 86_400_000L, null, now))
        assertEquals(46, staleImportDays(now - 46L * 86_400_000L - 1, null, now))
        assertNull(staleImportDays(now + 1_000, null, now))
    }

    @Test
    fun countsTheLaterOfTheImportAndTheNoNewTransactionsCheck() {
        val now = 1_000L * 86_400_000L
        val oldImport = now - 100L * 86_400_000L
        assertEquals(100, staleImportDays(oldImport, null, now))
        assertEquals(100, staleImportDays(oldImport, oldImport - 1, now))
        assertEquals(100, staleImportDays(oldImport, oldImport, now))
        assertNull(staleImportDays(oldImport, now - 2L * 86_400_000L, now))
        assertEquals(60, staleImportDays(oldImport, now - 60L * 86_400_000L, now))
        assertNull(staleImportDays(null, now - 60L * 86_400_000L, now))
        assertTrue(checkedAfterImport(oldImport, oldImport + 1))
        assertFalse(checkedAfterImport(oldImport, oldImport))
        assertFalse(checkedAfterImport(oldImport, null))
        assertFalse(checkedAfterImport(null, oldImport))
    }

    @Test
    fun linksToTheAccountPortalElseTheInstitutionPortal() {
        val institution = InstitutionRef("bank", "Bank", websiteUrl = "https://bank.example.com")
        val own = account("a", null).copy(websiteUrl = "https://account.example.com", institution = institution)
        assertEquals("https://account.example.com", websiteOf(own))
        assertEquals("https://bank.example.com", websiteOf(own.copy(websiteUrl = null)))
        assertNull(websiteOf(own.copy(websiteUrl = null, institution = institution.copy(websiteUrl = null))))
        assertNull(websiteOf(account("b", null)))
    }

    @Test
    fun usesTheReportedReturnElseWorksItOutFromTheGain() {
        assertEquals(1244, returnBps(846_000, 96_000, 1244))
        assertEquals(1244, returnBps(846_000, null, 1244))
        assertEquals(1280, returnBps(846_000, 96_000, null))
        assertEquals(-500, returnBps(95_000, -5_000, null))
        assertEquals(0, returnBps(100_000, 0, null))
        assertEquals(1, returnBps(100_013, 13, null))
        assertEquals(3, returnBps(100_025, 25, null))
        assertEquals(-2, returnBps(99_975, -25, null))
        assertNull(returnBps(846_000, null, null))
        assertNull(returnBps(96_000, 96_000, null))
        assertNull(returnBps(50_000, 96_000, null))
    }

    @Test
    fun labelsSubcategoriesWithTheirParent() {
        val food = AccountDetailCategory(id = "food", name = "Food")
        val groceries = AccountDetailCategory(id = "g", name = "Groceries", parentId = "food")
        val orphan = AccountDetailCategory(id = "o", name = "Orphan", parentId = "gone")
        val all = listOf(food, groceries, orphan)
        assertEquals("Food", categoryLabel(food, all))
        assertEquals("Food / Groceries", categoryLabel(groceries, all))
        assertEquals("Orphan", categoryLabel(orphan, all))
    }

    @Test
    fun listsOnlyKindsOfEditsThatWouldBeLost() {
        val lines = describeImpact(AccountImportImpact(transactions = 5, categorized = 3, notes = 0, mirrors = 2))
        assertEquals(listOf(ImpactKind.CATEGORIZED, ImpactKind.MIRRORS), lines.map { it.kind })
        assertEquals(listOf(3, 2), lines.map { it.count })
        assertTrue(describeImpact(AccountImportImpact(transactions = 7)).isEmpty())
    }

    @Test
    fun namesATransactionByItsCounterpartyThenItsDescription() {
        val both =
            AccountDetailTx(id = "t", counterpartyName = "Shop", description = "Weekly")
        assertEquals("Shop", transactionTitle(both))
        val onlyDescription = both.copy(counterpartyName = null)
        assertEquals("Weekly", transactionTitle(onlyDescription))
        assertNull(transactionTitle(both.copy(counterpartyName = " ", description = null)))
    }

    @Test
    fun picksTheMainActionAndWhereTheBalancesGo() {
        fun page(
            total: Int,
            type: String = "current",
            lastImportAt: Long? = null,
            q: String = "",
        ) = AccountDetailPage(
            account = account("a", null, lastImportAt = lastImportAt).copy(type = type),
            transactions = AccountDetailTransactions(total = total),
            filters = AccountDetailFilters(q = q),
        )
        assertNull(mainAction(page(0)))
        assertEquals(MainAction.ADD, mainAction(page(3)))
        assertEquals(MainAction.IMPORT, mainAction(page(3, lastImportAt = 1)))
        // Nothing matches a filter: the account still has payments.
        assertEquals(MainAction.ADD, mainAction(page(0, q = "x")))
        assertTrue(balancesInline(page(0)))
        assertTrue(balancesInline(page(3, type = "pension")))
        assertTrue(balancesInline(page(3, type = "property")))
        assertFalse(balancesInline(page(3)))
        assertFalse(balancesInline(page(0, q = "x")))
    }

    @Test
    fun groupsPaymentsByDayInTheirOrder() {
        val rows =
            listOf(
                AccountDetailTx(id = "1", bookingDate = "2026-03-02"),
                AccountDetailTx(id = "2", bookingDate = "2026-03-02"),
                AccountDetailTx(id = "3", bookingDate = "2026-03-01"),
            )
        val days = transactionsByDay(rows)
        assertEquals(listOf("2026-03-02", "2026-03-01"), days.map { it.first })
        assertEquals(listOf("1", "2"), days[0].second.map { it.id })
    }

    @Test
    fun aPageWithItsNextPartKeepsEveryRowOnce() {
        fun page(
            part: Int,
            vararg ids: String,
        ) = AccountDetailPage(
            account = account("a", null),
            transactions = AccountDetailTransactions(items = ids.map { AccountDetailTx(id = it) }, page = part, pageCount = 2),
        )
        val joined = page(1, "1", "2").append(page(2, "2", "3"))
        assertEquals(listOf("1", "2", "3"), joined.transactions.items.map { it.id })
        assertEquals(2, joined.part)
    }

    @Test
    fun offersTheRuleTheServerAnswersWith() {
        val answer = """{"success":true,"action":"setCategory","id":"t1","offer":{"categoryId":"c1","payee":"Example Grocer"}}"""
        assertEquals(CategoryRule.Offered("t1", "c1", "Example Grocer"), categoryOffer("t1", answer))
        assertNull(categoryOffer("t1", """{"success":true,"action":"setCategory","id":"t1","offer":null}"""))
        assertNull(categoryOffer("t1", """{"success":true}"""))
        assertNull(categoryOffer("t1", "not json"))
    }

    @Test
    fun countsWhatTheNewRuleFiled() {
        val answer = """{"success":true,"action":"alwaysCategorize","categorized":3}"""
        assertEquals(CategoryRule.Added("t1", 3), categoryRuleAdded("t1", answer))
        assertEquals(CategoryRule.Added("t1", 0), categoryRuleAdded("t1", "not json"))
    }
}
