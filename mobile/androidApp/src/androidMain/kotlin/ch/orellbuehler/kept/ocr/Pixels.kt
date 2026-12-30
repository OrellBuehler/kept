package ch.orellbuehler.kept.ocr

import kotlin.math.ceil
import kotlin.math.hypot

/** A picture as packed ARGB pixels, row by row. */
class Pixels(
    val width: Int,
    val height: Int,
    val argb: IntArray,
) {
    /** This picture turned clockwise by 90, 180 or 270 degrees. */
    fun turned(degrees: Int): Pixels {
        val sideways = degrees % 180 != 0
        val newWidth = if (sideways) height else width
        val newHeight = if (sideways) width else height
        val turned = IntArray(argb.size)
        for (y in 0 until height) {
            for (x in 0 until width) {
                val index =
                    when (degrees) {
                        90 -> x * newWidth + (height - 1 - y)
                        180 -> (height - 1 - y) * newWidth + (width - 1 - x)
                        270 -> (width - 1 - x) * newWidth + y
                        else -> y * newWidth + x
                    }
                turned[index] = argb[y * width + x]
            }
        }
        return Pixels(newWidth, newHeight, turned)
    }
}

/** Where a picture is read: from a corner ([x], [y]) by one step per pixel to the right and one per pixel down. */
class Grid(
    val x: Float,
    val y: Float,
    val rightX: Float,
    val rightY: Float,
    val downX: Float,
    val downY: Float,
)

/** What a model expects of a colour: (value - mean) / deviation, for blue, green and red from 0 to 1. */
class Scaling(
    val mean: FloatArray,
    val deviation: FloatArray,
)

/**
 * The part of the picture under [grid] as [width] x [height] pixels: all blue values, then all green, then all red.
 * A pixel is the mean of what it covers, so that small print survives being scaled down.
 */
fun Pixels.planes(
    width: Int,
    height: Int,
    grid: Grid,
    scaling: Scaling,
): FloatArray {
    val across = maxOf(1, ceil(hypot(grid.rightX, grid.rightY) - 0.01f).toInt())
    val along = maxOf(1, ceil(hypot(grid.downX, grid.downY) - 0.01f).toInt())
    val samples = across * along
    val size = width * height
    val planes = FloatArray(3 * size)
    for (row in 0 until height) {
        for (column in 0 until width) {
            var blue = 0f
            var green = 0f
            var red = 0f
            for (i in 0 until samples) {
                val u = column + (i % across + 0.5f) / across
                val v = row + (i / across + 0.5f) / along
                val x = (grid.x + u * grid.rightX + v * grid.downX - 0.5f).coerceIn(0f, this.width - 1f)
                val y = (grid.y + u * grid.rightY + v * grid.downY - 0.5f).coerceIn(0f, this.height - 1f)
                val left = x.toInt()
                val top = y.toInt()
                val right = minOf(left + 1, this.width - 1)
                val bottom = minOf(top + 1, this.height - 1)
                val fx = x - left
                val fy = y - top
                val a = argb[top * this.width + left]
                val b = argb[top * this.width + right]
                val c = argb[bottom * this.width + left]
                val d = argb[bottom * this.width + right]
                val wa = (1 - fx) * (1 - fy)
                val wb = fx * (1 - fy)
                val wc = (1 - fx) * fy
                val wd = fx * fy
                blue += (a and 255) * wa + (b and 255) * wb + (c and 255) * wc + (d and 255) * wd
                green += (a shr 8 and 255) * wa + (b shr 8 and 255) * wb + (c shr 8 and 255) * wc + (d shr 8 and 255) * wd
                red += (a shr 16 and 255) * wa + (b shr 16 and 255) * wb + (c shr 16 and 255) * wc + (d shr 16 and 255) * wd
            }
            val index = row * width + column
            val most = 255f * samples
            planes[index] = (blue / most - scaling.mean[0]) / scaling.deviation[0]
            planes[size + index] = (green / most - scaling.mean[1]) / scaling.deviation[1]
            planes[2 * size + index] = (red / most - scaling.mean[2]) / scaling.deviation[2]
        }
    }
    return planes
}
