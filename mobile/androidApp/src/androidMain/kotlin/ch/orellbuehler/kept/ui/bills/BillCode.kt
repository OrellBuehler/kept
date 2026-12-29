package ch.orellbuehler.kept.ui.bills

import com.google.zxing.BarcodeFormat
import com.google.zxing.BinaryBitmap
import com.google.zxing.DecodeHintType
import com.google.zxing.PlanarYUVLuminanceSource
import com.google.zxing.ReaderException
import com.google.zxing.common.GlobalHistogramBinarizer
import com.google.zxing.common.HybridBinarizer
import com.google.zxing.multi.qrcode.QRCodeMultiReader
import com.google.zxing.qrcode.QRCodeReader
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/** The code of a Swiss QR-bill starts with "SPC". */
fun isSwissQrBill(payload: String): Boolean = payload.trim().startsWith("SPC")

/** The body of `endpoints/bills/read-code`. */
fun readCodeBody(payload: String): String = buildJsonObject { put("text", payload) }.toString()

/** A grey picture of the camera, row by row; a row may be padded up to [rowStride]. */
class GreyFrame(
    val luminance: ByteArray,
    val rowStride: Int,
    val width: Int,
    val height: Int,
)

/** Finds QR codes in pictures of the camera. Not for several threads at once. */
class QrCodeFinder {
    private val hints =
        mapOf(
            DecodeHintType.POSSIBLE_FORMATS to listOf(BarcodeFormat.QR_CODE),
            DecodeHintType.CHARACTER_SET to "UTF-8",
            DecodeHintType.TRY_HARDER to true,
        )
    private val single = QRCodeReader()
    private val several = QRCodeMultiReader()

    /** The code of a Swiss QR-bill if the picture has one, otherwise any other code, otherwise null. */
    fun find(frame: GreyFrame): String? {
        val source =
            PlanarYUVLuminanceSource(frame.luminance, frame.rowStride, frame.height, 0, 0, frame.width, frame.height, false)
        val bitmap = BinaryBitmap(HybridBinarizer(source))
        // The first way copes with shadows, the second one with little contrast.
        val first =
            attempt { single.decode(bitmap, hints).text }
                ?: attempt { single.decode(BinaryBitmap(GlobalHistogramBinarizer(source)), hints).text }
        if (first != null && isSwissQrBill(first)) return first
        // A page can have a second code next to the one of the payment part.
        val all = attempt { several.decodeMultiple(bitmap, hints).map { it.text } }.orEmpty()
        return all.firstOrNull(::isSwissQrBill) ?: first ?: all.firstOrNull()
    }

    /** ZXing throws when a picture has no code, or one it cannot read: the next picture may be better. */
    private fun <T> attempt(read: () -> T): T? =
        try {
            read()
        } catch (e: ReaderException) {
            null
        }
}
