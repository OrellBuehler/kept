package ch.orellbuehler.kept.model

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class PensionContractTest {
    @Test
    fun decodesTheProfileAndTheCertificates() {
        val page = Contract.page<PensionPage>("pension")
        assertEquals(PensionProfile("1981-05", "estimate", null, 8_800_000, 0, null), page.profile)
        assertEquals(listOf("Example Pension Fund", "Example Vested Benefits"), page.accounts.map { it.name })
        assertTrue(page.accounts.none { it.archived })
        val account = page.accounts.first()

        val certificate = page.certificates.single()
        assertEquals(listOf(certificate.id), page.current)
        assertEquals(account.id, certificate.accountId)
        assertEquals(account.name, certificate.accountName)
        assertEquals(10, certificate.asOf.length)
        assertEquals(4_625_000, certificate.savings)
        assertEquals(21_000_000, certificate.projected)
        assertEquals(125, certificate.interestBps)
        assertEquals(1_050_000, certificate.yearlyPension)
        assertEquals(listOf(PensionEarly(63, 19_500_000, 920_000)), certificate.early)
        assertEquals(3_000_000, certificate.maxBuyIn)
        assertEquals(1_500_000, certificate.homeWithdrawal)
        assertNull(certificate.problem)
    }

    @Test
    fun decodesTheEstimate() {
        val page = Contract.page<PensionPage>("pension")
        assertEquals(10, page.today.length)
        assertEquals(listOf(PensionUncounted("Example Vested Benefits", "no_certificate")), page.uncounted)
        assertEquals(PensionPillar3a(575_800), page.pillar3a)
        assertEquals(PensionSpending(133_274, own = false), page.spending)
        assertEquals(PensionAhv(250_000), page.ahv)
        assertEquals(listOf(63, 64, 65), page.ages)
        assertEquals(PensionScenario(63, 2_500, 500_000, 3_000_000), page.scenario)
        assertTrue(page.missing.isEmpty())

        val projection = assertNotNull(page.projection)
        assertEquals(5_030_196, projection.lumpSum)
        assertEquals(472, projection.conversionBps)
        assertEquals(listOf("home_withdrawal_first", "lump_sum_consent", "ahv_until_65"), projection.warnings)
        assertEquals(listOf(63, 65), projection.phases.map { it.fromAge })
        val last = projection.phases.last()
        assertEquals(7, last.from.length)
        assertEquals(270_833, last.ahv)
        assertEquals(59_331, last.pensionFund)
        assertEquals(15_525, last.lumpSum)
        assertEquals(33_563, last.pillar3a)
        assertEquals(379_252, last.total)
        assertEquals(371_463, last.low)
        assertEquals(388_154, last.high)
    }

    @Test
    fun decodesTheTaxOnWhatIsPaidOutOnce() {
        val page = Contract.page<PensionPage>("pension.lump-sum")
        assertEquals("BE", page.profile.canton)
        assertEquals(true, page.profile.married)
        assertEquals(26, page.cantons.size)
        val projection = assertNotNull(page.projection)
        assertEquals(10_500_000, projection.lumpSum)
        assertEquals(12_026_117, projection.pillar3aCapital)
        val tax = assertNotNull(projection.lumpSumTax)
        assertEquals(PensionCanton("BE", "Bern", "Bern"), tax.canton)
        assertTrue(tax.married)
        assertEquals(2026, tax.ratesOf)
        assertEquals(listOf(PensionPayout(2046, 10_500_000, 12_026_117, 303_279, 984_494)), tax.payouts)
        assertEquals(386_597, tax.savedApart)
    }

    @Test
    fun withoutACantonThereIsNoTax() {
        val page = Contract.page<PensionPage>("pension")
        assertNull(page.profile.canton)
        assertNull(page.profile.married)
        assertNull(page.projection?.lumpSumTax)
    }

    @Test
    fun decodesThePageBeforeAnythingIsEntered() {
        val page = Contract.page<PensionPage>("pension.empty")
        assertEquals(PensionProfile(), page.profile)
        assertTrue(page.accounts.isEmpty() && page.certificates.isEmpty() && page.current.isEmpty() && page.ages.isEmpty())
        assertNull(page.spending)
        assertNull(page.ahv)
        assertEquals(PensionScenario(65, 0, 0, null), page.scenario)
        assertNull(page.projection)
        assertEquals(listOf("certificate", "birthMonth", "ahv"), page.missing)
    }

    @Test
    fun decodesAPageWithoutTheLeftOutAccounts() {
        val data = Json.parseToJsonElement(Contract.pageJson("pension")).jsonObject
        val page = decodePage<PensionPage>(JsonObject(data - "uncounted").toString())
        assertTrue(page.uncounted.isEmpty())
        assertEquals(2, page.accounts.size)
    }

    @Test
    fun keysAndValuesThisAppDoesNotKnowDoNotBreakIt() {
        val json =
            """{"new":1,"profile":{"ahvSource":"later","extra":true},"missing":["marriage"],
                "certificates":[{"id":"c","problem":"odd","more":{}}],
                "projection":{"warnings":["new_rule"],"conversionBps":null,"phases":[{"fromAge":65,"bonus":1}]}}"""
        val page = decodePage<PensionPage>(json)
        assertEquals("later", page.profile.ahvSource)
        assertEquals("odd", page.certificates.single().problem)
        assertEquals(listOf("new_rule"), page.projection?.warnings)
        assertNull(page.projection?.conversionBps)
        assertEquals(
            65,
            page.projection
                ?.phases
                ?.single()
                ?.fromAge,
        )
    }

    @Test
    fun decodesWhatReadingACertificateAnswers() {
        val answer =
            """{"success":true,"action":"readCertificate","certificate":{"asOf":"2026-01-01","savings":4625000,"projected":21000000,
                "interestBps":125,"yearlyPension":1050000,"maxBuyIn":3000000,"homeWithdrawal":null,"more":1,
                "early":[{"age":63,"capital":19500000,"yearlyPension":920400}]}}"""
        assertEquals(
            PensionReading(
                "2026-01-01",
                4_625_000,
                21_000_000,
                125,
                1_050_000,
                3_000_000,
                null,
                listOf(PensionEarly(63, 19_500_000, 920_400)),
            ),
            ApiJson.decodeFromString<PensionReadResult>(answer).certificate,
        )
    }

    @Test
    fun decodesWhatSavingACertificateAnswers() {
        val answer = """{"success":true,"certificateId":"c","accountId":"a","balanceKept":true}"""
        assertTrue(ApiJson.decodeFromString<PensionSaveResult>(answer).balanceKept)
        assertFalse(ApiJson.decodeFromString<PensionSaveResult>("{}").balanceKept)
    }
}
