package ch.orellbuehler.kept.ui.pension

import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.Contract
import ch.orellbuehler.kept.model.PensionAccount
import ch.orellbuehler.kept.model.PensionEarly
import ch.orellbuehler.kept.model.PensionPage
import ch.orellbuehler.kept.model.PensionPhase
import ch.orellbuehler.kept.model.PensionPillar3a
import ch.orellbuehler.kept.model.PensionReading
import ch.orellbuehler.kept.model.PensionSpending
import ch.orellbuehler.kept.model.PensionUncounted
import ch.orellbuehler.kept.ui.nav.Routes
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withContext
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class PensionLogicTest {
    private val page = Contract.page<PensionPage>("pension")
    private val empty = Contract.page<PensionPage>("pension.empty")
    private val lumpSum = Contract.page<PensionPage>("pension.lump-sum")
    private val certificate = page.certificates.single()
    private val phases = page.projection!!.phases

    @Test
    fun roundsToTenFrancs() {
        assertEquals(520_000, roundToTen(520_499))
        assertEquals(521_000, roundToTen(520_500))
        assertEquals(0, roundToTen(499))
        assertEquals(5_030_000, roundToHundred(5_030_196))
    }

    @Test
    fun thePartsAddUpToTheRoundedTotal() {
        val last = partsOf(phases.last())
        assertEquals(PensionSource.entries, last.map { it.source })
        assertEquals(listOf(271_000L, 59_000L, 15_000L, 34_000L), last.map { it.amount })
        assertEquals(roundToTen(phases.last().total), last.sumOf { it.amount })
        // Without AHV yet, its part is left out.
        val first = partsOf(phases.first())
        assertEquals(listOf(PensionSource.PENSION_FUND, PensionSource.LUMP_SUM, PensionSource.PILLAR_3A), first.map { it.source })
        assertEquals(108_000, first.sumOf { it.amount })
    }

    @Test
    fun theRangeIsLeftOutWhenBothEndsRoundAlike() {
        assertEquals(PensionRange(371_000, 388_000), rangeOf(phases.last()))
        assertNull(rangeOf(PensionPhase(low = 500_100, high = 500_400)))
    }

    @Test
    fun theBarIsScaledToTheLargerOfIncomeAndSpending() {
        val parts = listOf(PensionPart(PensionSource.AHV, 300_000), PensionPart(PensionSource.PILLAR_3A, 100_000))
        assertEquals(PensionBar(listOf(0.75f, 0.25f), 0.5f), barOf(parts, 200_000))
        assertEquals(PensionBar(listOf(0.375f, 0.125f), 1f), barOf(parts, 800_000))
        assertEquals(PensionBar(listOf(0.75f, 0.25f), null), barOf(parts, null))
        assertEquals(PensionBar(emptyList(), null), barOf(emptyList(), 0))
    }

    @Test
    fun theSpendingIsComparedWithTheLastPhase() {
        val spent = spentOf(page)!!
        assertEquals(
            PensionSpent(133_000, own = false, listOf(PensionGap(63, GapKind.MORE, 25_000), PensionGap(65, GapKind.LESS, 246_000))),
            spent,
        )
        assertEquals(R.string.pension_spend_average, spendingRes(spent))

        val own = spentOf(page.copy(spending = PensionSpending(400_050, own = true)))!!
        assertEquals(400_050, own.amount)
        assertEquals(R.string.pension_spend_own, spendingRes(own))
        assertEquals(PensionGap(65, GapKind.MORE, 21_000), own.gaps.last())

        val same = spentOf(page.copy(spending = PensionSpending(379_300, own = false)))!!
        assertEquals(GapKind.SAME, same.gaps.last().kind)

        assertNull(spentOf(page.copy(missing = listOf("certificate"))))
        assertNull(spentOf(page.copy(spending = null)))
        assertNull(spentOf(page.copy(projection = null)))
    }

    @Test
    fun theSentencesNameTheAgeOnlyWithSeveralPhases() {
        assertEquals(R.string.pension_gap_missing, gapRes(GapKind.MORE, several = false))
        assertEquals(R.string.pension_gap_left_over, gapRes(GapKind.LESS, several = false))
        assertEquals(R.string.pension_gap_same, gapRes(GapKind.SAME, several = false))
        assertEquals(R.string.pension_gap_from_missing, gapRes(GapKind.MORE, several = true))
        assertEquals(R.string.pension_gap_from_left_over, gapRes(GapKind.LESS, several = true))
        assertEquals(R.string.pension_gap_from_same, gapRes(GapKind.SAME, several = true))
    }

    @Test
    fun aLowerConversionRateCostsItsShareOfThePension() {
        assertEquals(4, conversionLossPercent(472))
        assertEquals(3, conversionLossPercent(680))
        assertEquals(3, conversionLossPercent(800))
    }

    @Test
    fun theCardSaysWhatThePageHas() {
        assertEquals(PensionAnswer.ESTIMATE, answerOf(page))
        assertEquals(PensionAnswer.MISSING, answerOf(empty))
        val born = page.profile.copy(birthMonth = "1950-01")
        assertEquals(PensionAnswer.REACHED, answerOf(page.copy(profile = born, ages = emptyList(), projection = null)))
        assertEquals(PensionAnswer.NOTHING, answerOf(page.copy(projection = null)))
        assertEquals(PensionAnswer.NOTHING, answerOf(page.copy(projection = null, missing = listOf("unknown"))))
        assertTrue(isEmptyPension(empty))
        assertFalse(isEmptyPension(page))
        assertFalse(isEmptyPension(empty.copy(profile = empty.profile.copy(ahvSource = "none"))))
        assertEquals(
            listOf(R.string.pension_add_your_certificate, R.string.pension_add_birth_month, R.string.pension_add_ahv),
            empty.missing.map(::todoRes),
        )
    }

    @Test
    fun codesThisAppDoesNotKnowHaveNoSentence() {
        assertNull(warningRes("new_rule"))
        assertNull(problemRes("odd"))
        assertNull(problemRes(null))
        assertNull(todoRes("marriage"))
        val warnings = page.projection!!.warnings
        assertEquals(warnings.size, warnings.mapNotNull(::warningRes).size)
    }

    @Test
    fun whatIfNeedsACertificateInTheEstimate() {
        assertTrue(showsWhatIf(page))
        assertTrue(showsLumpSum(page))
        assertFalse(showsWhatIf(page.copy(current = emptyList())))
        assertFalse(showsWhatIf(page.copy(projection = null)))
        assertFalse(showsLumpSum(page.copy(certificates = listOf(certificate.copy(yearlyPension = null)))))
        assertEquals(listOf(certificate), currentCertificates(page))
        assertTrue(earlierCertificates(page).isEmpty())
    }

    @Test
    fun saysWhyOnlyTheReferenceAgeCanBeTried() {
        assertNull(earlyNoteRes(page))
        val without = page.copy(ages = listOf(65), certificates = listOf(certificate.copy(early = emptyList())))
        assertEquals(R.string.pension_early_note_one, earlyNoteRes(without))
        val two = without.copy(certificates = without.certificates + certificate.copy(id = "b"), current = page.current + "b")
        assertEquals(R.string.pension_early_note_several, earlyNoteRes(two))
    }

    @Test
    fun noEarlierAgeIsPromisedOnceNoneLiesAhead() {
        assertTrue(earlierAgeAhead("1962-06", "2026-06-10"))
        assertFalse(earlierAgeAhead("1962-06", "2026-07-01"))
        // After the 15th the day counts as the next month.
        assertTrue(earlierAgeAhead("1962-06", "2026-06-15"))
        assertFalse(earlierAgeAhead("1962-06", "2026-06-16"))

        val without =
            page.copy(
                ages = listOf(65),
                certificates = listOf(certificate.copy(early = emptyList())),
                profile = page.profile.copy(birthMonth = "1962-06"),
            )
        assertEquals(R.string.pension_early_note_one, earlyNoteRes(without.copy(today = "2026-06-10")))
        assertNull(earlyNoteRes(without.copy(today = "2026-07-01")))
        assertNull(earlyNoteRes(without.copy(profile = page.profile.copy(birthMonth = null))))
    }

    @Test
    fun theAccountsLeftOutAreNamedByReason() {
        val without = PensionNotCounted(R.string.pension_not_counted_no_certificate, "Example Vested Benefits")
        assertEquals(listOf(without), notCounted(page))

        val several =
            page.copy(
                uncounted =
                    listOf(
                        PensionUncounted("Old", "empty"),
                        PensionUncounted("A", "no_certificate"),
                        PensionUncounted("New kind", "something_else"),
                        PensionUncounted("B", "no_certificate"),
                    ),
            )
        val emptied = PensionNotCounted(R.string.pension_not_counted_empty, "Old")
        assertEquals(
            listOf(PensionNotCounted(R.string.pension_not_counted_no_certificate, "A, B"), emptied),
            notCounted(several),
        )
        // Without a counted certificate, a missing one is not the news.
        assertEquals(listOf(emptied), notCounted(several.copy(current = emptyList())))
        assertTrue(notCounted(page.copy(uncounted = emptyList())).isEmpty())
    }

    @Test
    fun theYearlyPillar3aIsAssumedOnlyWhenSomethingIsPaid() {
        assertEquals(576_000, pillar3aAssumed(page))
        assertEquals(703_000, pillar3aAssumed(page.copy(pillar3a = PensionPillar3a(702_500))))
        assertNull(pillar3aAssumed(page.copy(pillar3a = PensionPillar3a(0))))
    }

    @Test
    fun anyProblemOfACountedCertificateIsSaidWithTheAnswer() {
        assertFalse(hasProblem(page))
        val broken = certificate.copy(problem = "early_too_high")
        assertTrue(hasProblem(page.copy(certificates = listOf(broken))))
        assertTrue(hasProblem(page.copy(certificates = listOf(certificate.copy(problem = "odd")))))
        // An earlier certificate is not in the estimate.
        assertFalse(hasProblem(page.copy(certificates = listOf(certificate, broken.copy(id = "older")))))
    }

    @Test
    fun theControlsShowWhatWasPickedAndElseWhatTheServerUsed() {
        assertEquals(PensionChoice(63, 2_500, "5000.00"), choiceOf(PensionPicked(), page))
        assertEquals(PensionChoice(64, 0, "12"), choiceOf(PensionPicked(64, 0, "12"), page))
        assertEquals(63, choiceOf(PensionPicked(age = 58), page).age)
        val reset = choiceOf(DEFAULT_PICK, page)
        assertEquals(PensionChoice(65, 0, ""), reset)
        assertFalse(isChanged(reset))
        assertTrue(isChanged(reset.copy(buyIn = "1")))
        assertTrue(isChanged(reset.copy(age = 63)))
    }

    @Test
    fun aBuyInIsParsedAndCappedAtTheMaximum() {
        assertEquals(PensionBuyIn(500_050), parseBuyIn("5'000.50", 3_000_000))
        assertEquals(PensionBuyIn(3_000_000, capped = true), parseBuyIn("50000", 3_000_000))
        assertEquals(PensionBuyIn(error = R.string.pension_buy_in_invalid), parseBuyIn("5.000,5", 3_000_000))
        assertEquals(PensionBuyIn(error = R.string.pension_buy_in_negative), parseBuyIn("-1", 3_000_000))
        assertEquals(PensionBuyIn(), parseBuyIn(" ", 3_000_000))
        assertEquals(PensionBuyIn(), parseBuyIn("100", null))
    }

    @Test
    fun theQueryHoldsOnlyWhatDiffersFromTheDefaults() {
        assertEquals(emptyMap(), pensionQuery(PensionPicked(), 3_000_000))
        assertEquals(emptyMap(), pensionQuery(DEFAULT_PICK, 3_000_000))
        assertEquals(
            mapOf("age" to "63", "lump" to "25", "buyIn" to "5000.00"),
            pensionQuery(PensionPicked(63, 2_500, "5'000"), 3_000_000),
        )
        assertEquals(mapOf("lump" to "33.33", "buyIn" to "30000.00"), pensionQuery(PensionPicked(65, 3_333, "90000"), 3_000_000))
        assertEquals(emptyMap(), pensionQuery(PensionPicked(buyIn = "abc"), 3_000_000))
        assertEquals(emptyMap(), pensionQuery(PensionPicked(buyIn = "100"), null))
        assertEquals(listOf(0, 2_500, 5_000, 7_500, 10_000), lumpOptions(2_500))
        assertEquals(listOf(0, 2_500, 3_333, 5_000, 7_500, 10_000), lumpOptions(3_333))
    }

    @Test
    fun onlyAChangedChoiceWaits() =
        runTest {
            val request = PensionRequest()
            val asked = mutableListOf<Map<String, String>>()

            suspend fun load() = request.load { asked += it }

            launch { load() }
            runCurrent()
            assertEquals(1, asked.size)

            request.query = mapOf("age" to "64")
            launch { load() }
            advanceTimeBy(299)
            runCurrent()
            assertEquals(1, asked.size)
            advanceTimeBy(2)
            assertEquals(mapOf("age" to "64"), asked.last())

            // Loading the same choice again, as after a save, does not wait.
            launch { load() }
            runCurrent()
            assertEquals(3, asked.size)
        }

    @Test
    fun theLateAnswerOfAnOlderChoiceIsDropped() =
        runTest {
            val request = PensionRequest()
            val answers = mutableListOf<String>()

            // An answer that arrives although nobody waits for it any more.
            suspend fun load() =
                request.load {
                    withContext(NonCancellable) { delay(1_000) }
                    it["age"] ?: "65"
                }

            request.query = mapOf("age" to "64")
            val older = launch { answers += load() }
            advanceTimeBy(500)
            older.cancel()
            request.query = mapOf("age" to "63")
            launch { answers += load() }
            advanceUntilIdle()
            assertEquals(listOf("63"), answers)
        }

    @Test
    fun aNewCertificateGoesToTheAccountInTheEstimate() {
        val values = CertificateFormValues.of(null, page, "Pension fund")
        assertEquals("", values.id)
        assertEquals(certificate.accountId, values.accountId)
        assertEquals("", values.accountName)
        assertEquals("1.25", values.interest)
        assertTrue(values.early.isEmpty())

        val first = CertificateFormValues.of(null, empty, "Pension fund")
        assertEquals("", first.accountId)
        assertEquals("Pension fund", first.accountName)
    }

    @Test
    fun anArchivedAccountIsOfferedOnlyToItsOwnCertificate() {
        val accounts = listOf(PensionAccount("a", "Open"), PensionAccount("b", "Closed", archived = true))
        assertEquals(listOf("a"), accountChoices(accounts, null).map { it.id })
        assertEquals(listOf("a", "b"), accountChoices(accounts, "b").map { it.id })
    }

    @Test
    fun thePreselectedAccountIsTheCertificatesElseTheCountedOneElseTheFirst() {
        val counted = PensionAccount(certificate.accountId, "Counted")
        val closed = PensionAccount("closed", "Closed", archived = true)
        val other = PensionAccount("other", "Other")
        val two = page.copy(accounts = listOf(closed, other, counted))
        assertEquals(counted.id, CertificateFormValues.of(null, two, "Pension fund").accountId)
        assertEquals(other.id, CertificateFormValues.of(null, two.copy(current = emptyList()), "Pension fund").accountId)
        val old = certificate.copy(id = "old", accountId = closed.id)
        assertEquals(closed.id, CertificateFormValues.of(old, two, "Pension fund").accountId)
    }

    @Test
    fun aNewFundIsSentByNameAndAnExistingOneById() {
        fun sent(values: CertificateFormValues) = values.fields().toMap().let { it["accountId"] to it["accountName"] }

        val existing = CertificateFormValues.of(null, page, "Pension fund")
        assertFalse(existing.newFund)
        assertEquals(certificate.accountId to "", sent(existing))
        // Another fund is named from scratch.
        val another = existing.copy(accountId = "")
        assertTrue(another.newFund)
        assertEquals("", another.accountName)
        assertEquals("" to "Second Fund", sent(another.copy(accountName = " Second Fund ")))
        // A name typed before going back to an account is not sent.
        assertEquals(certificate.accountId to "", sent(existing.copy(accountName = "Second Fund")))

        val first = CertificateFormValues.of(null, empty, "Pension fund")
        assertTrue(first.newFund)
        assertEquals("" to "Pension fund", sent(first))

        val edited = CertificateFormValues.of(certificate, page, "Pension fund").copy(accountId = "", accountName = "Moved")
        assertEquals("" to "Moved", sent(edited))
    }

    @Test
    fun aRefusedAccountShowsWhereTheFundIsBeingFilledIn() {
        val refused = mapOf("accountId" to "Refused.")
        val existing = CertificateFormValues(accountId = "a")
        assertEquals("Refused.", existing.accountError(refused))
        assertNull(existing.fundNameError(refused))
        val another = CertificateFormValues()
        assertNull(another.accountError(refused))
        assertEquals("Refused.", another.fundNameError(refused))
        assertEquals("Too long.", another.fundNameError(refused + ("accountName" to "Too long.")))
    }

    @Test
    fun anUpdateSendsEveryFieldAndTheRowsRepeatTheirNames() {
        val values = CertificateFormValues.of(certificate, page, "Pension fund")
        val more = values.copy(early = values.early + PensionEarlyRow(" 64 ", "200000", ""))
        val fields = more.fields()
        assertEquals(
            listOf(
                "id",
                "accountId",
                "accountName",
                "asOf",
                "savings",
                "projected",
                "interest",
                "yearlyPension",
                "maxBuyIn",
                "homeWithdrawal",
                "earlyAge",
                "earlyCapital",
                "earlyPension",
                "earlyAge",
                "earlyCapital",
                "earlyPension",
            ),
            fields.map { it.first },
        )
        val sent = fields.groupBy({ it.first }, { it.second })
        assertEquals(listOf(certificate.id), sent["id"])
        assertEquals(listOf(certificate.asOf), sent["asOf"])
        assertEquals(listOf("46250.00"), sent["savings"])
        assertEquals(listOf("210000.00"), sent["projected"])
        assertEquals(listOf("1.25"), sent["interest"])
        assertEquals(listOf("10500.00"), sent["yearlyPension"])
        assertEquals(listOf("30000.00"), sent["maxBuyIn"])
        assertEquals(listOf("15000.00"), sent["homeWithdrawal"])
        assertEquals(listOf("63", "64"), sent["earlyAge"])
        assertEquals(listOf("195000.00", "200000"), sent["earlyCapital"])
        assertEquals(listOf("9200.00", ""), sent["earlyPension"])
    }

    @Test
    fun theProfileFormIsPrefilledAndSentWhole() {
        val values = ProfileFormValues.of(page.profile)
        assertEquals("05", values.month)
        assertEquals("1981", values.year)
        assertEquals("88000.00", values.ahvIncome)
        assertEquals(
            listOf(
                "birthMonth" to "1981-05",
                "ahvSource" to "estimate",
                "ahvMonthly" to "",
                "ahvIncome" to "88000.00",
                "ahvMissingYears" to "0",
                "monthlySpending" to "",
            ),
            values.fields(withTax = false),
        )
        assertEquals("", ProfileFormValues.of(empty.profile).fields(withTax = false).toMap()["birthMonth"])
        // Half a birth month goes as it is, for the server to refuse.
        assertEquals("1981-", values.copy(month = "").fields(withTax = false).toMap()["birthMonth"])
        assertEquals("-05", values.copy(year = "").fields(withTax = false).toMap()["birthMonth"])
    }

    @Test
    fun theCantonIsSentOnlyToAServerThatAsksForIt() {
        fun sent(values: ProfileFormValues) = values.fields(withTax = true).toMap().let { it["canton"] to it["married"] }
        assertEquals("" to "", sent(ProfileFormValues.of(page.profile)))
        assertEquals("BE" to "yes", sent(ProfileFormValues.of(lumpSum.profile)))
        assertEquals("" to "no", sent(ProfileFormValues.of(lumpSum.profile).copy(canton = "", married = false)))
        assertTrue(ProfileFormValues.of(lumpSum.profile).fields(withTax = false).none { it.first == "canton" || it.first == "married" })
    }

    @Test
    fun theTaxIsShownOnceSomethingIsPaidOut() {
        assertTrue(showsTax(lumpSum))
        assertTrue(showsTax(page), "asks for the canton")
        assertFalse(showsTax(empty))
        assertFalse(showsTax(lumpSum.copy(cantons = emptyList())), "an older server")
        assertFalse(showsTax(lumpSum.copy(ages = emptyList())), "65 is reached")
        assertFalse(showsTax(page.copy(profile = page.profile.copy(canton = "XX"))), "no tax for a known canton")
        val nothing = page.projection!!.copy(lumpSum = 0, pillar3aCapital = 0)
        assertFalse(showsTax(page.copy(projection = nothing)))
        assertEquals("Bern", cantonOf(lumpSum)?.name)
        assertNull(cantonOf(page))
    }

    @Test
    fun theTaxAddsUpAfterRounding() {
        val shown = taxOf(lumpSum.projection!!.lumpSumTax!!)
        assertEquals(PensionPayoutShown(2046, 10_500_000, 12_026_000, 303_000, 984_000), shown.payouts.single())
        assertEquals(1_287_000, shown.tax)
        assertEquals(10_500_000 + 12_026_000 - 1_287_000L, shown.left)
        assertEquals(387_000, shown.savedApart)
    }

    @Test
    fun aDocumentFillsInWhatItSays() {
        val typed =
            CertificateFormValues(
                accountId = "a",
                asOf = "2025-01-01",
                savings = "1",
                maxBuyIn = "2",
                early = listOf(PensionEarlyRow("60", "3", "4")),
            )
        val found =
            PensionReading("2026-01-01", 4_625_000, 21_000_000, 125, 1_050_000, null, 1_500_000, listOf(PensionEarly(63, 19_500_000, null)))
        val filled = typed.filledIn(found)
        assertEquals(
            CertificateFormValues(
                accountId = "a",
                asOf = "2026-01-01",
                savings = "46250.00",
                projected = "210000.00",
                interest = "1.25",
                yearlyPension = "10500.00",
                maxBuyIn = "2",
                homeWithdrawal = "15000.00",
                early = listOf(PensionEarlyRow("63", "195000.00", "")),
            ),
            filled,
        )
        val other = PensionReading(savings = 100)
        assertEquals(typed.early, typed.filledIn(other).early)
        assertTrue(filled.filledIn(other, before = found).early.isEmpty(), "ages of the document read before")
        assertEquals(listOf(R.string.pension_missing_max_buy_in), notFound(found))
        assertEquals(6, notFound(other).size)
    }

    @Test
    fun theOwnAverageIsNoPlaceholderWhileAmountsAreHidden() {
        assertEquals("1330.00", spendingPlaceholder(page, hideAmounts = false))
        assertNull(spendingPlaceholder(page, hideAmounts = true))
        assertNull(spendingPlaceholder(page.copy(spending = PensionSpending(100_000, own = true)), hideAmounts = false))
        assertNull(spendingPlaceholder(empty, hideAmounts = false))
    }

    @Test
    fun theFormLineShowsAnErrorEvenWhenItBelongsToAField() {
        assertEquals("No.", formError(mapOf("savings" to "Bad.", "form" to "No.")))
        assertEquals("Bad.", formError(mapOf("savings" to "Bad.")))
        assertNull(formError(emptyMap()))
    }

    @Test
    fun aRedirectToThePageStaysInTheApp() {
        assertEquals(Routes.PENSION, Routes.fromWebPath("/pension?age=63"))
    }
}
