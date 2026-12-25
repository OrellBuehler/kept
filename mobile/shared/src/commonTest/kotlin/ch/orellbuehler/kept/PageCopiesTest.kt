package ch.orellbuehler.kept

import io.ktor.client.engine.mock.MockEngine
import io.ktor.client.engine.mock.MockRequestHandleScope
import io.ktor.client.engine.mock.respond
import io.ktor.client.request.HttpRequestData
import io.ktor.client.request.HttpResponseData
import io.ktor.http.HttpHeaders
import io.ktor.http.HttpStatusCode
import io.ktor.http.headersOf
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class MemoryFiles : SecretFiles {
    val texts = mutableMapOf<String, String>()
    var full = false

    override fun read(name: String): String? = texts[name]

    override fun write(
        name: String,
        text: String,
    ): Boolean {
        if (full) return false
        texts[name] = text
        return true
    }

    override fun remove(name: String) {
        texts.remove(name)
    }

    override fun clear() = texts.clear()
}

class PageCopiesTest {
    private val files = MemoryFiles()
    private var time = 1_000L
    private val copies = PageCopies(files) { time }

    private suspend fun keep(
        path: String,
        json: String,
        query: Map<String, String> = emptyMap(),
    ) = copies.keepPage(path, query, json) { true }

    @Test
    fun returnsTheLastAnswerWithItsTime() =
        runTest {
            keep("bills", """{"a":1}""")
            time = 2_000
            keep("bills", "{\"a\":\"two\\nlines\"}")
            assertEquals(PageCopy("{\"a\":\"two\\nlines\"}", 2_000), copies.page("bills"))
            assertNull(copies.page("accounts"))
        }

    @Test
    fun survivesARestart() =
        runTest {
            keep("bills", "{}")
            assertEquals(PageCopy("{}", 1_000), PageCopies(files) { 0 }.page("bills"))
        }

    @Test
    fun keepsEveryQueryApart() =
        runTest {
            keep("payments", "1", mapOf("q" to "a", "page" to "2"))
            keep("payments", "2", mapOf("q" to "a&page=2"))
            keep("payments", "3")
            assertEquals("1", copies.page("payments", mapOf("page" to "2", "q" to "a"))?.json)
            assertEquals("2", copies.page("payments", mapOf("q" to "a&page=2"))?.json)
            assertEquals("3", copies.page("payments")?.json)
        }

    @Test
    fun leavesFormsAndSettingsOut() =
        runTest {
            for (path in listOf("settings/account", "settings/notifications", "import", "import/p1/mapping", "bills/new")) keep(path, "{}")
            assertTrue(files.texts.isEmpty())
            keep("accounts/a1/imports", "{}")
            assertNotNull(copies.page("accounts/a1/imports"))
        }

    @Test
    fun dropsTheOldestWhenThereAreTooMany() =
        runTest {
            keep("bills", "first")
            repeat(PageCopies.MAX_COPIES - 1) { keep("bills/$it", "x") }
            keep("bills", "again")
            keep("budgets", "new")
            assertEquals("again", copies.page("bills")?.json)
            assertNull(copies.page("bills/0"))
            assertEquals("x", copies.page("bills/1")?.json)
            assertEquals("new", copies.page("budgets")?.json)
            assertEquals(PageCopies.MAX_COPIES + 1, files.texts.size)
        }

    @Test
    fun aTextThatCannotBeKeptLeavesNoOlderOneBehind() =
        runTest {
            keep("bills", "old")
            files.full = true
            keep("bills", "new")
            files.full = false
            assertNull(copies.page("bills"))
        }

    @Test
    fun anUnreadableTextOrIndexCountsAsMissing() =
        runTest {
            keep("bills", "{}")
            files.texts["1"] = "garbage"
            assertNull(copies.page("bills"))
            files.texts["index"] = "garbage"
            assertNull(PageCopies(files) { 0 }.page("bills"))
        }

    @Test
    fun keepsNothingAfterSigningOut() =
        runTest {
            keep("bills", "{}")
            copies.clear()
            assertTrue(files.texts.isEmpty())
            copies.keepPage("bills", emptyMap(), "{}") { false }
            assertTrue(files.texts.isEmpty())
            assertNull(copies.page("bills"))
        }
}

class PageCopiesSdkTest {
    private val secure = MemoryStore()
    private val prefs = MemoryStore()
    private val files = MemoryFiles()
    private var handler: suspend MockRequestHandleScope.(HttpRequestData) -> HttpResponseData = { json("{}") }

    private fun MockRequestHandleScope.json(
        body: String,
        status: Int = 200,
    ) = respond(body, HttpStatusCode.fromValue(status), headersOf(HttpHeaders.ContentType, "application/json"))

    private suspend fun signedIn(
        probeAfterMillis: Long = 60_000,
        probeTimeoutMillis: Long = 60_000,
    ): KeptSdk {
        val sdk =
            KeptSdk(
                secure,
                prefs,
                files,
                engine = MockEngine { handler(it) },
                probeAfterMillis = probeAfterMillis,
                probeTimeoutMillis = probeTimeoutMillis,
            )
        handler = { request ->
            if (request.url.encodedPath.endsWith("/server")) {
                json("""{"app":"kept","version":"0.9.0","apiLevel":1}""")
            } else {
                json("""{"status":"ok","token":"tok","user":{"id":"u1","username":"alice"}}""")
            }
        }
        sdk.connect("kept.example.org")
        sdk.login("alice", "pw")
        return sdk
    }

    @Test
    fun keepsWhatAPageAnswered() =
        runTest {
            val sdk = signedIn()
            handler = { json("""{"data":{"month":"2026-12"}}""") }
            val page = sdk.page("budgets", mapOf("month" to "2026-12"))
            assertEquals(page.json, sdk.copies.page("budgets", mapOf("month" to "2026-12"))?.json)
            assertTrue(sdk.reachable)

            handler = { throw IllegalStateException("no route") }
            assertEquals(KeptErrorKind.NETWORK, assertFailsWith<KeptException> { sdk.page("budgets") }.kind)
            assertFalse(sdk.reachable)
            assertNotNull(sdk.copies.page("budgets", mapOf("month" to "2026-12")))

            handler = { json("""{"redirect":"/bills"}""") }
            sdk.page("budgets")
            assertTrue(sdk.reachable)
            assertNull(sdk.copies.page("budgets"))
        }

    @Test
    fun aPageThatIsGoneTakesItsCopyWithIt() =
        runTest {
            val sdk = signedIn()
            handler = { json("""{"data":{}}""") }
            sdk.page("bills/b1")
            handler = { json("""{"message":"Bill not found"}""", 404) }
            assertFailsWith<KeptException> { sdk.page("bills/b1") }
            assertNull(sdk.copies.page("bills/b1"))
        }

    @Test
    fun aProxyWithoutItsServerCountsAsOutOfReach() =
        runTest {
            val sdk = signedIn()
            for (status in listOf(502, 503, 504, 530)) {
                handler = { json("<html>", status) }
                assertEquals(KeptErrorKind.NETWORK, assertFailsWith<KeptException> { sdk.page("bills") }.kind)
                assertFalse(sdk.reachable)
            }
            handler = { json("""{"message":"Internal error"}""", 500) }
            assertEquals(KeptErrorKind.SERVER, assertFailsWith<KeptException> { sdk.page("bills") }.kind)
            assertTrue(sdk.reachable)
        }

    @Test
    fun signingOutAndAnEndedSessionRemoveTheCopies() =
        runTest {
            val sdk = signedIn()
            handler = { json("""{"data":{}}""") }
            sdk.page("bills")
            sdk.logout()
            assertTrue(files.texts.isEmpty())

            val again = signedIn()
            handler = { json("""{"data":{}}""") }
            again.page("bills")
            handler = { json("""{"message":"Sign in to continue."}""", 401) }
            assertFailsWith<KeptException> { again.page("accounts") }
            assertTrue(files.texts.isEmpty())
        }

    @Test
    fun anAnswerThatArrivesAfterSigningOutIsNotKept() =
        runTest {
            val sdk = signedIn()
            val asked = CompletableDeferred<Unit>()
            val answer = CompletableDeferred<Unit>()
            handler = { request ->
                if (request.url.encodedPath.endsWith("/bills")) {
                    asked.complete(Unit)
                    answer.await()
                }
                json("""{"data":{}}""")
            }
            val page = async { sdk.page("bills") }
            asked.await()
            sdk.logout()
            answer.complete(Unit)
            page.await()
            assertTrue(files.texts.isEmpty())
        }

    @Test
    fun aHangingRequestEndsWhenTheServerDoesNotAnswerAtAll() =
        runTest {
            val sdk = signedIn(probeAfterMillis = 20, probeTimeoutMillis = 20)
            handler = { awaitCancellation() }
            assertEquals(KeptErrorKind.NETWORK, assertFailsWith<KeptException> { sdk.page("bills") }.kind)
            assertFalse(sdk.reachable)
        }

    @Test
    fun aSlowPageIsWaitedForWhileTheServerAnswers() =
        runTest {
            val sdk = signedIn(probeAfterMillis = 20, probeTimeoutMillis = 10_000)
            val probed = CompletableDeferred<Unit>()
            handler = { request ->
                if (request.url.encodedPath.endsWith("/server")) {
                    probed.complete(Unit)
                    json("{}")
                } else {
                    probed.await()
                    json("""{"data":{"slow":true}}""")
                }
            }
            assertEquals("""{"slow":true}""", sdk.page("bills").json)
        }

    @Test
    fun theSessionStartsFromItsCopy() =
        runTest {
            val sdk = signedIn()
            assertNull(sdk.sessionCopy())
            handler = {
                json(
                    """{"user":{"id":"u1","username":"alice"},"today":"2026-12-25","overdueBills":2,
                    "preferences":{"locale":"de-CH","ibanDisplay":"masked","blurAmounts":false}}""",
                )
            }
            sdk.session()
            prefs.set("amounts.hidden", "true")
            val copy = assertNotNull(sdk.sessionCopy())
            assertEquals("de-CH", copy.preferences.locale)
            assertEquals("masked", copy.preferences.ibanDisplay)
            assertEquals(2, copy.overdueBills)
            assertEquals("", copy.today)
            assertTrue(copy.preferences.blurAmounts)
        }
}
