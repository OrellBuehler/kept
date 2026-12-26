import { createCanvas, loadImage } from "@napi-rs/canvas";
import QRCode from "qrcode";
import { describe, expect, it } from "vitest";
import { extractBillFromPdf } from "$lib/server/bills/pdf-extract";
import { buildPayload, PLAIN_IBAN } from "$lib/testing/fixtures/bills/payloads";
import { jpegToPdf } from "./image-pdf";

const latin1 = (bytes: Uint8Array) => new TextDecoder("latin1").decode(bytes);

function jpegOf(width: number, height: number): Uint8Array {
  const canvas = createCanvas(width, height);
  const context = canvas.getContext("2d");
  context.fillStyle = "#fff";
  context.fillRect(0, 0, width, height);
  return new Uint8Array(canvas.toBuffer("image/jpeg"));
}

describe("jpegToPdf", () => {
  it("points every xref entry and startxref at the right byte", () => {
    const pdf = latin1(jpegToPdf(jpegOf(30, 40), 30, 40));
    expect(pdf.startsWith("%PDF-1.4\n")).toBe(true);
    expect(pdf.endsWith("%%EOF\n")).toBe(true);
    const start = Number(/startxref\n(\d+)\n/.exec(pdf)![1]);
    expect(pdf.slice(start, start + 9)).toBe("xref\n0 6\n");
    const entries = [...pdf.matchAll(/(\d{10}) 00000 n \n/g)];
    expect(entries).toHaveLength(5);
    entries.forEach((entry, i) => {
      expect(pdf.slice(Number(entry[1])).startsWith(`${i + 1} 0 obj\n`)).toBe(
        true,
      );
    });
  });

  it("embeds the JPEG unchanged with its size", () => {
    const jpeg = jpegOf(30, 40);
    const pdf = latin1(jpegToPdf(jpeg, 30, 40));
    expect(pdf).toContain("/Width 30 /Height 40");
    expect(pdf).toContain(
      `/Filter /DCTDecode /Length ${jpeg.length} >>\nstream\n${latin1(jpeg)}\nendstream`,
    );
  });

  it.each([
    [30, 40, "[0 0 595.28 841.89]", "q 595.28 0 0 793.71 0.00 24.09 cm"],
    [40, 30, "[0 0 841.89 595.28]", "q 793.71 0 0 595.28 24.09 0.00 cm"],
  ])("fits a %i by %i image on A4", (width, height, box, placement) => {
    const pdf = latin1(jpegToPdf(jpegOf(width, height), width, height));
    expect(pdf).toContain(`/MediaBox ${box}`);
    expect(pdf).toContain(placement);
  });

  it("is read by the bill reader, QR code included", async () => {
    const payload = buildPayload({
      iban: PLAIN_IBAN,
      referenceType: "NON",
      reference: "",
    });
    const code = await loadImage(
      await QRCode.toBuffer(payload, { errorCorrectionLevel: "M", scale: 8 }),
    );
    const canvas = createCanvas(1800, 2400);
    const context = canvas.getContext("2d");
    context.fillStyle = "#fff";
    context.fillRect(0, 0, 1800, 2400);
    context.drawImage(code, 600, 1600);
    const jpeg = new Uint8Array(canvas.toBuffer("image/jpeg"));
    const result = await extractBillFromPdf(jpegToPdf(jpeg, 1800, 2400));
    expect(result.source).toBe("qr");
    expect(result.fields.creditorIban).toBe(PLAIN_IBAN);
  });
});
