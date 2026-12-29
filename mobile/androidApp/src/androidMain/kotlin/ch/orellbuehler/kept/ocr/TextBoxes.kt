package ch.orellbuehler.kept.ocr

import kotlin.math.PI
import kotlin.math.atan2
import kotlin.math.cos
import kotlin.math.sin

/** A line of text on a page: the centre of its rectangle, its size, and how far it is turned (radians, at most 45 degrees). */
data class TextBox(
    val x: Float,
    val y: Float,
    val width: Float,
    val height: Float,
    val angle: Float = 0f,
)

private const val TEXT = 0.2f
private const val SURE = 0.4f
private const val GROW = 1.4f

/** The model marks the core of a line; smaller spots than this are dirt. */
private const val MIN_SIDE = 3f

/** The lines of text in [map], which says for every pixel how likely it belongs to one (0 to 1). */
fun textBoxes(
    map: FloatArray,
    width: Int,
    height: Int,
): List<TextBox> {
    val seen = BooleanArray(map.size)
    val stack = IntArray(map.size)
    val left = IntArray(height)
    val right = IntArray(height)
    val boxes = mutableListOf<TextBox>()
    for (start in map.indices) {
        if (seen[start] || map[start] <= TEXT) continue
        var waiting = 0
        stack[waiting++] = start
        seen[start] = true
        val top = start / width
        var bottom = top - 1
        var sum = 0.0
        var count = 0
        while (waiting > 0) {
            val index = stack[--waiting]
            val x = index % width
            val y = index / width
            while (bottom < y) {
                bottom++
                left[bottom] = Int.MAX_VALUE
                right[bottom] = -1
            }
            left[y] = minOf(left[y], x)
            right[y] = maxOf(right[y], x)
            sum += map[index]
            count++
            for (ny in maxOf(0, y - 1)..minOf(height - 1, y + 1)) {
                for (nx in maxOf(0, x - 1)..minOf(width - 1, x + 1)) {
                    val next = ny * width + nx
                    if (!seen[next] && map[next] > TEXT) {
                        seen[next] = true
                        stack[waiting++] = next
                    }
                }
            }
        }
        if (sum / count < SURE) continue
        val edge = (top..bottom).flatMap { listOf(left[it] to it, right[it] to it) }
        val core = smallestBox(edge)
        if (minOf(core.width, core.height) < MIN_SIDE) continue
        val margin = GROW * core.width * core.height / (core.width + core.height)
        boxes += core.copy(width = core.width + margin, height = core.height + margin)
    }
    return boxes
}

/** The smallest rectangle around [points]. One of its sides lies on a side of their hull. */
fun smallestBox(points: List<Pair<Int, Int>>): TextBox {
    val hull = hull(points)
    var best: TextBox? = null
    for (i in hull.indices) {
        val (ax, ay) = hull[i]
        val (bx, by) = hull[(i + 1) % hull.size]
        var angle = atan2((by - ay).toDouble(), (bx - ax).toDouble())
        while (angle > PI / 4) angle -= PI / 2
        while (angle <= -PI / 4) angle += PI / 2
        val c = cos(angle)
        val s = sin(angle)
        val along = hull.map { (x, y) -> x * c + y * s }
        val down = hull.map { (x, y) -> y * c - x * s }
        val width = along.max() - along.min()
        val height = down.max() - down.min()
        if (best != null && width * height >= best.width * best.height) continue
        val u = (along.max() + along.min()) / 2
        val v = (down.max() + down.min()) / 2
        best = TextBox((u * c - v * s).toFloat(), (u * s + v * c).toFloat(), width.toFloat(), height.toFloat(), angle.toFloat())
    }
    return checkNotNull(best)
}

private fun hull(points: List<Pair<Int, Int>>): List<Pair<Int, Int>> {
    val sorted = points.distinct().sortedWith(compareBy({ it.first }, { it.second }))
    if (sorted.size < 3) return sorted

    fun half(points: List<Pair<Int, Int>>): List<Pair<Int, Int>> {
        val half = mutableListOf<Pair<Int, Int>>()
        for (p in points) {
            while (half.size >= 2 && !turnsLeft(half[half.size - 2], half.last(), p)) half.removeAt(half.lastIndex)
            half += p
        }
        return half.dropLast(1)
    }
    return half(sorted) + half(sorted.reversed())
}

private fun turnsLeft(
    a: Pair<Int, Int>,
    b: Pair<Int, Int>,
    c: Pair<Int, Int>,
): Boolean = (b.first - a.first) * (c.second - a.second) - (b.second - a.second) * (c.first - a.first) > 0
