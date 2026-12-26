package ch.orellbuehler.kept.ui.bills

import android.content.Intent
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

private const val APP = "ch.orellbuehler.kept"

class SharedDocumentTest {
    private fun uri(value: String) =
        SharedUri(
            value.substringBefore(':'),
            value.substringAfter("://", "").substringBefore('/').ifEmpty { null },
            value,
        )

    private fun shared(
        action: String,
        vararg uris: String,
    ) = sharedDocument(action, uris.map(::uri), APP)

    @Test
    fun takesOneDocumentOfAnotherApp() {
        val mail = "content://com.example.mail.attachments/7"
        assertEquals(SharedDocument.File(mail), shared(Intent.ACTION_SEND, mail))
        assertEquals(SharedDocument.File(mail), shared(Intent.ACTION_VIEW, mail))
        assertEquals(SharedDocument.File(mail), shared(Intent.ACTION_SEND_MULTIPLE, mail))
    }

    @Test
    fun saysWhenThereAreSeveral() {
        assertEquals(
            SharedDocument.Several,
            shared(Intent.ACTION_SEND_MULTIPLE, "content://a/1", "content://a/2"),
        )
    }

    @Test
    fun refusesFilePathsAndItsOwnProviders() {
        listOf(
            "file:///data/data/$APP/files/x.pdf",
            "content://$APP.files/documents/x.pdf",
            "content://0@$APP.files/documents/x.pdf",
            "content://$APP.androidx-startup/x",
            "content://$APP/x",
            "https://example.org/x.pdf",
        ).forEach { assertEquals(SharedDocument.NotSupported, shared(Intent.ACTION_SEND, it), it) }
        assertEquals(SharedDocument.NotSupported, shared(Intent.ACTION_VIEW, "file:///sdcard/x.pdf"))
        assertEquals(SharedDocument.NotSupported, shared(Intent.ACTION_SEND))
        assertFalse(isForeignContent("content", null, APP))
        assertTrue(isForeignContent("content", "${APP}x.files", APP))
    }

    @Test
    fun leavesOtherIntentsAlone() {
        assertNull(shared(Intent.ACTION_MAIN))
        assertNull(shared(Intent.ACTION_VIEW, "$APP://signin?code=x"))
        assertNull(sharedDocument(null, emptyList(), APP))
    }

    @Test
    fun survivesTheSavedState() {
        listOf(
            SharedDocument.File("content://a/1"),
            SharedDocument.Bill("content://a/1"),
            SharedDocument.Statement("content://a/1"),
            SharedDocument.Several,
            SharedDocument.NotSupported,
        ).forEach { assertEquals(it, SharedDocument.decode(it.encode())) }
    }

    private fun kind(
        name: String,
        type: String? = "application/octet-stream",
        head: String = "date;amo",
    ) = sharedKind("content://a/1", name, type, head.toByteArray())

    @Test
    fun takesStatementsByExtension() {
        listOf("a.csv", "a.xml", "a.txt", "a.XLSX", "a.sta", "a.mt940", "a.940").forEach {
            assertEquals(SharedDocument.Statement("content://a/1"), kind(it), it)
        }
    }

    @Test
    fun takesBillsByContentOrType() {
        val bill = SharedDocument.Bill("content://a/1")
        assertEquals(bill, kind("a.txt", "text/plain", "%PDF-1.4"))
        assertEquals(bill, kind("scan", "image/heic"))
        assertEquals(bill, kind("", "application/pdf"))
    }

    @Test
    fun refusesAnythingElse() {
        listOf("a.zip", "a.docx", "statement").forEach { assertEquals(SharedDocument.NotSupported, kind(it), it) }
        assertEquals(SharedDocument.NotSupported, kind("", null, ""))
    }
}
