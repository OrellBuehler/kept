# Bill fixtures

Everything here is **synthetic**. Bill PDFs are generated at test time by `pdf.ts` from the
payloads in `payloads.ts`, which use documented example IBANs and references.

`scanned-qr-bill.pdf` imitates a scanned bill: one page of `buildBillPdf({ qrPayload:
buildPayload() })`, rendered at 150 dpi, thresholded to black and white and stored as a single
CCITT Group 4 image (`/CCITTFaxDecode`, `K -1`) with no text layer. pdf.js decodes such images,
like JBIG2, with its `jbig2.wasm` module.

`photo.jpg` imitates a photo of a bill without a QR code: a drawn page, slightly turned, unevenly lit and
blurred. The Android app reads its text; `photo.txt` has the rows it must get right.

`qr-code.txt` is the text of a QR code as a camera reads it, for the scanner of the Android app.
