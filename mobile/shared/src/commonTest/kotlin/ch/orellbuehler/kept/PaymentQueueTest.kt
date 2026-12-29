package ch.orellbuehler.kept

import io.ktor.client.engine.mock.MockEngine
import io.ktor.client.engine.mock.respond
import io.ktor.client.engine.mock.toByteArray
import io.ktor.http.HttpHeaders
import io.ktor.http.HttpMethod
import io.ktor.http.HttpStatusCode
import io.ktor.http.headersOf
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNotEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class PaymentQueueTest {
    private val secure = MemoryStore()
    private val prefs = MemoryStore()
    private val files = MemoryFiles()
    private val sent = mutableListOf<Pair<String, JsonObject>>()

    /** Status and body of the answer to `addTransaction`; null when the server is out of reach. */
    private var answer: Pair<Int, String>? = 200 to OK

    private var hangs = false
    private var pages = 0

    private fun sdk(copies: SecretFiles = KeepsNothing) =
        KeptSdk(
            secure,
            prefs,
            files = copies,
            waiting = files,
            engine =
                MockEngine { request ->
                    if (request.url.encodedPath.endsWith("/auth/logout")) return@MockEngine respond("{}")
                    val (status, body) = answer ?: error("offline")
                    if (hangs) awaitCancellation()
                    if (request.method == HttpMethod.Get) {
                        pages++
                        return@MockEngine respond(body)
                    }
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
        to: PaymentQueue = sdk().paymentQueue,
    ) = to.logCard("a1", "Checking", "CHF", amount, merchant, "2026-01-05", "CHF", "CHF")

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
            val waiting = assertNotNull(log(to = first.paymentQueue))
            assertNull(waiting.problem)
            assertNotNull(log("CHF 3.00", to = first.paymentQueue))

            val restarted = sdk().paymentQueue
            assertEquals(listOf(-1250L, -300L), restarted.list().map { it.minor })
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
            val payments = sdk().paymentQueue
            answer = 200 to """{"ok":false,"message":"The account is archived.","data":{}}"""
            val refused = assertNotNull(log(to = payments))
            assertEquals("The account is archived.", refused.problem)
            answer = 200 to OK
            payments.send()
            assertEquals(1, sent.size)

            answer = 404 to """{"message":"Not found"}"""
            assertEquals("This account does not exist any more.", payments.add(form(), replaces = refused.id).message)
            assertEquals(refused, payments.list().single())
            payments.remove(refused.id)
            assertTrue(payments.list().isEmpty())
        }

    @Test
    fun asksForTheAmountOfAPaymentInAnotherCurrency() =
        runTest {
            val payments = sdk().paymentQueue
            val foreign = assertNotNull(log("12,50 €", to = payments))
            assertNull(foreign.minor)
            assertEquals("Paid in another currency. Enter the amount in CHF.", foreign.problem)
            assertTrue(sent.isEmpty())

            assertEquals("12,50 €", foreign.fields["note"])
            assertTrue(payments.add(form("-11.80"), replaces = foreign.id).ok)
            assertTrue(payments.list().isEmpty())
            assertEquals("-11.80", sent.single().second.string("amount"))
        }

    @Test
    fun refusesAnUnreadableAmount() =
        runTest {
            val payments = sdk().paymentQueue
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
            val payments = sdk().paymentQueue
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
            assertEquals(1, sdk().paymentQueue.list().size)
            signIn("u2")
            assertTrue(sdk().paymentQueue.list().isEmpty())
            signIn()
            assertTrue(sdk().paymentQueue.list().isEmpty())
        }

    @Test
    fun signingOutRemovesWhatWaits() =
        runTest {
            val sdk = sdk()
            answer = null
            assertNotNull(log(to = sdk.paymentQueue))
            sdk.logout()
            assertTrue(files.texts.isEmpty())
        }

    private fun form(
        amount: String = "-12.50",
        date: String = "2026-01-05",
    ) = FormBody()
        .set("bookingDate", date)
        .set("amount", amount)
        .set("counterpartyName", "Example Shop")
        .set("categoryId", "c1")

    private suspend fun PaymentQueue.add(
        form: FormBody = form(),
        replaces: String? = null,
    ) = add("a1", "Checking", "CHF", form, replaces)

    @Test
    fun aTypedPaymentIsSentAsTheFormHoldsIt() =
        runTest {
            val queue = sdk().paymentQueue
            val answer = queue.add()
            assertTrue(answer.ok)
            assertFalse(answer.waiting)
            val (path, fields) = sent.single()
            assertEquals("accounts/a1", path)
            assertEquals("-12.50", fields.string("amount"))
            assertEquals("c1", fields.string("categoryId"))
            assertEquals("on", fields.string("typedNow"))
            assertEquals(36, fields.string("requestId")?.length)
            assertTrue(files.texts.isEmpty())
            assertEquals(PaymentQueueState(), queue.state.value)
        }

    @Test
    fun aTypedPaymentWaitsForTheServer() =
        runTest {
            answer = null
            val answered = sdk().paymentQueue.add()
            assertTrue(answered.ok)
            assertTrue(answered.waiting)

            val restarted = sdk().paymentQueue
            assertTrue(
                restarted.state.value.payments
                    .isEmpty(),
            )
            val waiting = restarted.list().single()
            assertEquals(listOf(waiting), restarted.state.value.payments)
            assertTrue(restarted.state.value.unsent)
            assertEquals("Example Shop", waiting.title)
            assertEquals(-1250L, waiting.minor)

            answer = 200 to OK
            restarted.send()
            assertEquals(PaymentQueueState(sent = 1), restarted.state.value)
            val fields = sent.single().second
            assertEquals(waiting.id, fields.string("requestId"))
            assertEquals("c1", fields.string("categoryId"))
            assertNull(fields.string("typedNow"))
        }

    @Test
    fun aServerThatDoesNotAnswerInTimeIsOutOfReach() =
        runTest {
            answer = 200 to OK
            hangs = true
            val sdk = sdk()
            val queue = PaymentQueue(sdk, files, timeoutMillis = 20, shortTimeoutMillis = 10)
            assertTrue(queue.add().waiting)
            assertFalse(sdk.reachable)
            assertEquals(1, queue.list().size)
        }

    @Test
    fun aRefusedFormStaysWithTheUser() =
        runTest {
            val queue = sdk().paymentQueue
            answer = 200 to """{"ok":false,"message":"Not an IBAN.","data":{"errors":{"counterpartyIban":["Not an IBAN."]}}}"""
            assertEquals(mapOf("counterpartyIban" to "Not an IBAN."), queue.add().fieldErrors)
            answer = 500 to "{}"
            val failed = queue.add()
            assertFalse(failed.ok)
            assertNotNull(failed.message)
            assertTrue(queue.list().isEmpty())
        }

    @Test
    fun anAmountNobodyCanReadIsNotKept() =
        runTest {
            val queue = sdk().paymentQueue
            answer = null
            for (amount in listOf("", "-", "0", "12.345", "lunch")) {
                val refused = queue.add(form(amount))
                assertFalse(refused.ok)
                assertEquals(setOf("amount"), refused.fieldErrors.keys)
            }
            assertEquals(setOf("bookingDate"), queue.add(form(date = "")).fieldErrors.keys)
            assertTrue(queue.list().isEmpty())
        }

    @Test
    fun anEditTakesThePlaceOfTheWaitingPayment() =
        runTest {
            val queue = sdk().paymentQueue
            answer = null
            queue.add()
            queue.add(form("-3"))
            val first = queue.list().first()

            assertTrue(queue.add(form("-21.50"), replaces = first.id).waiting)
            assertEquals(listOf(-2150L, -300L), queue.list().map { it.minor })
            val edited = queue.list().first()
            assertNotEquals(first.id, edited.id)

            answer = 200 to """{"ok":false,"message":"The account is archived.","data":{}}"""
            assertFalse(queue.add(form("-22"), replaces = edited.id).ok)
            assertEquals(edited, queue.list().first())

            answer = 200 to OK
            assertTrue(queue.add(form("-22"), replaces = edited.id).ok)
            assertEquals(listOf(-300L), queue.list().map { it.minor })
            assertEquals(1, queue.state.value.sent)
            assertNull(sent.last().second.string("typedNow"))
            val tries = sent.size
            assertFalse(queue.add(form("-22"), replaces = edited.id).ok)
            assertEquals(tries, sent.size)
        }

    @Test
    fun saysSoWhenATypedPaymentCannotBeKeptOrSent() =
        runTest {
            files.full = true
            val queue = sdk().paymentQueue
            assertTrue(queue.add().ok)
            answer = null
            assertFailsWith<KeptException> { queue.add() }
        }

    @Test
    fun aRefusalOfALateOneCountsAsAProblem() =
        runTest {
            val queue = sdk().paymentQueue
            answer = null
            queue.add()
            answer = 200 to """{"ok":false,"message":"The account is archived.","data":{}}"""
            queue.send()
            assertEquals(1, queue.state.value.problems)
            assertFalse(queue.state.value.unsent)
            assertEquals(0, queue.state.value.sent)
        }

    @Test
    fun paymentsKeptByAnOlderVersionAreSent() =
        runTest {
            files.texts["card-payments"] =
                """{"owner":"https://kept.example.org|u1","payments":[
                {"id":"r1","accountId":"a1","accountName":"Checking","currency":"CHF","minor":1250,"paid":"CHF 12.50",
                "merchant":"","date":"2026-01-05"},
                {"id":"r2","accountId":"a1","accountName":"Checking","currency":"CHF","paid":"12,50 €","merchant":"Example Shop",
                "date":"2026-01-05","note":"12,50 €","problem":"Paid in another currency."}]}"""
            val queue = sdk().paymentQueue
            queue.send()
            val (_, fields) = sent.single()
            assertEquals("r1", fields.string("requestId"))
            assertEquals("-12.50", fields.string("amount"))
            assertEquals("Card payment", fields.string("description"))
            val left = queue.list().single()
            assertEquals("Paid in another currency.", left.problem)
            assertEquals("12,50 €", left.paid)
            assertNull(left.minor)
        }

    @Test
    fun theFormIsReadyBeforeItIsNeeded() =
        runTest {
            val copies = MemoryFiles()
            val sdk = sdk(copies)
            answer = null
            sdk.paymentQueue.prepareForm()
            answer = 200 to """{"data":{"accounts":[]}}"""
            sdk.paymentQueue.prepareForm()
            sdk.paymentQueue.prepareForm()
            assertEquals(1, pages)
            assertNotNull(sdk.copies.page(PaymentQueue.FORM_PATH, PaymentQueue.FORM_QUERY))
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
