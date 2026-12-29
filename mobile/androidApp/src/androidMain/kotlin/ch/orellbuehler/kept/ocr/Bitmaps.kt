package ch.orellbuehler.kept.ocr

import ai.onnxruntime.OrtException
import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Paint
import android.util.Log

/** Enough for small print on an A4 page, and little enough for the memory of an older phone. */
private const val READ_SIDE = 2400

/** Letters are lower than the box around their line. */
private const val TEXT_SIZE = 0.75f
private const val BASELINE = 0.35f

/** The text in a picture; null when this phone cannot run the models. */
fun readText(
    context: Context,
    bitmap: Bitmap,
): PageText? =
    try {
        PageReader(ReaderModels.of(context)).use { it.read(bitmap.pixels()) }
    } catch (e: OrtException) {
        notRead(e)
    } catch (e: LinkageError) {
        notRead(e)
    }

/** The picture is used without its text then, and the server says that nothing could be read. */
private fun notRead(e: Throwable): PageText? {
    Log.w("PageReader", "could not read the text: ${e.javaClass.simpleName}")
    return null
}

private fun Bitmap.pixels(): Pixels {
    val scale = minOf(1f, READ_SIDE.toFloat() / maxOf(width, height))
    val smallWidth = maxOf(1, (width * scale).toInt())
    val smallHeight = maxOf(1, (height * scale).toInt())
    val small = if (scale < 1f) Bitmap.createScaledBitmap(this, smallWidth, smallHeight, true) else this
    val argb = IntArray(small.width * small.height)
    small.getPixels(argb, 0, small.width, 0, 0, small.width, small.height)
    return Pixels(small.width, small.height, argb).also { if (small !== this) small.recycle() }
}

/**
 * Writes the text where it stands on a page that is [pageWidth] wide. A row has one size and one
 * baseline, so that a PDF reader takes it for one line; a piece is stretched to the width it has.
 * The letters stand exactly where they belong and not on whole pixels, or the reader sees gaps in words.
 */
fun Canvas.drawText(
    text: PageText,
    pageWidth: Int,
) {
    val scale = pageWidth.toFloat() / text.width
    for (row in text.rows()) {
        val paint =
            Paint(Paint.LINEAR_TEXT_FLAG or Paint.SUBPIXEL_TEXT_FLAG).apply {
                hinting = Paint.HINTING_OFF
                textSize = row.height * scale * TEXT_SIZE
            }
        val baseline = row.y * scale + paint.textSize * BASELINE
        row.pieces.forEachIndexed { index, piece ->
            paint.textScaleX = 1f
            val width = paint.measureText(piece.text)
            if (width <= 0f) return@forEachIndexed
            paint.textScaleX = piece.width * scale / width
            drawText(if (index < row.pieces.lastIndex) piece.text + " " else piece.text, piece.left * scale, baseline, paint)
        }
    }
}
