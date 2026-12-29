package ch.orellbuehler.kept.ocr

import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals

class PixelsTest {
    private val picture = Pixels(3, 2, intArrayOf(1, 2, 3, 4, 5, 6))
    private val plain = Scaling(floatArrayOf(0f, 0f, 0f), floatArrayOf(1f, 1f, 1f))

    @Test
    fun aPictureIsTurnedClockwise() {
        assertContentEquals(intArrayOf(4, 1, 5, 2, 6, 3), picture.turned(90).argb)
        assertContentEquals(intArrayOf(6, 5, 4, 3, 2, 1), picture.turned(180).argb)
        assertContentEquals(intArrayOf(3, 6, 2, 5, 1, 4), picture.turned(270).argb)
        assertEquals(2 to 3, picture.turned(90).let { it.width to it.height })
        assertContentEquals(picture.argb, picture.turned(0).argb)
    }

    @Test
    fun theColoursComeAsBlueThenGreenThenRed() {
        val orange = Pixels(1, 1, intArrayOf(0xffff8000.toInt()))
        val planes = orange.planes(1, 1, Grid(0f, 0f, 1f, 0f, 0f, 1f), plain)
        assertContentEquals(floatArrayOf(0f, 128 / 255f, 1f), planes)
    }

    @Test
    fun aSmallerPictureIsTheMeanOfTheLargeOne() {
        val stripes = Pixels(4, 4, IntArray(16) { if (it % 2 == 0) 0xffffffff.toInt() else 0xff000000.toInt() })
        val planes = stripes.planes(2, 2, Grid(0f, 0f, 2f, 0f, 0f, 2f), plain)
        for (value in planes) assertEquals(0.5f, value, 0.001f)
    }
}
