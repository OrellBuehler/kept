import { billFromExtraction, type BillDraft } from "./draft";
import { fieldsFromQr } from "./pdf-extract";
import { parseQrBillPayload } from "./qr-bill";

/** The draft of a bill from the text of its QR code, as a camera reads it. Throws QrBillParseError. */
export function draftFromQrText(text: string): {
  draft: BillDraft;
  extraction: { source: "qr"; warnings: string[] };
} {
  const qr = parseQrBillPayload(text);
  const { draft, warnings } = billFromExtraction({
    source: "qr",
    qr,
    fields: fieldsFromQr(qr),
    slips: [],
    warnings: qr.warnings,
  });
  return { draft, extraction: { source: "qr", warnings } };
}
