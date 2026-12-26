package ch.orellbuehler.kept.ui.common

import ch.orellbuehler.kept.KeptErrorKind
import ch.orellbuehler.kept.KeptException
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.model.PagedPage
import io.mockk.every
import io.mockk.mockk
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import kotlin.test.AfterTest
import kotlin.test.BeforeTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertIs

private data class Rows(
    val rows: List<String>,
    override val part: Int,
    override val partCount: Int = 3,
) : PagedPage<Rows> {
    override fun append(next: Rows) = Rows(rows + next.rows, next.part, next.partCount)
}

private class RowsViewModel(
    fetchPart: suspend (Int) -> Rows,
) : PageViewModel<Rows>(
        mockk<KeptSdk>(relaxed = true) { every { reachable } returns true },
        { Rows(listOf("1"), 1) },
        fetchPart = { _, part -> fetchPart(part) },
    ) {
    fun startOver() = restart()

    val shown: List<String> get() = assertIs<Load.Ready<Rows>>(state.value).value.rows
}

@OptIn(ExperimentalCoroutinesApi::class)
class LoadMoreTest {
    @BeforeTest
    fun setUp() = Dispatchers.setMain(UnconfinedTestDispatcher())

    @AfterTest
    fun tearDown() = Dispatchers.resetMain()

    @Test
    fun partsAreAddedUntilTheLastOne() {
        val vm = RowsViewModel { Rows(listOf("$it"), it) }
        assertEquals(listOf("1"), vm.shown)
        repeat(5) { vm.loadMore() }
        assertEquals(listOf("1", "2", "3"), vm.shown)
        assertEquals(More.Idle, vm.more.value)
    }

    @Test
    fun aRefreshKeepsThePartsAndANewQueryStartsOver() {
        val vm = RowsViewModel { Rows(listOf("$it"), it) }
        vm.loadMore()
        vm.refresh()
        assertEquals(listOf("1", "2"), vm.shown)
        vm.startOver()
        assertEquals(listOf("1"), vm.shown)
    }

    @Test
    fun aFailedPartKeepsTheRowsAndCanBeTriedAgain() {
        var offline = true
        val vm =
            RowsViewModel {
                if (offline) throw KeptException(KeptErrorKind.NETWORK, "No connection")
                Rows(listOf("$it"), it)
            }
        vm.loadMore()
        assertEquals(More.Failed("No connection"), vm.more.value)
        assertEquals(listOf("1"), vm.shown)
        offline = false
        vm.loadMore()
        assertEquals(listOf("1", "2"), vm.shown)
    }

    @Test
    fun aPartThatArrivesAfterANewQueryIsDropped() {
        val late = CompletableDeferred<Unit>()
        val vm =
            RowsViewModel {
                late.await()
                Rows(listOf("late"), it)
            }
        vm.loadMore()
        assertEquals(More.Loading, vm.more.value)
        vm.startOver()
        late.complete(Unit)
        assertEquals(listOf("1"), vm.shown)
        assertEquals(More.Idle, vm.more.value)
    }
}
