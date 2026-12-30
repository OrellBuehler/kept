package ch.orellbuehler.kept.ui.bills

import ch.orellbuehler.kept.fixture
import ch.orellbuehler.kept.model.BillCodeResult
import ch.orellbuehler.kept.model.decodePage
import com.google.zxing.BarcodeFormat
import com.google.zxing.EncodeHintType
import com.google.zxing.common.BitMatrix
import com.google.zxing.qrcode.QRCodeWriter
import com.google.zxing.qrcode.decoder.ErrorCorrectionLevel
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlin.math.cos
import kotlin.math.sin
import kotlin.random.Random
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

private val PAYLOAD = fixture("bills/qr-code.txt").readText().trim()

class BillCodeTest {
    @Test
    fun onlyATextThatStartsWithSpcIsAQrBill() {
        assertTrue(isSwissQrBill("SPC\r\n0200\r\n1"))
        assertTrue(isSwissQrBill("\n SPC\n0200\n1"))
        assertFalse(isSwissQrBill("https://example.org"))
        assertFalse(isSwissQrBill(""))
    }

    @Test
    fun theWholeTextIsSent() {
        val body = Json.parseToJsonElement(readCodeBody(PAYLOAD)).jsonObject
        assertEquals(setOf("text"), body.keys)
        assertEquals(PAYLOAD, body.getValue("text").jsonPrimitive.content)
    }

    @Test
    fun theAnswerOfTheServerDecodes() {
        val result =
            decodePage<BillCodeResult>(
                """{"draft":{"kind":"invoice","creditorName":"Example Energy Ltd","amount":"","currency":"CHF"},
                   "extraction":{"source":"qr","warnings":[]}}""",
            )
        assertEquals("Example Energy Ltd", result.draft.creditorName)
        assertEquals("qr", result.extraction?.source)
    }

    @Test
    fun aCodeIsReadStraightAndTurnedAndInBadLight() {
        val finder = QrCodeFinder()
        for (degrees in listOf(0, 7, 45, 90, 180)) {
            assertEquals(PAYLOAD, finder.find(frame { code(PAYLOAD, degrees = degrees) }), "turned by $degrees degrees")
        }
        assertEquals(PAYLOAD, finder.find(frame(paper = 120, ink = 60, noise = 12) { code(PAYLOAD) }), "in bad light")
        assertEquals(PAYLOAD, finder.find(frame(noise = 8, shadow = true) { code(PAYLOAD) }), "half in the shadow")
    }

    @Test
    fun theSwissCrossInTheMiddleDoesNotGetInTheWay() {
        assertEquals(PAYLOAD, QrCodeFinder().find(frame { code(PAYLOAD, cross = true) }))
    }

    @Test
    fun theBillWinsOverAnotherCodeOnThePage() {
        val both =
            frame {
                code("https://example.org/pay", x = 420, size = 300)
                code(PAYLOAD, x = 1300)
            }
        assertEquals(PAYLOAD, QrCodeFinder().find(both))
    }

    @Test
    fun anotherCodeAloneIsReportedAndAnEmptyPageIsNot() {
        val finder = QrCodeFinder()
        assertEquals("https://example.org/pay", finder.find(frame { code("https://example.org/pay") }))
        assertNull(finder.find(frame {}))
        assertNull(finder.find(frame(noise = 120) {}))
    }
}

private const val WIDTH = 1920
private const val HEIGHT = 1080

/** A picture as a camera gives it, with padded rows. */
private fun frame(
    paper: Int = 230,
    ink: Int = 25,
    noise: Int = 0,
    shadow: Boolean = false,
    draw: Page.() -> Unit,
): GreyFrame {
    val stride = WIDTH + 64
    val page = Page().apply(draw)
    val random = Random(7)
    val luminance = ByteArray(stride * HEIGHT)
    for (y in 0 until HEIGHT) {
        for (x in 0 until WIDTH) {
            val light = if (shadow && x > WIDTH / 2) 0.35 else 1.0
            val value = ((if (page.dark[y * WIDTH + x]) ink else paper) * light).toInt() + random.nextInt(-noise, noise + 1)
            luminance[y * stride + x] = value.coerceIn(0, 255).toByte()
        }
    }
    return GreyFrame(luminance, stride, WIDTH, HEIGHT)
}

private class Page {
    val dark = BooleanArray(WIDTH * HEIGHT)

    /** Draws the code of [text] around ([x], [y]), [size] pixels wide. */
    fun code(
        text: String,
        x: Int = WIDTH / 2,
        y: Int = HEIGHT / 2,
        size: Int = 640,
        degrees: Int = 0,
        cross: Boolean = false,
    ) {
        val hints =
            mapOf(
                EncodeHintType.CHARACTER_SET to "UTF-8",
                EncodeHintType.ERROR_CORRECTION to ErrorCorrectionLevel.M,
                EncodeHintType.MARGIN to 0,
            )
        val matrix = QRCodeWriter().encode(text, BarcodeFormat.QR_CODE, 0, 0, hints)
        val angle = Math.toRadians(degrees.toDouble())
        for (row in 0 until HEIGHT) {
            for (column in 0 until WIDTH) {
                val dx = (column - x).toDouble()
                val dy = (row - y).toDouble()
                val u = (dx * cos(angle) + dy * sin(angle)) / size + 0.5
                val v = (-dx * sin(angle) + dy * cos(angle)) / size + 0.5
                if (u in 0.0..<1.0 && v in 0.0..<1.0 && matrix.dark(u, v, cross)) dark[row * WIDTH + column] = true
            }
        }
    }

    /** The cross covers 7 of the code's 46 mm. */
    private fun BitMatrix.dark(
        u: Double,
        v: Double,
        cross: Boolean,
    ): Boolean {
        val inCross = cross && u in 0.424..0.576 && v in 0.424..0.576
        return if (inCross) true else get((u * width).toInt(), (v * height).toInt())
    }
}
