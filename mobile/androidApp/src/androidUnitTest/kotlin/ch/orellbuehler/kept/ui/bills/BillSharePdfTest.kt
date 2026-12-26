package ch.orellbuehler.kept.ui.bills

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class BillSharePdfTest {
    @Test
    fun sharesOnlyADocumentThatIsStillToPay() {
        assertTrue(canSharePdf("open", "doc"))
        assertTrue(canSharePdf("partially_paid", "doc"))
        assertFalse(canSharePdf("paid", "doc"))
        assertFalse(canSharePdf("cancelled", "doc"))
        assertFalse(canSharePdf("open", null))
    }

    @Test
    fun namesTheFileAsAPdf() {
        assertEquals("invoice.PDF", pdfName("invoice.PDF"))
        assertEquals("download.pdf", pdfName("download"))
    }
}
