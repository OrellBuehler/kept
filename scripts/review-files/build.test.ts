import { createRequire } from "node:module";
import { mkdtemp, readFile, readdir, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterAll, beforeAll, describe, expect, it, vi } from "vitest";
import { minor, parseAmount } from "../../src/lib/money";
import { formatIban } from "../../src/lib/iban";
import { isValidQrr } from "../../src/lib/references";
import { EXAMPLE_IBAN_OTHER } from "../../src/lib/testing/fixtures/bill-identifiers";
import { REVIEW_STATEMENT_IBAN } from "../../src/lib/testing/fixtures/review-files";
import { IBANS } from "../seed-demo/ledger";
import { extractBillFromPdf } from "../../src/lib/server/bills/pdf-extract";
import { parseQrBillPayload } from "../../src/lib/server/bills/qr-bill";
import { parseCamt053 } from "../../src/lib/server/importers/camt053";
import { parseCsvFile } from "../../src/lib/server/importers/csv";
import { parseMappingProfile } from "../../src/lib/server/importers/mapping";
import { buildReviewFiles, type ReviewFiles } from "./build";
import { reviewBill } from "./bill";

const TODAY = "2026-12-10";
let files: ReviewFiles;

const bytes = (name: string) => {
  const content = files[name]!;
  return typeof content === "string"
    ? new TextEncoder().encode(content)
    : content;
};
const text = (name: string) => new TextDecoder().decode(bytes(name));

// The zxing WASM binary must come from node_modules, never from the network.
beforeAll(async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(() => Promise.reject(new Error("network access is not allowed"))),
  );
  files = await buildReviewFiles(TODAY);
});
afterAll(() => {
  vi.unstubAllGlobals();
});

describe("qr-bill.pdf", () => {
  it("is read as a QR-bill by the bill upload", async () => {
    const result = await extractBillFromPdf(bytes("qr-bill.pdf"));
    const bill = reviewBill(TODAY);
    expect(result.source).toBe("qr");
    expect(result.warnings).toEqual([]);
    expect(result.fields).toMatchObject({
      creditorName: "Example Utilities AG",
      creditorIban: EXAMPLE_IBAN_OTHER,
      amount: 18435,
      currency: "CHF",
      reference: bill.reference,
    });
    expect(result.qr?.dueDate).toBe("2027-01-06");
    expect(result.qr?.invoiceNumber).toBe("2026-1042");
    expect(result.qr?.debtor?.name).toBe("Erika Muster");
  });

  it("has a text layer with the amount and the due date", async () => {
    const { getDocument } = await import("pdfjs-dist/legacy/build/pdf.mjs");
    const doc = await getDocument({ data: bytes("qr-bill.pdf").slice() })
      .promise;
    const page = await doc.getPage(1);
    const content = await page.getTextContent();
    const all = content.items
      .map((item) => ("str" in item ? item.str : ""))
      .join(" ");
    expect(all).toContain("Example Utilities AG");
    expect(all).toContain("Due date: 06.01.2027");
    expect(all).toContain("184.35");
    expect(doc.numPages).toBe(1);
  });

  it("uses a reference with a valid check digit", () => {
    expect(isValidQrr(reviewBill(TODAY).reference)).toBe(true);
  });
});

describe("qr-bill.png", () => {
  it("is a wide 300 dpi image of the payment part", async () => {
    const { loadImage } = await import("@napi-rs/canvas");
    const image = await loadImage(Buffer.from(bytes("qr-bill.png")));
    expect(image.width).toBeGreaterThanOrEqual(2400);
    expect(image.height / image.width).toBeCloseTo(105 / 210, 2);
  });

  it("decodes to the same QR-bill the PDF carries", async () => {
    const require = createRequire(import.meta.url);
    const zxing = await import("zxing-wasm/reader");
    const wasm = await readFile(
      require.resolve("zxing-wasm/reader/zxing_reader.wasm"),
    );
    await zxing.prepareZXingModule({
      overrides: {
        wasmBinary: wasm.buffer.slice(
          wasm.byteOffset,
          wasm.byteOffset + wasm.byteLength,
        ) as ArrayBuffer,
      },
      fireImmediately: true,
    });
    const { createCanvas, loadImage } = await import("@napi-rs/canvas");
    const image = await loadImage(Buffer.from(bytes("qr-bill.png")));
    const canvas = createCanvas(image.width, image.height);
    const context = canvas.getContext("2d");
    context.drawImage(image, 0, 0);
    const pixels = context.getImageData(0, 0, image.width, image.height);
    const results = await zxing.readBarcodes(
      {
        data: pixels.data,
        width: pixels.width,
        height: pixels.height,
        colorSpace: "srgb",
      } as ImageData,
      { formats: ["QRCode"], tryHarder: false },
    );
    expect(results).toHaveLength(1);
    const qr = parseQrBillPayload(results[0]!.text);
    expect(qr.creditor.name).toBe("Example Utilities AG");
    expect(qr.creditorIban).toBe(EXAMPLE_IBAN_OTHER);
    expect(qr.amount).toBe(minor(18435));
    expect(qr.referenceType).toBe("QRR");
    expect(qr.reference).toBe(reviewBill(TODAY).reference);
    expect(qr.warnings).toEqual([]);
  });
});

describe("statement-camt053.xml", () => {
  it("parses with balances that add up", () => {
    const [statement, ...rest] = parseCamt053(text("statement-camt053.xml"));
    expect(rest).toEqual([]);
    expect(statement!.accountIban).toBe(REVIEW_STATEMENT_IBAN);
    expect(statement!.currency).toBe("CHF");
    const transactions = statement!.transactions;
    expect(transactions.length).toBeGreaterThanOrEqual(10);
    expect(transactions.length).toBeLessThanOrEqual(15);
    const sum = transactions.reduce((total, t) => total + t.amount, 0);
    expect(statement!.openingBalance!.amount + sum).toBe(
      statement!.closingBalance!.amount,
    );
    expect(statement!.openingBalance!.amount).toBe(parseAmount("4218.60"));
    expect(statement!.closingBalance!.date).toBe(TODAY);
    for (const t of transactions) {
      expect(t.bookingDate >= "2026-11-10").toBe(true);
      expect(t.bookingDate < TODAY).toBe(true);
      expect(t.currency).toBe("CHF");
    }
    expect(new Set(transactions.map((t) => t.externalId)).size).toBe(
      transactions.length,
    );
  });

  it("is not the account the demo data uses", () => {
    expect(Object.values(IBANS)).not.toContain(REVIEW_STATEMENT_IBAN);
  });
});

describe("statement.csv", () => {
  const profile = parseMappingProfile({
    delimiter: ";",
    dateFormat: "DD.MM.YYYY",
    decimalSeparator: ".",
    amountMode: "split",
    defaultCurrency: "CHF",
    columns: {
      bookingDate: "Booking date",
      valueDate: "Value date",
      description: "Text",
      debit: "Debit",
      credit: "Credit",
      balance: "Balance",
    },
  });

  it("parses with the mapping the page describes and agrees with the camt file", () => {
    const csv = parseCsvFile(bytes("statement.csv"), profile);
    const [camt] = parseCamt053(text("statement-camt053.xml"));
    expect(csv.transactions).toHaveLength(camt!.transactions.length);
    const key = (t: { bookingDate: string; amount: number }) =>
      `${t.bookingDate} ${t.amount}`;
    expect(csv.transactions.map(key).sort()).toEqual(
      camt!.transactions.map(key).sort(),
    );
    expect(csv.transactions.every((t) => t.currency === "CHF")).toBe(true);
    expect(new Set(csv.transactions.map((t) => t.externalId)).size).toBe(
      csv.transactions.length,
    );
    const sum = csv.transactions.reduce((total, t) => total + t.amount, 0);
    expect(sum).toBe(
      camt!.closingBalance!.amount - camt!.openingBalance!.amount,
    );
  });

  it("is a semicolon file with dd.mm.yyyy dates", () => {
    const [header, first] = text("statement.csv").split("\r\n");
    expect(header!.split(";")).toHaveLength(7);
    expect(first).toMatch(/^\d{2}\.\d{2}\.\d{4};/);
  });
});

describe("index.html", () => {
  it("links every file, from one folder below the other pages", () => {
    const html = text("index.html");
    for (const name of [
      "qr-bill.pdf",
      "qr-bill.png",
      "statement-camt053.xml",
      "statement.csv",
    ]) {
      expect(html).toContain(`href="${name}"`);
    }
    expect(html).toContain('href="../pages.css"');
    expect(html).toContain('href="../assets/favicon.svg"');
    expect(html).toContain("Files for App Review");
    expect(html).toContain("fictional");
    expect(html).toContain(formatIban(REVIEW_STATEMENT_IBAN));
    expect(html).not.toMatch(
      /(?:href|src)="(?!https?:|#|\.\.\/|qr-bill|statement)[^"]*"/,
    );
  });
});

describe("buildReviewFiles", () => {
  it("gives the same bytes for the same date and other dates for other days", async () => {
    const again = await buildReviewFiles(TODAY);
    for (const name of Object.keys(files)) {
      expect(Buffer.from(again[name] as Uint8Array | string)).toEqual(
        Buffer.from(files[name] as Uint8Array | string),
      );
    }
    const later = await buildReviewFiles("2027-02-01");
    expect(later["statement.csv"]).not.toBe(files["statement.csv"]);
    expect(later["statement-camt053.xml"]).toContain("2027-01");
  });
});

describe("build.ts", () => {
  it("writes the files into the directory given", async () => {
    const dir = await mkdir_();
    try {
      const run = Bun.spawnSync(
        ["bun", "scripts/review-files/build.ts", dir, "--today", TODAY],
        {
          stdout: "pipe",
          stderr: "pipe",
        },
      );
      expect(run.exitCode).toBe(0);
      expect((await readdir(dir)).sort()).toEqual(Object.keys(files).sort());
    } finally {
      await rm(dir, { recursive: true, force: true });
    }
  });

  it("rejects a missing directory and a bad date", () => {
    expect(
      Bun.spawnSync(["bun", "scripts/review-files/build.ts"], {
        stderr: "pipe",
      }).exitCode,
    ).toBe(1);
    expect(
      Bun.spawnSync(
        [
          "bun",
          "scripts/review-files/build.ts",
          tmpdir(),
          "--today",
          "tomorrow",
        ],
        {
          stderr: "pipe",
        },
      ).exitCode,
    ).toBe(1);
  });
});

const mkdir_ = () => mkdtemp(join(tmpdir(), "kept-review-files-"));
