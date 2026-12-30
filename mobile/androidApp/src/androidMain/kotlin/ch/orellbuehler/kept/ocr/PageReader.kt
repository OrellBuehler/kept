package ch.orellbuehler.kept.ocr

import ai.onnxruntime.OnnxTensor
import ai.onnxruntime.OrtEnvironment
import ai.onnxruntime.OrtSession
import android.content.Context
import java.nio.FloatBuffer
import kotlin.math.ceil
import kotlin.math.cos
import kotlin.math.roundToInt
import kotlin.math.sin

/** The two models and the letters the second one knows, see `mobile/scripts/ocr/build.py`. */
class ReaderModels(
    val lines: ByteArray,
    val letters: ByteArray,
    val alphabet: String,
) {
    companion object {
        fun of(context: Context): ReaderModels {
            fun asset(name: String) = context.assets.open("ocr/$name").use { it.readBytes() }
            return ReaderModels(asset("lines.onnx"), asset("letters.onnx"), asset("letters.txt").decodeToString().trim())
        }
    }
}

data class TextLine(
    val text: String,
    val box: TextBox,
)

/** The text of a page once the picture is [turned] clockwise by so many degrees; its boxes are pixels of that picture. */
class PageText(
    val turned: Int,
    val width: Int,
    val height: Int,
    val lines: List<TextLine>,
)

private const val FIND_SIDE = 1280
private const val LETTER_HEIGHT = 48
private const val MIN_LINE_WIDTH = 16
private const val MAX_LINE_WIDTH = 3200
private const val MIN_CONFIDENCE = 0.5f

/** Lines read upright are surer than this; below it the page may be upside down. */
private const val UPRIGHT = 0.9f

private val findScaling = Scaling(floatArrayOf(0.485f, 0.456f, 0.406f), floatArrayOf(0.229f, 0.224f, 0.225f))
private val readScaling = Scaling(floatArrayOf(0.5f, 0.5f, 0.5f), floatArrayOf(0.5f, 0.5f, 0.5f))

/** Reads the printed text of a page on this device: one model finds the lines, the other one reads each. */
class PageReader(
    models: ReaderModels,
) : AutoCloseable {
    private val environment = OrtEnvironment.getEnvironment()
    private val finder = session(models.lines)
    private val reader = session(models.letters)

    // The model's first letter stands for "none", its last one for a space.
    private val alphabet = " " + models.alphabet + " "

    private fun session(model: ByteArray): OrtSession =
        OrtSession.SessionOptions().use { options ->
            options.setIntraOpNumThreads(minOf(4, Runtime.getRuntime().availableProcessors()))
            environment.createSession(model, options)
        }

    fun read(picture: Pixels): PageText {
        var page = picture
        var turned = 0
        var boxes = find(page)

        fun turn(degrees: Int) {
            page = page.turned(degrees)
            turned += degrees
            boxes = find(page)
        }
        val (upright, sideways) = boxes.partition { it.width >= it.height }
        if (sideways.sumOf { it.height.toDouble() } > upright.sumOf { it.width.toDouble() }) turn(90)
        val longest = boxes.sortedByDescending { it.width }.take(3)
        val sure = longest.sumOf { letters(page, it).second.toDouble() }
        if (sure < UPRIGHT * longest.size && longest.sumOf { letters(page, it, upsideDown = true).second.toDouble() } > sure) turn(180)
        val lines =
            boxes.mapNotNull { box ->
                val (text, confidence) = letters(page, box)
                text.trim().takeIf { it.isNotEmpty() && confidence >= MIN_CONFIDENCE }?.let { TextLine(it, box) }
            }
        return PageText(turned, page.width, page.height, lines)
    }

    private fun find(page: Pixels): List<TextBox> {
        val scale = minOf(1f, FIND_SIDE.toFloat() / maxOf(page.width, page.height))
        val width = maxOf(32, (page.width * scale / 32).roundToInt() * 32)
        val height = maxOf(32, (page.height * scale / 32).roundToInt() * 32)
        val stepX = page.width.toFloat() / width
        val stepY = page.height.toFloat() / height
        val input = page.planes(width, height, Grid(0f, 0f, stepX, 0f, 0f, stepY), findScaling)
        val map = run(finder, input, width, height).second
        return textBoxes(map, width, height).map { box ->
            // Pixels of the map start at their centre. Both steps are the same but for the rounding to 32.
            box.copy(
                x = (box.x + 0.5f) * stepX,
                y = (box.y + 0.5f) * stepY,
                width = box.width * stepX,
                height = box.height * stepY,
            )
        }
    }

    /** The text in [box] and how sure the model is of it (0 to 1). */
    private fun letters(
        page: Pixels,
        box: TextBox,
        upsideDown: Boolean = false,
    ): Pair<String, Float> {
        val width = ceil(LETTER_HEIGHT * box.width / box.height).toInt().coerceIn(MIN_LINE_WIDTH, MAX_LINE_WIDTH)
        val turn = if (upsideDown) -1 else 1
        val c = cos(box.angle) * turn
        val s = sin(box.angle) * turn
        val grid =
            Grid(
                x = box.x - c * box.width / 2 + s * box.height / 2,
                y = box.y - s * box.width / 2 - c * box.height / 2,
                rightX = c * box.width / width,
                rightY = s * box.width / width,
                downX = -s * box.height / LETTER_HEIGHT,
                downY = c * box.height / LETTER_HEIGHT,
            )
        val (shape, scores) = run(reader, page.planes(width, LETTER_HEIGHT, grid, readScaling), width, LETTER_HEIGHT)
        val choices = shape[2].toInt()
        val text = StringBuilder()
        var sum = 0f
        var last = 0
        for (step in 0 until shape[1].toInt()) {
            var best = 0
            for (i in 1 until choices) if (scores[step * choices + i] > scores[step * choices + best]) best = i
            if (best != 0 && best != last) {
                text.append(alphabet[best])
                sum += scores[step * choices + best]
            }
            last = best
        }
        return text.toString() to if (text.isEmpty()) 0f else sum / text.length
    }

    private fun run(
        session: OrtSession,
        planes: FloatArray,
        width: Int,
        height: Int,
    ): Pair<LongArray, FloatArray> =
        OnnxTensor.createTensor(environment, FloatBuffer.wrap(planes), longArrayOf(1, 3, height.toLong(), width.toLong())).use { input ->
            session.run(mapOf("x" to input)).use { result ->
                val output = result[0] as OnnxTensor
                val values = output.floatBuffer
                output.info.shape to FloatArray(values.remaining()).also { values.get(it) }
            }
        }

    override fun close() {
        finder.close()
        reader.close()
    }
}
