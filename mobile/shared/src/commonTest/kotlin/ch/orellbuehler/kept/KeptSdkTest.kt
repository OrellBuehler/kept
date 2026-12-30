package ch.orellbuehler.kept

import io.ktor.client.engine.mock.MockEngine
import io.ktor.client.engine.mock.MockRequestHandleScope
import io.ktor.client.engine.mock.respond
import io.ktor.client.engine.mock.toByteArray
import io.ktor.client.request.HttpRequestData
import io.ktor.client.request.HttpResponseData
import io.ktor.http.HttpHeaders
import io.ktor.http.HttpStatusCode
import io.ktor.http.headersOf
import io.ktor.utils.io.ByteChannel
import io.ktor.utils.io.cancel
import io.ktor.utils.io.writeFully
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout
import kotlinx.io.buffered
import kotlinx.io.files.Path
import kotlinx.io.files.SystemFileSystem
import kotlinx.io.files.SystemTemporaryDirectory
import kotlinx.io.readByteArray
import kotlin.random.Random
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNull
import kotlin.test.assertTrue

class MemoryStore : KeyValueStore {
    val values = mutableMapOf<String, String>()

    override fun get(key: String): String? = values[key]

    override fun set(
        key: String,
        value: String?,
    ) {
        if (value == null) values.remove(key) else values[key] = value
    }
}

private const val USER = """{"id":"u1","username":"alice","displayName":"Alice","role":"admin"}"""
private const val SERVER = """{"app":"kept","version":"0.6.0","apiLevel":1,"setupRequired":false}"""

class KeptSdkTest {
    private val secure = MemoryStore()
    private val prefs = MemoryStore()
    private val requests = mutableListOf<HttpRequestData>()

    private fun sdk(handler: suspend MockRequestHandleScope.(HttpRequestData) -> HttpResponseData): KeptSdk =
        KeptSdk(
            secure,
            prefs,
            engine =
                MockEngine { request ->
                    requests += request
                    handler(request)
                },
        )

    private fun MockRequestHandleScope.json(
        body: String,
        status: Int = 200,
        retryAfter: String? = null,
    ): HttpResponseData =
        respond(
            body,
            HttpStatusCode.fromValue(status),
            if (retryAfter == null) {
                headersOf(HttpHeaders.ContentType, "application/json")
            } else {
                headersOf(HttpHeaders.ContentType to listOf("application/json"), HttpHeaders.RetryAfter to listOf(retryAfter))
            },
        )

    private suspend fun signedIn(handler: suspend MockRequestHandleScope.(HttpRequestData) -> HttpResponseData): KeptSdk {
        val sdk =
            sdk { request ->
                when (request.url.encodedPath) {
                    "/api/app/v1/server" -> json(SERVER)
                    "/api/app/v1/auth/login" ->
                        json(
                            """{"status":"ok","token":"tok","expiresAt":"2030-01-01T00:00:00.000Z","user":$USER}""",
                        )
                    else -> handler(request)
                }
            }
        sdk.connect("kept.example.org")
        sdk.login("alice", "pw")
        return sdk
    }

    @Test
    fun normalizesWhatAUserTypes() {
        assertEquals("https://kept.example.org", normalizeServerUrl(" kept.example.org/ "))
        assertEquals("http://192.168.1.5:3000", normalizeServerUrl("http://192.168.1.5:3000/"))
        assertEquals("https://example.org/kept", normalizeServerUrl("HTTPS://Example.org/kept/?x=1#y"))
        assertNull(normalizeServerUrl(""))
        assertNull(normalizeServerUrl("two words"))
        assertNull(normalizeServerUrl("ftp://example.org"))
        assertNull(normalizeServerUrl("https://user:pw@example.org"))
    }

    @Test
    fun connectRemembersAKeptServer() =
        runTest {
            val sdk = sdk { json(SERVER) }
            assertIs<SessionState.NoServer>(sdk.state.value)
            val info = sdk.connect("kept.example.org/")
            assertEquals("0.6.0", info.version)
            assertEquals("https://kept.example.org/api/app/v1/server", requests.single().url.toString())
            assertEquals(SessionState.SignedOut("https://kept.example.org"), sdk.state.value)
            assertFalse(sdk.insecure)
        }

    @Test
    fun asksTheServerForItsVersionAgain() =
        runTest {
            var answer: MockRequestHandleScope.() -> HttpResponseData = { json(SERVER) }
            val sdk = sdk { answer() }
            sdk.connect("kept.example.org")

            // In real time: the clock of the test would run into the time limit before the answer.
            withContext(Dispatchers.Default) {
                answer = { json("""{"app":"kept","version":"0.11.0","apiLevel":1,"setupRequired":false}""") }
                assertEquals("0.11.0", sdk.serverInfo().version)
                answer = { json("""{"app":"kept","apiLevel":1}""") }
                assertEquals("", sdk.serverInfo().version)

                answer = { respond("Bad gateway", HttpStatusCode.BadGateway) }
                assertEquals(KeptErrorKind.NETWORK, assertFailsWith<KeptException> { sdk.serverInfo() }.kind)
                answer = { respond("<html>") }
                assertEquals(KeptErrorKind.SERVER, assertFailsWith<KeptException> { sdk.serverInfo() }.kind)
                answer = { throw IllegalStateException("no route") }
                assertEquals(KeptErrorKind.NETWORK, assertFailsWith<KeptException> { sdk.serverInfo() }.kind)
            }
            assertEquals(SessionState.SignedOut("https://kept.example.org"), sdk.state.value)
        }

    @Test
    fun theOlderOfAppAndServerIsOutdated() {
        fun outdated(
            app: String,
            server: String,
        ) = ServerInfo(version = server).outdated(app)

        assertNull(outdated("0.10.0", "0.10.0"))
        assertEquals(Outdated.APP, outdated("0.9.2", "0.10.0"))
        assertEquals(Outdated.APP, outdated("0.99.99", "1.0.0"))
        assertEquals(Outdated.SERVER, outdated("0.10.0", "0.9.2"))
        assertEquals(Outdated.SERVER, outdated("1.0.0", "0.99.99"))
        assertNull(outdated("0.10.0", "0.10.1"))
        assertNull(outdated("0.10.1", "0.10.0"))
        assertNull(outdated("0.11.0", "0.11.0-rc.1"))
        for (unknown in listOf("", "dev", "1.0", "main", "0.10", "x0.10.0")) {
            assertNull(outdated("0.10.0", unknown), unknown)
            assertNull(outdated(unknown, "0.10.0"), unknown)
        }
    }

    private val browserStart =
        """{"request":"req","secret":"sec","path":"/login/app?request=req","expiresAt":"2030-01-01T00:00:00.000Z"}"""
    private val browserBack = "ch.orellbuehler.kept://signin?request=req&code=cod"

    @Test
    fun signsInThroughTheBrowser() =
        runTest {
            val sdk =
                sdk { request ->
                    when (request.url.encodedPath) {
                        "/api/app/v1/server" -> json(SERVER)
                        "/api/app/v1/auth/browser" -> json(browserStart)
                        else -> json("""{"status":"ok","token":"tok3","user":$USER}""")
                    }
                }
            sdk.connect("kept.example.org")
            assertFalse(sdk.browserSignInPending)
            assertEquals("https://kept.example.org/login/app?request=req", sdk.startBrowserSignIn())
            assertTrue(sdk.browserSignInPending)
            assertIs<SessionState.SignedOut>(sdk.state.value)

            assertEquals("alice", sdk.finishBrowserSignIn(browserBack).username)
            assertEquals("tok3", secure.values["session.token"])
            assertIs<SessionState.SignedIn>(sdk.state.value)
            assertFalse(sdk.browserSignInPending)
            assertEquals(
                """{"request":"req","secret":"sec","code":"cod"}""",
                requests
                    .last()
                    .body
                    .toByteArray()
                    .decodeToString(),
            )
        }

    @Test
    fun aReturnThatIsNotOfTheWaitingSignInAsksNothingAndKeepsIt() =
        runTest {
            val sdk =
                sdk { request ->
                    when (request.url.encodedPath) {
                        "/api/app/v1/server" -> json(SERVER)
                        else -> json(browserStart)
                    }
                }
            sdk.connect("kept.example.org")
            assertEquals(410, assertFailsWith<KeptException> { sdk.finishBrowserSignIn(browserBack) }.status)

            sdk.startBrowserSignIn()
            val sent = requests.size
            for (stray in listOf(
                "ch.orellbuehler.kept://signin",
                "ch.orellbuehler.kept://signin?request=req",
                "ch.orellbuehler.kept://signin?request=other&code=cod",
                "ch.orellbuehler.kept://signin?request=req&code=",
            )) {
                assertEquals(410, assertFailsWith<KeptException> { sdk.finishBrowserSignIn(stray) }.status, stray)
            }
            assertEquals(sent, requests.size)
            assertTrue(sdk.browserSignInPending)
        }

    @Test
    fun browserSignInEndsWhenItExpiredOrWasCancelledAndSurvivesAnOutage() =
        runTest {
            var status = 503
            val sdk =
                sdk { request ->
                    when (request.url.encodedPath) {
                        "/api/app/v1/server" -> json(SERVER)
                        "/api/app/v1/auth/browser" -> json(browserStart)
                        else -> json("""{"message":"Your sign-in expired. Start again."}""", status)
                    }
                }
            sdk.connect("kept.example.org")
            sdk.startBrowserSignIn()
            assertEquals(503, assertFailsWith<KeptException> { sdk.finishBrowserSignIn(browserBack) }.status)
            assertTrue(sdk.browserSignInPending)

            status = 410
            assertEquals(410, assertFailsWith<KeptException> { sdk.finishBrowserSignIn(browserBack) }.status)
            assertFalse(sdk.browserSignInPending)

            sdk.startBrowserSignIn()
            sdk.cancelBrowserSignIn()
            assertFalse(sdk.browserSignInPending)

            sdk.startBrowserSignIn()
            sdk.connect("kept.example.org")
            assertFalse(sdk.browserSignInPending)
        }

    @Test
    fun browserSignInNeedsAServerThatKnowsItAndAPathOnThatServer() =
        runTest {
            var answer = """{"message":"Sign in to continue."}"""
            var status = 401
            val sdk =
                sdk { request ->
                    when (request.url.encodedPath) {
                        "/api/app/v1/server" -> json(SERVER)
                        else -> json(answer, status)
                    }
                }
            sdk.connect("kept.example.org")
            val old = assertFailsWith<KeptException> { sdk.startBrowserSignIn() }
            assertEquals(KeptErrorKind.REJECTED, old.kind)
            assertTrue(old.message!!.contains("Update Kept"))
            assertIs<SessionState.SignedOut>(sdk.state.value)

            status = 200
            for (path in listOf("https://elsewhere.example/login", "//elsewhere.example/login", "login/app")) {
                answer = """{"request":"req","secret":"sec","path":"$path"}"""
                assertEquals(KeptErrorKind.SERVER, assertFailsWith<KeptException> { sdk.startBrowserSignIn() }.kind, path)
            }
            assertFalse(sdk.browserSignInPending)
        }

    @Test
    fun connectRefusesWhatIsNotKept() =
        runTest {
            for (body in listOf("<html>", """{"app":"other"}""", """{"app":"kept","apiLevel":0}""")) {
                val sdk = sdk { json(body) }
                val error = assertFailsWith<KeptException> { sdk.connect("example.org") }
                assertEquals(KeptErrorKind.NOT_KEPT, error.kind)
                assertIs<SessionState.NoServer>(sdk.state.value)
            }
            val sdk = sdk { json("""{"message":"Not found"}""", 404) }
            assertEquals(KeptErrorKind.NOT_KEPT, assertFailsWith<KeptException> { sdk.connect("example.org") }.kind)
        }

    @Test
    fun aServerThatCannotBeReachedIsANetworkError() =
        runTest {
            val sdk = sdk { throw IllegalStateException("no route") }
            assertEquals(KeptErrorKind.NETWORK, assertFailsWith<KeptException> { sdk.connect("example.org") }.kind)
        }

    @Test
    fun loginStoresTheTokenAndSurvivesARestart() =
        runTest {
            val sdk = signedIn { json("{}") }
            assertEquals("tok", secure.values["session.token"])
            assertEquals(
                """{"username":"alice","password":"pw"}""",
                requests
                    .last()
                    .body
                    .toByteArray()
                    .decodeToString(),
            )
            val state = sdk.state.value
            assertIs<SessionState.SignedIn>(state)
            assertEquals("Alice", state.user.label)
            assertTrue(state.user.isAdmin)
            assertEquals(state.user.id, sdk.userId)

            val restarted = KeptSdk(secure, prefs, engine = MockEngine { respond("") })
            assertEquals(state, restarted.state.value)
        }

    @Test
    fun aSecondFactorIsAskedForBeforeTheSessionExists() =
        runTest {
            val sdk =
                sdk { request ->
                    when (request.url.encodedPath) {
                        "/api/app/v1/server" -> json(SERVER)
                        "/api/app/v1/auth/login" -> json("""{"status":"second_factor","pendingToken":"pend","totp":true}""")
                        else ->
                            if (request.body
                                    .toByteArray()
                                    .decodeToString()
                                    .contains("123456")
                            ) {
                                json("""{"status":"ok","token":"tok2","user":$USER}""")
                            } else {
                                json("""{"message":"That code is not valid."}""", 400)
                            }
                    }
                }
            sdk.connect("kept.example.org")
            assertEquals(LoginStep.CodeRequired(totp = true), sdk.login("alice", "pw"))
            assertIs<SessionState.SignedOut>(sdk.state.value)
            assertNull(secure.values["session.token"])

            val wrong = assertFailsWith<KeptException> { sdk.verifyCode("000000") }
            assertEquals("That code is not valid.", wrong.message)
            assertEquals("alice", sdk.verifyCode("123456").username)
            assertEquals("tok2", secure.values["session.token"])
            assertEquals(
                """{"pendingToken":"pend","code":"123456"}""",
                requests
                    .last()
                    .body
                    .toByteArray()
                    .decodeToString(),
            )
        }

    @Test
    fun aWrongPasswordAndARateLimitCarryTheServersWords() =
        runTest {
            var status = 401
            val sdk =
                sdk { request ->
                    if (request.url.encodedPath.endsWith("/server")) {
                        json(SERVER)
                    } else {
                        json("""{"message":"Nope."}""", status, retryAfter = "30")
                    }
                }
            sdk.connect("kept.example.org")
            val refused = assertFailsWith<KeptException> { sdk.login("alice", "x") }
            assertEquals(KeptErrorKind.UNAUTHORIZED, refused.kind)
            assertEquals("Nope.", refused.message)
            status = 429
            val limited = assertFailsWith<KeptException> { sdk.login("alice", "x") }
            assertEquals(KeptErrorKind.RATE_LIMITED, limited.kind)
            assertEquals(30, limited.retryAfterSeconds)
        }

    @Test
    fun pagesSendTheTokenAndReturnTheDataObject() =
        runTest {
            val sdk = signedIn { json("""{"data":{"month":"2026-03","list":[1]}}""") }
            val page = sdk.page("budgets", mapOf("month" to "2026-03"))
            assertEquals("""{"month":"2026-03","list":[1]}""", page.json)
            assertNull(page.redirect)
            val request = requests.last()
            assertEquals("https://kept.example.org/api/app/v1/pages/budgets?month=2026-03", request.url.toString())
            assertEquals("Bearer tok", request.headers[HttpHeaders.Authorization])
        }

    @Test
    fun aPageThatRedirectsSaysWhere() =
        runTest {
            val sdk = signedIn { json("""{"redirect":"/import/p1/mapping"}""") }
            assertEquals(PageResponse(null, "/import/p1/mapping"), sdk.page("import/p1"))
        }

    @Test
    fun anEndedSessionSignsTheDeviceOut() =
        runTest {
            val sdk = signedIn { json("""{"message":"The session has ended. Sign in again."}""", 401) }
            val error = assertFailsWith<KeptException> { sdk.page("bills") }
            assertEquals(KeptErrorKind.UNAUTHORIZED, error.kind)
            assertEquals(SessionState.SignedOut("https://kept.example.org", expired = true), sdk.state.value)
            assertNull(sdk.userId)
            assertNull(secure.values["session.token"])
        }

    @Test
    fun actionsPostTheFormAsJson() =
        runTest {
            val sdk = signedIn { json("""{"ok":true,"data":{"success":true},"redirect":"/bills/b1"}""") }
            val form =
                FormBody()
                    .set("amount", "12.50")
                    .set("skipped", null)
                    .check("shared", true)
                    .check("archived", false)
                    .add("tag", "a")
                    .add("tag", "b")
                    .file("file", "bill.pdf", "application/pdf", "QUJD")
            val result = sdk.action("bills/new", "create", form, mapOf("from" to "x"))
            assertTrue(result.ok)
            assertEquals("/bills/b1", result.redirect)
            assertEquals("""{"success":true}""", result.json)
            assertEquals(1, sdk.saves)
            val request = requests.last()
            assertEquals("https://kept.example.org/api/app/v1/pages/bills/new?from=x&_action=create", request.url.toString())
            assertEquals(
                """{"amount":"12.50","shared":"on","tag":["a","b"],"file":{"${'$'}file":{"name":"bill.pdf","type":"application/pdf","base64":"QUJD"}}}""",
                request.body.toByteArray().decodeToString(),
            )
        }

    @Test
    fun aRefusedFormIsAResultWithFieldErrors() =
        runTest {
            val sdk =
                signedIn {
                    json(
                        """{"ok":false,"message":"Enter an amount.","data":{"errors":{"amount":["Enter an amount.","x"],"form":["No."]}}}""",
                        400,
                    )
                }
            val result = sdk.action("budgets", "createBudget")
            assertFalse(result.ok)
            assertEquals("Enter an amount.", result.message)
            assertEquals(0, sdk.saves)
            assertEquals(mapOf("amount" to "Enter an amount.", "form" to "No."), result.fieldErrors)
        }

    @Test
    fun anActionThatFailsOutrightThrows() =
        runTest {
            val sdk = signedIn { json("""{"message":"Bill not found."}""", 404) }
            val error = assertFailsWith<KeptException> { sdk.action("bills/x", "delete") }
            assertEquals(KeptErrorKind.NOT_FOUND, error.kind)
            assertEquals("Bill not found.", error.message)
        }

    @Test
    fun downloadsCarryTypeAndName() =
        runTest {
            val sdk =
                signedIn {
                    respond(
                        "%PDF",
                        HttpStatusCode.OK,
                        headersOf(
                            HttpHeaders.ContentType to listOf("application/pdf"),
                            HttpHeaders.ContentDisposition to listOf("inline; filename*=UTF-8''Rechnung%20M%C3%A4rz.pdf"),
                        ),
                    )
                }
            val file = sdk.download("bills/b1/document")
            assertEquals("application/pdf", file.contentType)
            assertEquals("Rechnung März.pdf", file.fileName)
            assertEquals("%PDF", file.bytes.decodeToString())
            assertEquals("report.pdf", fileName("attachment; filename=\"report.pdf\""))
        }

    private fun temporaryDirectory() = Path(SystemTemporaryDirectory, "kept-test-${Random.nextLong().toULong()}").toString()

    private fun filesIn(directory: String): List<Path> =
        if (SystemFileSystem.exists(Path(directory))) SystemFileSystem.list(Path(directory)).toList() else emptyList()

    private fun delete(directory: String) {
        filesIn(directory).forEach { SystemFileSystem.delete(it) }
        SystemFileSystem.delete(Path(directory), mustExist = false)
    }

    private fun contentOf(path: String): ByteArray = SystemFileSystem.source(Path(path)).buffered().use { it.readByteArray() }

    private fun attachment(name: String) =
        headersOf(
            HttpHeaders.ContentType to listOf("application/zip"),
            HttpHeaders.ContentDisposition to listOf("attachment; filename=\"$name\""),
        )

    @Test
    fun aPageAnOlderServerLacksAsksForAnUpdate() =
        runTest {
            val sdk = signedIn { json("""{"message":"Not found"}""", 404) }
            val goals = assertFailsWith<KeptException> { sdk.page("goals") }
            assertEquals(KeptErrorKind.NOT_FOUND, goals.kind)
            assertEquals("Your Kept server does not have this page yet. Update Kept on the server.", goals.message)
            assertEquals("Not found", assertFailsWith<KeptException> { sdk.page("bills/x") }.message)
        }

    @Test
    fun createsAFileFromAForm() =
        runTest {
            var refused = false
            val sdk =
                signedIn {
                    if (refused) return@signedIn json("""{"message":"A bill is already in a file."}""", 409)
                    respond(
                        "<Document/>",
                        HttpStatusCode.OK,
                        headersOf(
                            HttpHeaders.ContentType to listOf("application/xml; charset=utf-8"),
                            HttpHeaders.ContentDisposition to listOf("attachment; filename=\"payments.xml\""),
                        ),
                    )
                }
            val form = FormBody().add("billIds", "b1").add("billIds", "b2").set("when", "due")
            val file = sdk.createFile("bills/pay/file", form)
            assertEquals("payments.xml", file.fileName)
            assertEquals("application/xml", file.contentType)
            assertEquals("<Document/>", file.bytes.decodeToString())
            val request = requests.last()
            assertEquals("/api/app/v1/endpoints/bills/pay/file", request.url.encodedPath)
            assertEquals("""{"billIds":["b1","b2"],"when":"due"}""", request.body.toByteArray().decodeToString())
            refused = true
            val error = assertFailsWith<KeptException> { sdk.createFile("bills/pay/file", form) }
            assertEquals("A bill is already in a file.", error.message)
        }

    @Test
    fun downloadsToANewFile() =
        runTest {
            val content = ByteArray(300_000) { (it % 251).toByte() }
            val sdk = signedIn { respond(content, HttpStatusCode.OK, attachment("kept-year-end-2025.zip")) }
            val directory = temporaryDirectory()
            try {
                val first = sdk.downloadToFile("reports/year-end", mapOf("year" to "2025"), directory)
                assertEquals("https://kept.example.org/api/app/v1/endpoints/reports/year-end?year=2025", requests.last().url.toString())
                assertEquals("Bearer tok", requests.last().headers[HttpHeaders.Authorization])
                assertEquals("application/zip", first.contentType)
                assertEquals("kept-year-end-2025.zip", first.fileName)
                assertEquals(Path(directory, "kept-year-end-2025.zip").toString(), first.path)
                assertTrue(content.contentEquals(contentOf(first.path)))

                val second = sdk.downloadToFile("reports/year-end", directory = directory)
                assertEquals(Path(directory, "kept-year-end-2025-2.zip").toString(), second.path)
                assertEquals(2, filesIn(directory).size)
            } finally {
                delete(directory)
            }
        }

    @Test
    fun aFileNameNeverLeavesTheDirectory() =
        runTest {
            val sdk = signedIn { respond("a,b", HttpStatusCode.OK, attachment("../../outside.csv")) }
            val directory = temporaryDirectory()
            try {
                val file = sdk.downloadToFile("payments/export", directory = directory)
                assertEquals("outside.csv", file.fileName)
                assertEquals(Path(directory, "outside.csv").toString(), file.path)
            } finally {
                delete(directory)
            }
        }

    @Test
    fun onlyABaseNameIsKept() {
        assertEquals("passwd", safeBaseName("../../etc/passwd"))
        assertEquals("b.zip", safeBaseName("a\\..\\b.zip"))
        assertEquals("a.b.csv", safeBaseName("..a....b.csv.."))
        assertEquals("x_y.csv", safeBaseName("x:y\u0000.csv"))
        assertEquals("hidden", safeBaseName(".hidden"))
        assertNull(safeBaseName(".."))
        assertNull(safeBaseName("/"))
        assertNull(safeBaseName("  "))
        assertNull(safeBaseName(null))
        assertEquals("a".repeat(96) + ".zip", safeBaseName("a".repeat(300) + ".zip"))
        assertEquals("x", safeBaseName(fileName("attachment; filename*=UTF-8''..%2F..%2Fx")))
    }

    @Test
    fun aDownloadThatBreaksOffLeavesNothing() =
        runTest {
            val body = ByteChannel()
            val sdk = signedIn { respond(body, HttpStatusCode.OK, attachment("a.zip")) }
            val directory = temporaryDirectory()
            try {
                body.writeFully(ByteArray(1000))
                body.flush()
                body.cancel(kotlinx.io.IOException("dropped"))
                val error = assertFailsWith<KeptException> { sdk.downloadToFile("reports/year-end", directory = directory) }
                assertEquals(KeptErrorKind.NETWORK, error.kind)
                assertEquals(emptyList(), filesIn(directory))
            } finally {
                delete(directory)
            }
        }

    @Test
    fun aDownloadShorterThanAnnouncedLeavesNothing() =
        runTest {
            val sdk = signedIn { respond("abc", HttpStatusCode.OK, headersOf(HttpHeaders.ContentLength, "10")) }
            val directory = temporaryDirectory()
            try {
                val error = assertFailsWith<KeptException> { sdk.downloadToFile("reports/year-end", directory = directory) }
                assertEquals(KeptErrorKind.NETWORK, error.kind)
                assertEquals(emptyList(), filesIn(directory))
            } finally {
                delete(directory)
            }
        }

    @Test
    fun aCancelledDownloadLeavesNothing() =
        runTest {
            val body = ByteChannel()
            val sdk = signedIn { respond(body, HttpStatusCode.OK, attachment("a.zip")) }
            val directory = temporaryDirectory()
            try {
                withContext(Dispatchers.Default) {
                    withTimeout(10_000) {
                        val download = launch { sdk.downloadToFile("reports/year-end", directory = directory) }
                        body.writeFully(ByteArray(1000))
                        body.flush()
                        while (filesIn(directory).isEmpty()) delay(10)
                        download.cancelAndJoin()
                    }
                }
                assertEquals(emptyList(), filesIn(directory))
            } finally {
                delete(directory)
            }
        }

    @Test
    fun aRefusedDownloadWritesNothing() =
        runTest {
            var status = 404
            val sdk = signedIn { json("""{"message":"Not found."}""", status) }
            val directory = temporaryDirectory()
            val missing = assertFailsWith<KeptException> { sdk.downloadToFile("reports/year-end", directory = directory) }
            assertEquals(KeptErrorKind.NOT_FOUND, missing.kind)
            assertEquals("Not found.", missing.message)

            status = 401
            val ended = assertFailsWith<KeptException> { sdk.downloadToFile("reports/year-end", directory = directory) }
            assertEquals(KeptErrorKind.UNAUTHORIZED, ended.kind)
            assertEquals(SessionState.SignedOut("https://kept.example.org", expired = true), sdk.state.value)
            assertFalse(SystemFileSystem.exists(Path(directory)))
        }

    @Test
    fun logoutAndDisconnectForget() =
        runTest {
            val sdk = signedIn { json("""{"ok":true}""") }
            sdk.reminders.settings = ReminderSettings(enabled = true)
            sdk.reminders.markShown(listOf("a"))
            sdk.logout()
            assertEquals("/api/app/v1/auth/logout", requests.last().url.encodedPath)
            assertEquals(SessionState.SignedOut("https://kept.example.org"), sdk.state.value)
            assertNull(secure.values["session.token"])
            sdk.disconnect()
            assertIs<SessionState.NoServer>(sdk.state.value)
            assertTrue(prefs.values.isEmpty())
        }

    @Test
    fun blurAmountsIsSetWithTheWebsAction() =
        runTest {
            var answer = """{"ok":true,"data":{"success":true}}"""
            val sdk = signedIn { json(answer) }
            sdk.setBlurAmounts(true)
            val request = requests.last()
            assertEquals("/api/app/v1/pages/settings/preferences", request.url.encodedPath)
            assertEquals("setBlur", request.url.parameters["_action"])
            assertEquals("""{"blurAmounts":"true"}""", request.body.toByteArray().decodeToString())

            answer = """{"ok":false,"message":"Send true or false.","data":{}}"""
            assertEquals("Send true or false.", assertFailsWith<KeptException> { sdk.setBlurAmounts(false) }.message)
        }

    @Test
    fun keepsWhetherAmountsAreHidden() =
        runTest {
            var blur = true
            val sdk = signedIn { json("""{"ok":true,"user":$USER,"preferences":{"blurAmounts":$blur},"data":{}}""") }
            assertFalse(sdk.hideAmounts)
            sdk.session()
            assertTrue(sdk.hideAmounts)
            blur = false
            sdk.sessionJson()
            assertFalse(sdk.hideAmounts)
            sdk.setBlurAmounts(true)
            assertTrue(sdk.hideAmounts)
            sdk.logout()
            assertFalse(sdk.hideAmounts)
        }
}
