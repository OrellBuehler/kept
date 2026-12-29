package ch.orellbuehler.kept.ocr

import kotlin.math.abs
import kotlin.math.cos
import kotlin.math.sin
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

private const val WIDTH = 200
private const val HEIGHT = 120

class TextBoxesTest {
    /** A map with a line of text around ([x], [y]), as sure as [score]. */
    private fun FloatArray.line(
        x: Int,
        y: Int,
        width: Int,
        height: Int,
        degrees: Int = 0,
        score: Float = 0.9f,
    ) = apply {
        val angle = Math.toRadians(degrees.toDouble())
        for (row in 0 until HEIGHT) {
            for (column in 0 until WIDTH) {
                val u = (column - x) * cos(angle) + (row - y) * sin(angle)
                val v = (row - y) * cos(angle) - (column - x) * sin(angle)
                if (abs(u) <= width / 2.0 && abs(v) <= height / 2.0) this[row * WIDTH + column] = score
            }
        }
    }

    private fun map() = FloatArray(WIDTH * HEIGHT)

    @Test
    fun aLineGetsAMarginAsTheModelMarksOnlyItsCore() {
        val box = textBoxes(map().line(100, 40, 80, 10), WIDTH, HEIGHT).single()
        assertEquals(100f, box.x)
        assertEquals(40f, box.y)
        assertEquals(80 + 1.4f * 800 / 90, box.width, 0.01f)
        assertEquals(10 + 1.4f * 800 / 90, box.height, 0.01f)
        assertEquals(0f, box.angle)
    }

    @Test
    fun aTurnedLineKeepsItsAngle() {
        for (degrees in listOf(-20, -4, 4, 20)) {
            val box = textBoxes(map().line(100, 60, 120, 10, degrees), WIDTH, HEIGHT).single()
            assertEquals(degrees.toDouble(), Math.toDegrees(box.angle.toDouble()), 1.5)
            assertTrue(box.width > 5 * box.height, "$box")
        }
        val upright = textBoxes(map().line(100, 60, 90, 10, 90), WIDTH, HEIGHT).single()
        assertTrue(upright.height > 3 * upright.width, "$upright")
        assertEquals(0f, upright.angle)
    }

    @Test
    fun dirtAndGuessesAreLeftOut() {
        val map =
            map()
                .line(40, 20, 60, 8)
                .line(150, 20, 2, 2)
                .line(40, 60, 60, 8, score = 0.3f)
                .line(40, 100, 60, 8, score = 0.1f)
        assertEquals(listOf(20f), textBoxes(map, WIDTH, HEIGHT).map { it.y })
    }
}
