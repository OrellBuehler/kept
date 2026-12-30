package ch.orellbuehler.kept.ocr

import kotlin.math.atan
import kotlin.test.Test
import kotlin.test.assertEquals

class TextRowsTest {
    /** A page 1000 pixels wide whose lines go down by [slope] pixels for each pixel to the right. */
    private fun page(
        vararg lines: Triple<String, Int, Int>,
        slope: (Int) -> Double = { 0.0 },
    ) = PageText(
        turned = 0,
        width = 1000,
        height = 1400,
        lines =
            lines.map { (text, left, y) ->
                val width = text.length * 10f
                val x = left + width / 2
                TextLine(text, TextBox(x, (y + slope(y) * (x - 500)).toFloat(), width, 20f, atan(slope(y)).toFloat()))
            },
    )

    private fun PageText.text() = rows().joinToString("\n")

    private val bill =
        arrayOf(
            Triple("CHF 120.00", 850, 902),
            Triple("Invoice of the first of December", 100, 100),
            Triple("Total", 100, 900),
            Triple("Thank you for your order", 100, 930),
        )
    private val text = "Invoice of the first of December\nTotal CHF 120.00\nThank you for your order"

    @Test
    fun rowsGoFromTopToBottomAndLeftToRight() {
        assertEquals(text, page(*bill).text())
        assertEquals("", page().text())
    }

    @Test
    fun aLabelFindsItsAmountOnASkewedPage() {
        assertEquals(text, page(*bill) { 0.06 }.text())
        assertEquals(text, page(*bill) { -0.06 }.text())
    }

    @Test
    fun theLinesMayGetSteeperDownThePage() {
        assertEquals(text, page(*bill) { y -> -0.02 + y * 0.00008 }.text())
    }

    @Test
    fun aRowHasOneHeightAndItsPiecesKeepTheirPlace() {
        val row = page(*bill).rows()[1]
        assertEquals(901f, row.y)
        assertEquals(20f, row.height)
        assertEquals(listOf(TextPiece("Total", 100f, 50f), TextPiece("CHF 120.00", 850f, 100f)), row.pieces)
    }
}
