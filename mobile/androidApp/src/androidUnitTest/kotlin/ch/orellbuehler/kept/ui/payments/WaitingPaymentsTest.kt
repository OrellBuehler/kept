package ch.orellbuehler.kept.ui.payments

import ch.orellbuehler.kept.FormBody
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.MapStore
import ch.orellbuehler.kept.SecretFiles
import ch.orellbuehler.kept.model.AccountsAccount
import ch.orellbuehler.kept.ui.accounts.AccountViewModel
import ch.orellbuehler.kept.ui.accounts.TxDraft
import ch.orellbuehler.kept.ui.common.Load
import ch.orellbuehler.kept.ui.common.UiEvent
import io.ktor.client.engine.mock.MockEngine
import io.ktor.client.engine.mock.respond
import io.ktor.http.HttpHeaders
import io.ktor.http.HttpMethod
import io.ktor.http.headersOf
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import java.io.IOException
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicInteger
import kotlin.test.AfterTest
import kotlin.test.BeforeTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue
import kotlin.test.fail

private class KeptFiles : SecretFiles {
    private val texts = ConcurrentHashMap<String, String>()

    override fun read(name: String): String? = texts[name]

    override fun write(
        name: String,
        text: String,
    ): Boolean {
        texts[name] = text
        return true
    }

    override fun remove(name: String) {
        texts.remove(name)
    }

    override fun clear() = texts.clear()
}

class WaitingPaymentsTest {
    private val dispatcher = StandardTestDispatcher()
    private val collectors = CoroutineScope(Dispatchers.Unconfined)

    @Volatile private var online = false
    private val loads = AtomicInteger()
    private val posts = AtomicInteger()

    private val engine =
        MockEngine { request ->
            if (!online) throw IOException("no route")
            val body =
                if (request.method == HttpMethod.Get) {
                    loads.incrementAndGet()
                    """{"data":{"account":{"id":"a1","name":"Checking","currency":"CHF"}}}"""
                } else {
                    posts.incrementAndGet()
                    """{"ok":true,"data":{}}"""
                }
            respond(body, headers = headersOf(HttpHeaders.ContentType, "application/json"))
        }

    private val sdk =
        KeptSdk(
            secure = MapStore("session.token" to "token"),
            prefs =
                MapStore(
                    "server.url" to "https://kept.example.org",
                    "session.user" to """{"id":"u1","username":"alice","displayName":null,"role":"user"}""",
                ),
            waiting = KeptFiles(),
            engine = engine,
            probeAfterMillis = 600_000,
        )

    @BeforeTest
    fun setMain() {
        Dispatchers.setMain(dispatcher)
    }

    @AfterTest
    fun resetMain() {
        collectors.cancel()
        Dispatchers.resetMain()
    }

    private fun until(condition: () -> Boolean) {
        repeat(1_000) {
            dispatcher.scheduler.runCurrent()
            if (condition()) return
            Thread.sleep(5)
        }
        fail("timed out")
    }

    @Test
    fun `what waits is sent once the list comes from the server, and the list loads again`() {
        val form = FormBody().set("bookingDate", "2026-01-05").set("amount", "-12.50")
        assertTrue(runBlocking { sdk.paymentQueue.add("a1", "Checking", "CHF", form) }.waiting)
        val vm = PaymentsViewModel(sdk)
        until { vm.state.value is Load.Failed }

        online = true
        vm.refresh()

        until { posts.get() == 1 && loads.get() == 2 }
        until { (vm.state.value as? Load.Ready)?.refreshing == false }
        assertEquals(1, posts.get())
        assertFalse(sdk.paymentQueue.state.value.unsent)
    }

    @Test
    fun `a payment that has to wait is confirmed as such and loads nothing`() {
        online = true
        val vm = AccountViewModel(sdk, "a1")
        val events = mutableListOf<UiEvent>()
        collectors.launch { vm.events.collect { events += it } }
        until { vm.state.value is Load.Ready }

        online = false
        vm.addTransaction(AccountsAccount("a1", name = "Checking", currency = "CHF"), TxDraft("2026-01-05", amount = "12.50"), "kept")

        until { events.size == 2 && !vm.busy.value }
        assertEquals(listOf(UiEvent.Saved, UiEvent.Message("kept")), events)
        assertFalse((vm.state.value as Load.Ready).refreshing)
        assertEquals(
            -1250L,
            sdk.paymentQueue.state.value.payments
                .single()
                .minor,
        )
    }
}
