package ch.orellbuehler.kept.ui.common

import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.MapStore
import ch.orellbuehler.kept.SecretFiles
import ch.orellbuehler.kept.model.load
import io.ktor.client.engine.mock.MockEngine
import io.ktor.client.engine.mock.respond
import io.ktor.http.HttpHeaders
import io.ktor.http.HttpStatusCode
import io.ktor.http.headersOf
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonPrimitive
import java.io.IOException
import kotlin.test.AfterTest
import kotlin.test.BeforeTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlin.test.fail

private sealed interface Answer {
    data class Page(
        val value: String,
    ) : Answer

    data object NoServer : Answer

    data object Gone : Answer
}

private class MapFiles : SecretFiles {
    private val texts = mutableMapOf<String, String>()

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

private class TestViewModel(
    sdk: KeptSdk,
    val filter: MutableStateFlow<String> = MutableStateFlow("a"),
) : PageViewModel<JsonObject>(sdk, { it.load("bills", mapOf("q" to filter.value)) })

class PageViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private val collectors = CoroutineScope(Dispatchers.Unconfined)

    /** What the server says next; a request waits until it is completed. */
    private var answer = CompletableDeferred<Answer>()

    private val engine =
        MockEngine {
            when (val next = answer.await()) {
                is Answer.Page -> respond("""{"data":{"value":"${next.value}"}}""", HttpStatusCode.OK, json)
                Answer.Gone -> respond("""{"message":"Gone."}""", HttpStatusCode.NotFound, json)
                Answer.NoServer -> throw IOException("no route")
            }
        }

    private val sdk =
        KeptSdk(
            secure = MapStore("session.token" to "token"),
            prefs = MapStore("server.url" to "https://kept.example.org"),
            files = MapFiles(),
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

    private fun server(next: Answer) {
        answer = CompletableDeferred(next)
    }

    private fun serverWaits() {
        answer = CompletableDeferred()
    }

    /** Requests and file reads run on real threads: waits for them without moving the virtual clock. */
    private fun until(condition: () -> Boolean) {
        repeat(1_000) {
            dispatcher.scheduler.runCurrent()
            if (condition()) return
            Thread.sleep(5)
        }
        fail("timed out")
    }

    private fun settle() {
        repeat(20) {
            dispatcher.scheduler.runCurrent()
            Thread.sleep(5)
        }
    }

    private fun pass(millis: Long) {
        dispatcher.scheduler.advanceTimeBy(millis)
        dispatcher.scheduler.runCurrent()
    }

    private val TestViewModel.ready get() = state.value as? Load.Ready<JsonObject>

    private val Load.Ready<JsonObject>.text get() = value.getValue("value").jsonPrimitive.content

    private fun TestViewModel.shows(value: String): Boolean = ready?.let { !it.refreshing && it.text == value } == true

    private fun TestViewModel.messages(): List<UiEvent> {
        val seen = mutableListOf<UiEvent>()
        collectors.launch { events.collect { seen.add(it) } }
        return seen
    }

    /** Loads each value once, so that the device has a copy of it. */
    private fun keepCopy(
        value: String = "old",
        filter: String = "a",
    ) {
        server(Answer.Page(value))
        val vm = TestViewModel(sdk, MutableStateFlow(filter))
        until { vm.shows(value) }
    }

    @Test
    fun `a fast answer never shows the copy`() {
        keepCopy()
        server(Answer.Page("new"))
        val vm = TestViewModel(sdk)
        val states = mutableListOf<Load<JsonObject>>()
        collectors.launch { vm.state.collect { states.add(it) } }

        until { vm.shows("new") }
        pass(5_000)
        settle()

        assertTrue(states.filterIsInstance<Load.Ready<JsonObject>>().all { it.asOf == null })
        assertTrue(vm.shows("new"))
    }

    @Test
    fun `a slow answer shows the copy after a second, then replaces it`() {
        keepCopy()
        serverWaits()
        val vm = TestViewModel(sdk)

        pass(999)
        settle()
        assertEquals(Load.Loading, vm.state.value)
        pass(1)
        until { vm.ready != null }
        val copy = assertNotNull(vm.ready)
        assertEquals("old", copy.text)
        assertTrue(copy.refreshing)
        assertNotNull(copy.asOf)

        answer.complete(Answer.Page("new"))
        until { vm.shows("new") }
        assertNull(vm.ready?.asOf)
    }

    @Test
    fun `a server known to be out of reach shows the copy at once and without a message`() {
        keepCopy()
        server(Answer.NoServer)
        val first = TestViewModel(sdk)
        until { first.shows("old") }
        assertFalse(sdk.reachable)

        serverWaits()
        val vm = TestViewModel(sdk)
        val messages = vm.messages()
        until { vm.ready != null }
        assertEquals(true, vm.ready?.refreshing)

        answer.complete(Answer.NoServer)
        until { vm.shows("old") }
        settle()
        assertNotNull(vm.ready?.asOf)
        assertEquals(emptyList(), messages)
    }

    @Test
    fun `out of reach without a copy fails as offline`() {
        server(Answer.NoServer)
        val vm = TestViewModel(sdk)

        until { vm.state.value is Load.Failed }

        assertTrue((vm.state.value as Load.Failed).offline)
    }

    @Test
    fun `a refresh that finds no server falls back to the copy of that request`() {
        keepCopy("first", "a")
        server(Answer.Page("second"))
        val vm = TestViewModel(sdk, MutableStateFlow("b"))
        until { vm.shows("second") }
        val messages = vm.messages()

        server(Answer.NoServer)
        vm.filter.value = "a"
        vm.refresh()
        until { vm.shows("first") }
        settle()

        assertNotNull(vm.ready?.asOf)
        assertEquals(emptyList(), messages)
    }

    @Test
    fun `without a copy of the request the screen stays and says why`() {
        server(Answer.Page("live"))
        val vm = TestViewModel(sdk)
        until { vm.shows("live") }
        val messages = vm.messages()

        server(Answer.NoServer)
        vm.filter.value = "b"
        vm.refresh()
        until { messages.isNotEmpty() }

        assertTrue(vm.shows("live"))
        assertNull(vm.ready?.asOf)
    }

    @Test
    fun `a page that is gone does not stay on screen as a copy`() {
        keepCopy()
        serverWaits()
        val vm = TestViewModel(sdk)
        pass(1_000)
        until { vm.ready?.asOf != null }

        answer.complete(Answer.Gone)
        until { vm.state.value is Load.Failed }

        assertFalse((vm.state.value as Load.Failed).offline)
    }

    private companion object {
        val json = headersOf(HttpHeaders.ContentType, "application/json")
    }
}
