package ch.orellbuehler.kept

import io.ktor.client.engine.mock.MockEngine
import io.ktor.client.engine.mock.respond
import io.ktor.client.engine.mock.toByteArray
import io.ktor.http.HttpHeaders
import io.ktor.http.HttpStatusCode
import io.ktor.http.headersOf
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class CardPaymentsTest {
    private val secure = MemoryStore()
    private val prefs = MemoryStore()
    private val files = MemoryFiles()
    private val sent = mutableListOf<Pair<String, JsonObject>>()

    /** Status and body of the answer to `addTransaction`; null when the server is out of reach. */
    private var answer: Pair<Int, String>? = 200 to OK

    private fun sdk() =
        KeptSdk(
            secure,
            prefs,
            waiting = files,
            engine =
                MockEngine { request ->
                    if (request.url.encodedPath.endsWith("/auth/logout")) return@MockEngine respond("{}")
                    val (status, body) = answer ?: error("offline")
                    val fields = assertNotNull(parseObject(request.body.toByteArray().decodeToString()))
                    sent += request.url.encodedPath.removePrefix("/api/app/v1/pages/") to fields
                    respond(body, HttpStatusCode.fromValue(status), headersOf(HttpHeaders.ContentType, "application/json"))
                },
        )

    init {
        signIn()
    }

    private fun signIn(user: String = "u1") {
        prefs.set("server.url", "https://kept.example.org")
        prefs.set("session.user", """{"id":"$user","username":"alice","displayName":null,"role":"user"}""")
        secure.set("session.token", "tok")
    }

    private suspend fun log(
        amount: String = "CHF 12.50",
        merchant: String = "Example Shop",
        to: CardPayments = sdk().cardPayments,
    ) = to.log("a1", "Checking", "CHF", amount, merchant, "2026-01-05", "CHF", "CHF")

    @Test
    fun sendsAPaymentAtOnce() =
        runTest {
            assertNull(log())
            val (path, fields) = sent.single()
            assertEquals("accounts/a1", path)
            assertEquals("-12.50", fields.string("amount"))
            assertEquals("Example Shop", fields.string("counterpartyName"))
            assertEquals("2026-01-05", fields.string("bookingDate"))
            assertEquals(36, fields.string("requestId")?.length)
            assertTrue(files.texts.isEmpty())
        }

    @Test
    fun keepsItUntilTheServerAnswers() =
        runTest {
            val first = sdk()
            answer = null
            val waiting = assertNotNull(log(to = first.cardPayments))
            assertNull(waiting.problem)
            assertNotNull(log("CHF 3.00", to = first.cardPayments))

            val restarted = sdk().cardPayments
            assertEquals(listOf(1250L, 300L), restarted.list().map { it.minor })
            answer = 500 to "{}"
            restarted.send()
            assertEquals(2, restarted.list().size)
            assertEquals(2, sent.size)

            answer = 200 to OK
            restarted.send()
            assertTrue(restarted.list().isEmpty())
            val ids = sent.map { it.second.string("requestId") }
            assertEquals(waiting.id, ids.first())
            assertEquals(ids.take(2), ids.drop(2))
        }

    @Test
    fun leavesWhatTheServerRefusesToTheUser() =
        runTest {
            val payments = sdk().cardPayments
            answer = 200 to """{"ok":false,"message":"The account is archived.","data":{}}"""
            val refused = assertNotNull(log(to = payments))
            assertEquals("The account is archived.", refused.problem)
            answer = 200 to OK
            payments.send()
            assertEquals(1, sent.size)

            answer = 404 to """{"message":"Not found"}"""
            payments.complete(refused.id, "CHF", "12.50")
            assertEquals("This account does not exist any more.", payments.list().single().problem)
            payments.remove(refused.id)
            assertTrue(payments.list().isEmpty())
        }

    @Test
    fun asksForTheAmountOfAPaymentInAnotherCurrency() =
        runTest {
            val payments = sdk().cardPayments
            val foreign = assertNotNull(log("12,50 €", to = payments))
            assertNull(foreign.minor)
            assertEquals("Paid in another currency. Enter the amount in CHF.", foreign.problem)
            assertTrue(sent.isEmpty())

            assertFailsWith<KeptException> { payments.complete(foreign.id, "CHF", "0") }
            payments.complete(foreign.id, "CHF", "11.80")
            assertTrue(payments.list().isEmpty())
            assertEquals("-11.80", sent.single().second.string("amount"))
            assertEquals("12,50 €", sent.single().second.string("note"))
        }

    @Test
    fun refusesAnUnreadableAmount() =
        runTest {
            val payments = sdk().cardPayments
            for (text in listOf("", "0.0", "CHF 0.00", "-12.50", "CHF")) {
                assertFailsWith<KeptException> { log(text, to = payments) }
            }
            assertTrue(payments.list().isEmpty())
        }

    @Test
    fun aPaymentWithoutAShopSaysWhatItIs() =
        runTest {
            assertNull(log(merchant = " "))
            assertEquals("Card payment", sent.single().second.string("description"))
        }

    @Test
    fun saysSoWhenAPaymentCannotBeKeptOrSent() =
        runTest {
            files.full = true
            val payments = sdk().cardPayments
            assertNull(log(to = payments))
            answer = null
            assertFailsWith<KeptException> { log(to = payments) }
        }

    @Test
    fun waitsThroughASessionThatEndedForItsOwnerOnly() =
        runTest {
            answer = 401 to """{"message":"Sign in to continue."}"""
            assertNotNull(log())
            assertFailsWith<KeptException> { log() }

            signIn()
            assertEquals(1, sdk().cardPayments.list().size)
            signIn("u2")
            assertTrue(sdk().cardPayments.list().isEmpty())
            signIn()
            assertTrue(sdk().cardPayments.list().isEmpty())
        }

    @Test
    fun signingOutRemovesWhatWaits() =
        runTest {
            val sdk = sdk()
            answer = null
            assertNotNull(log(to = sdk.cardPayments))
            sdk.logout()
            assertTrue(files.texts.isEmpty())
        }

    @Test
    fun readsAmountsAsPhonesWriteThem() {
        fun read(
            text: String,
            symbol: String? = "CHF",
            currency: String? = "CHF",
        ) = readPaidAmount(text, "CHF", symbol, currency)?.let { it.currency to it.minor }

        assertEquals("CHF" to 1250L, read("CHF 12.50"))
        assertEquals("CHF" to 1250L, read("CHF\u00A012.50"))
        assertEquals("CHF" to 1250L, read("12.5"))
        assertEquals("CHF" to 1200L, read("12"))
        assertEquals("CHF" to 1250L, read("Fr. 12.50"))
        assertEquals("CHF" to 123450L, read("CHF 1’234.50"))
        assertEquals("CHF" to 123450L, read("1 234,50 CHF"))
        assertEquals("CHF" to 123400L, read("CHF 1,234"))
        assertEquals("CHF" to 123456750L, read("CHF 1,234,567.50"))
        assertEquals("EUR" to 1250L, read("12,50 €"))
        assertEquals("EUR" to 123450L, read("€1.234,50"))
        assertEquals("USD" to 500L, read("$5.00"))
        assertEquals("CAD" to 500L, read("$5.00", "$", "CAD"))
        assertEquals("SEK" to 9900L, read("99,00 kr", "kr", "SEK"))
        assertEquals("JPY" to 1234L, read("¥1,234"))
        assertEquals("KWD" to 1234L, read("KWD 1.234"))
        assertEquals("ZŁ" to 1250L, read("12,50 zł"))
        assertNull(read("CHF 12.505.1x9"))
        assertNull(read("12.5051"))
        assertNull(read("(12.50)"))
        assertNull(read("−12.50"))
        assertNull(read("CHF 1234567890123.00"))
    }

    private companion object {
        const val OK = """{"ok":true,"data":{"success":true}}"""
    }
}
