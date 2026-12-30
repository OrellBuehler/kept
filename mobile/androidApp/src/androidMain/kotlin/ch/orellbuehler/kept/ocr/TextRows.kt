package ch.orellbuehler.kept.ocr

import kotlin.math.abs
import kotlin.math.tan

/** Pieces of text that stand next to each other, left to right: a label and its amount are in one row. */
data class TextRow(
    val y: Float,
    val height: Float,
    val pieces: List<TextPiece>,
) {
    override fun toString(): String = pieces.joinToString(" ") { it.text }
}

data class TextPiece(
    val text: String,
    val left: Float,
    val width: Float,
)

/** The text as rows from top to bottom. A photo is never quite straight: what counts is where a line crosses the middle of the page. */
fun PageText.rows(): List<TextRow> {
    val slope = slope(lines.map { it.box }, height)

    fun middle(box: TextBox) = box.y - slope(box.y) * (box.x - width / 2f)
    val rows = mutableListOf<MutableList<TextLine>>()
    for (line in lines.sortedBy { middle(it.box) }) {
        val first = rows.lastOrNull()?.first()?.box
        if (first != null && abs(middle(first) - middle(line.box)) < minOf(first.height, line.box.height) / 2) {
            rows.last() += line
        } else {
            rows += mutableListOf(line)
        }
    }
    return rows.map { row ->
        TextRow(
            y = row.map { middle(it.box) }.average().toFloat(),
            height = row.map { it.box.height }.average().toFloat(),
            pieces = row.map { TextPiece(it.text, it.box.x - it.box.width / 2, it.box.width) }.sortedBy { it.left },
        )
    }
}

/** How steep the lines are at a height of the page: they get steeper towards an edge when the camera was not straight above. */
private fun slope(
    boxes: List<TextBox>,
    height: Int,
): (Float) -> Float {
    val long = boxes.filter { it.width > 4 * it.height }
    val total = long.sumOf { weight(it) }
    if (total == 0.0) return { 0f }
    val meanY = long.sumOf { weight(it) * it.y } / total
    val mean = long.sumOf { weight(it) * tan(it.angle) } / total
    val spread = long.sumOf { weight(it) * (it.y - meanY) * (it.y - meanY) }
    // Lines close to each other say little about the rest of the page: the second part keeps the change small then.
    val change = long.sumOf { weight(it) * (it.y - meanY) * (tan(it.angle) - mean) } / (spread + total * height * height / 100)
    return { y -> (mean + change * (y - meanY)).toFloat() }
}

/** The angle of a long line is the most exact. */
private fun weight(box: TextBox): Double = box.width.toDouble() * box.width
