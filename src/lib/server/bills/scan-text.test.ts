import { createCanvas } from "@napi-rs/canvas";
import { createRequire } from "node:module";
import path from "node:path";
import type { Content } from "pdfmake/interfaces";
import { describe, expect, it } from "vitest";
import { formatIban } from "$lib/iban";
import { EXAMPLE_IBAN } from "$lib/testing/fixtures/bill-identifiers";
import { extractBillFromPdf } from "./pdf-extract";

const require = createRequire(import.meta.url);
const pdfmake = require("pdfmake");

/**
 * A photographed bill as the iPhone app sends it: each row of recognised text on
 * one baseline, every piece but the last followed by a space, under a picture
 * that covers the page.
 */
async function scannedPdf(rows: string[][]): Promise<Uint8Array> {
  const dir = path.join(
    path.dirname(require.resolve("pdfmake/package.json")),
    "fonts",
    "Roboto",
  );
  pdfmake.addFonts({
    Roboto: { normal: path.join(dir, "Roboto-Regular.ttf") },
  });
  const canvas = createCanvas(595, 842);
  const context = canvas.getContext("2d");
  context.fillStyle = "white";
  context.fillRect(0, 0, 595, 842);
  const content: Content[] = rows.flatMap((row, index) =>
    row.map((piece, column) => ({
      text: column < row.length - 1 ? `${piece} ` : piece,
      absolutePosition: { x: 40 + column * 330, y: 60 + index * 30 },
    })),
  );
  content.push({
    image: canvas.toDataURL("image/png"),
    width: 595,
    height: 842,
    absolutePosition: { x: 0, y: 0 },
  });
  const doc = pdfmake.createPdf({
    pageSize: "A4",
    content,
    defaultStyle: { font: "Roboto" },
  });
  return new Uint8Array(await doc.getBuffer());
}

describe("a scan with a text layer", () => {
  it("is read from the text under the picture", async () => {
    const result = await extractBillFromPdf(
      await scannedPdf([
        ["Example Energy Ltd"],
        ["Rechnungsnummer", "INV-0815"],
        ["Total", "CHF 1'949.75"],
        ["Zahlbar bis", "31.01.2027"],
        ["IBAN", formatIban(EXAMPLE_IBAN)],
      ]),
    );
    expect(result.source).toBe("text");
    expect(result.fields).toMatchObject({
      amount: 194975,
      currency: "CHF",
      dueDate: "2027-01-31",
      creditorIban: EXAMPLE_IBAN,
      invoiceNumber: "INV-0815",
    });
  });

  it("counts a payment term from the invoice date", async () => {
    const result = await extractBillFromPdf(
      await scannedPdf([
        ["Datum", "01.12.2026"],
        ["Rechnungsbetrag", "120.00"],
        ["Konditionen", "30 Tage netto"],
      ]),
    );
    expect(result.fields).toMatchObject({
      amount: 12000,
      dueDate: "2026-12-31",
    });
  });
});
