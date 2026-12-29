package ch.orellbuehler.kept.ocr

import ch.orellbuehler.kept.fixture
import kotlin.test.Test
import kotlin.test.assertContains
import kotlin.test.assertEquals

class PageReaderTest {
    private val photo = picture(fixture("bills/photo.jpg"))

    /** Rows that have to be right; small print may come out with a wrong letter. */
    private val wanted = fixture("bills/photo.txt").readLines()

    @Test
    fun aPhotoOfABillIsReadHoweverItLies() {
        PageReader(readerModels()).use { reader ->
            for (lies in listOf(0, 90, 180, 270)) {
                val page = reader.read(photo.turned(lies))
                assertEquals((360 - lies) % 360, page.turned, "lies at $lies degrees")
                assertEquals(photo.width to photo.height, page.width to page.height)
                val rows = page.rows().map { it.toString() }
                for (row in wanted) assertContains(rows, row, "lies at $lies degrees")
            }
        }
    }

    @Test
    fun anEmptyPageHasNoText() {
        val empty = Pixels(600, 800, IntArray(600 * 800) { 0xfff8f6f0.toInt() })
        val page = PageReader(readerModels()).use { it.read(empty) }
        assertEquals(0, page.turned)
        assertEquals(emptyList(), page.lines)
        assertEquals(emptyList(), page.rows())
    }
}
