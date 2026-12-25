import { createRequire } from "node:module";
import { readFile } from "node:fs/promises";
import path from "node:path";
import { slipsWarning } from "$lib/bill-slips";
import { QrBillParseError, parseQrBillPayload, type QrBill } from "./qr-bill";
import { extractFromText, type BillFields } from "./text-extract";
import { describeError } from "$lib/server/errors";

export { extractFromText } from "./text-extract";
export type { BillFields, TextExtraction } from "./text-extract";

export const MAX_PDF_BYTES = 20 * 1024 * 1024;
export const MAX_PDF_PAGES = 200;
/** Pages rendered for QR detection: the last two first, then others back to front. */
const MAX_RENDERED_PAGES = 12;
/** First pass: plain decode of a 300 dpi render. Second pass: harder decode of a cheaper render. */
const PASSES = [
  { dpi: 300, maxPixels: 12_000_000, hard: false },
  { dpi: 200, maxPixels: 4_000_000, hard: true },
] as const;
type Pass = (typeof PASSES)[number];
export const EXTRACTION_BUDGET_MS = 20_000;
const MAX_TEXT_CHARS = 2_000_000;
/** Codes this close in height (in pixels of the render) are one row. */
const SAME_ROW_PX = 100;

/** One of the distinct payment slips of a PDF. */
export interface PaymentSlip {
  page: number;
  qr: QrBill;
  /** The payload of the code as printed. Server only. */
  text: string;
  /** What a bill for this slip is prefilled with. */
  fields: BillFields;
  /** The slip that `qr` and `fields` of the extraction come from. */
  primary: boolean;
}

export interface BillExtraction {
  /** qr: a valid Swiss QR-bill was decoded. text: heuristics only. none: nothing found. */
  source: "qr" | "text" | "none";
  qr: QrBill | null;
  fields: BillFields;
  /** Every distinct QR-bill slip in reading order; empty unless source is qr. */
  slips: PaymentSlip[];
  warnings: string[];
}

export type PdfExtractErrorCode =
  "too_large" | "not_pdf" | "encrypted" | "too_many_pages" | "unreadable";

export class PdfExtractError extends Error {
  readonly code: PdfExtractErrorCode;

  constructor(
    code: PdfExtractErrorCode,
    message: string,
    options?: ErrorOptions,
  ) {
    super(message, options);
    this.name = "PdfExtractError";
    this.code = code;
  }
}

type PdfModule = typeof import("pdfjs-dist/legacy/build/pdf.mjs");
type ZxingReader = typeof import("zxing-wasm/reader");
type CanvasModule = typeof import("@napi-rs/canvas");
type PdfDocument = Awaited<ReturnType<PdfModule["getDocument"]>["promise"]>;

interface Engine {
  pdf: PdfModule;
  zxing: ZxingReader;
  canvas: CanvasModule;
  /** pdf.js data directories (decoders, fonts, CMaps), read from disk on demand. */
  dataDirs: {
    wasmUrl: string;
    standardFontDataUrl: string;
    cMapUrl: string;
    iccUrl: string;
  };
}

let enginePromise: Promise<Engine> | null = null;

/**
 * Loads pdf.js, the canvas binding and the zxing WASM module on first use.
 * WASM binaries are read from node_modules: zxing's default would fetch its
 * binary from a public CDN, and pdf.js needs its JBIG2/CCITT and JPEG 2000
 * decoders to render scanned pages.
 */
function loadEngine(): Promise<Engine> {
  enginePromise ??= (async () => {
    const require = createRequire(import.meta.url);
    const pdf = await import("pdfjs-dist/legacy/build/pdf.mjs");
    const zxing = await import("zxing-wasm/reader");
    const canvas = await import("@napi-rs/canvas");
    const wasmBinary = await readFile(
      require.resolve("zxing-wasm/reader/zxing_reader.wasm"),
    );
    await zxing.prepareZXingModule({
      overrides: {
        wasmBinary: wasmBinary.buffer.slice(
          wasmBinary.byteOffset,
          wasmBinary.byteOffset + wasmBinary.byteLength,
        ) as ArrayBuffer,
      },
      fireImmediately: true,
    });
    const pdfjsDir = path.dirname(require.resolve("pdfjs-dist/package.json"));
    const dir = (name: string) => path.join(pdfjsDir, name) + path.sep;
    const dataDirs = {
      wasmUrl: dir("wasm"),
      standardFontDataUrl: dir("standard_fonts"),
      cMapUrl: dir("cmaps"),
      iccUrl: dir("iccs"),
    };
    return { pdf, zxing, canvas, dataDirs };
  })().catch((error) => {
    enginePromise = null;
    throw error;
  });
  return enginePromise;
}

function hasPdfHeader(bytes: Uint8Array): boolean {
  const head = new TextDecoder("latin1").decode(bytes.subarray(0, 1024));
  return head.includes("%PDF-");
}

async function openDocument(
  engine: Engine,
  bytes: Uint8Array,
): Promise<PdfDocument> {
  try {
    // pdf.js takes ownership of the buffer, so hand it a copy.
    return await engine.pdf.getDocument({
      data: bytes.slice(),
      ...engine.dataDirs,
      cMapPacked: true,
    }).promise;
  } catch (error) {
    const name = describeError(error);
    if (name === "PasswordException") {
      throw new PdfExtractError("encrypted", "The PDF is password protected", {
        cause: error,
      });
    }
    throw new PdfExtractError("unreadable", "The PDF could not be read", {
      cause: error,
    });
  }
}

function pageOrder(numPages: number): number[] {
  const order: number[] = [];
  for (let p = numPages; p >= 1 && order.length < MAX_RENDERED_PAGES; p--) {
    order.push(p);
  }
  return order;
}

function checkBudget(deadline: number) {
  if (Date.now() > deadline) {
    throw new PdfExtractError(
      "unreadable",
      "Reading the PDF took too long and was stopped",
    );
  }
}

interface SpcCode {
  text: string;
  top: number;
  left: number;
}

/** The SPC codes of a page, and the pass that read them. */
async function decodeSpcFromPage(
  engine: Engine,
  doc: PdfDocument,
  pageNumber: number,
  deadline: number,
  passes: readonly Pass[],
): Promise<{ codes: SpcCode[]; pass: Pass | null }> {
  const page = await doc.getPage(pageNumber);
  try {
    const base = page.getViewport({ scale: 1 });
    for (const pass of passes) {
      checkBudget(deadline);
      const scale = Math.min(
        pass.dpi / 72,
        Math.sqrt(pass.maxPixels / (base.width * base.height)),
      );
      const viewport = page.getViewport({ scale });
      const canvas = engine.canvas.createCanvas(
        Math.ceil(viewport.width),
        Math.ceil(viewport.height),
      );
      try {
        const context = canvas.getContext("2d");
        await page.render({
          canvas: canvas as never,
          canvasContext: context as never,
          viewport,
        }).promise;
        const image = context.getImageData(0, 0, canvas.width, canvas.height);
        const imageData = {
          data: image.data,
          width: image.width,
          height: image.height,
          colorSpace: "srgb",
        } as ImageData;
        checkBudget(deadline);
        const results = await engine.zxing.readBarcodes(imageData, {
          formats: ["QRCode"],
          maxNumberOfSymbols: 8,
          ...(pass.hard
            ? { tryHarder: true, tryRotate: true, tryInvert: true }
            : { tryHarder: false }),
        });
        const codes = results
          .filter((r) => r.text.startsWith("SPC"))
          .map((r) => ({
            text: r.text,
            top: r.position.topLeft.y,
            left: r.position.topLeft.x,
          }));
        if (codes.length > 0) return { codes, pass };
      } finally {
        // Releases the pixel buffer now instead of at the next GC.
        canvas.width = 0;
        canvas.height = 0;
      }
    }
    return { codes: [], pass: null };
  } finally {
    page.cleanup();
  }
}

interface FoundSlip extends SpcCode {
  page: number;
  qr: QrBill;
}

const inReadingOrder = (a: FoundSlip, b: FoundSlip) =>
  a.page - b.page ||
  (Math.abs(a.top - b.top) > SAME_ROW_PX ? a.top - b.top : a.left - b.left);

/** Page texts joined by newlines; a text item that ends a line gets a newline. */
async function readText(doc: PdfDocument): Promise<string> {
  const pages: string[] = [];
  for (let p = 1; p <= doc.numPages; p++) {
    const page = await doc.getPage(p);
    try {
      const content = await page.getTextContent();
      pages.push(
        content.items
          .map((item) =>
            "str" in item ? item.str + (item.hasEOL ? "\n" : "") : "",
          )
          .join(""),
      );
    } finally {
      page.cleanup();
    }
  }
  return pages.join("\n");
}

function emptyFields(): BillFields {
  return {
    creditorName: null,
    creditorIban: null,
    amount: null,
    currency: null,
    reference: null,
    referenceType: null,
    dueDate: null,
    invoiceNumber: null,
  };
}

export function fieldsFromQr(qr: QrBill): BillFields {
  return {
    creditorName: qr.creditor.name,
    creditorIban: qr.creditorIban,
    amount: qr.amount,
    currency: qr.currency,
    reference: qr.reference,
    referenceType: qr.referenceType,
    dueDate: qr.dueDate,
    invoiceNumber: qr.invoiceNumber,
  };
}

export interface ExtractOptions {
  budgetMs?: number;
  /** How long into the budget further slips are still looked for. */
  moreSlipsBudgetMs?: number;
}

/**
 * Extracts bill data from a PDF: Swiss QR-bill first (pages rendered in-process and
 * scanned), then text heuristics. Never throws because nothing was found; throws
 * PdfExtractError for oversized, non-PDF, encrypted or unreadable input.
 * Scanned (image-only) bills without a readable QR code yield source "none".
 */
export function extractBillFromPdf(
  bytes: Uint8Array,
  options: ExtractOptions = {},
): Promise<BillExtraction> {
  return exclusive(() => extractUnlocked(bytes, options));
}

let queueTail: Promise<void> = Promise.resolve();

/**
 * Runs extractions one at a time: rendering is CPU and memory heavy, and
 * concurrent uploads must queue rather than multiply peak memory.
 */
function exclusive<T>(task: () => Promise<T>): Promise<T> {
  const run = queueTail.then(task);
  // The caller receives `run` with its outcome; the queue only needs to advance.
  queueTail = run.then(
    () => undefined,
    () => undefined,
  );
  return run;
}

async function extractUnlocked(
  bytes: Uint8Array,
  options: ExtractOptions,
): Promise<BillExtraction> {
  const budgetMs = options.budgetMs ?? EXTRACTION_BUDGET_MS;
  const started = Date.now();
  const deadline = started + budgetMs;
  // Leaves time to read the text once a slip is found.
  const moreSlipsDeadline =
    started + (options.moreSlipsBudgetMs ?? budgetMs * 0.75);
  if (bytes.byteLength > MAX_PDF_BYTES) {
    throw new PdfExtractError(
      "too_large",
      `The PDF is larger than ${MAX_PDF_BYTES / (1024 * 1024)} MB`,
    );
  }
  if (!hasPdfHeader(bytes)) {
    throw new PdfExtractError("not_pdf", "The file is not a PDF");
  }

  const engine = await loadEngine();
  const doc = await openDocument(engine, bytes);
  const warnings: string[] = [];
  try {
    if (doc.numPages > MAX_PDF_PAGES) {
      throw new PdfExtractError(
        "too_many_pages",
        `The PDF has more than ${MAX_PDF_PAGES} pages`,
      );
    }
    if (doc.numPages > MAX_RENDERED_PAGES) {
      warnings.push(
        `Only the last ${MAX_RENDERED_PAGES} of ${doc.numPages} pages were scanned for a QR code`,
      );
    }

    // The first one found is the one the form is prefilled from.
    const found: FoundSlip[] = [];
    const seen = new Set<string>();
    let passes: readonly Pass[] = PASSES;
    for (const pageNumber of pageOrder(doc.numPages)) {
      let decoded: Awaited<ReturnType<typeof decodeSpcFromPage>>;
      try {
        decoded = await decodeSpcFromPage(
          engine,
          doc,
          pageNumber,
          found.length === 0 ? deadline : moreSlipsDeadline,
          passes,
        );
      } catch (error) {
        if (error instanceof PdfExtractError) {
          if (found.length === 0) throw error;
          warnings.push(
            "Not every page could be checked for further payment slips",
          );
          break;
        }
        warnings.push(
          `Page ${pageNumber} could not be rendered for QR detection`,
        );
        console.warn("pdf page render failed", describeError(error));
        continue;
      }
      for (const code of decoded.codes) {
        if (seen.has(code.text)) continue;
        seen.add(code.text);
        try {
          const qr = parseQrBillPayload(code.text);
          found.push({ ...code, page: pageNumber, qr });
        } catch (error) {
          if (!(error instanceof QrBillParseError)) throw error;
          const warning = `A QR-bill code was found on page ${pageNumber} but is invalid (${error.field})`;
          if (!warnings.includes(warning)) warnings.push(warning);
        }
      }
      // Further slips are printed like the first: its pass is enough for them.
      if (found.length > 0 && passes === PASSES && decoded.pass) {
        passes = [decoded.pass];
      }
    }

    if (found.length === 0) checkBudget(deadline);
    let text = "";
    try {
      text = (await readText(doc)).slice(0, MAX_TEXT_CHARS);
    } catch (error) {
      warnings.push("The text of the PDF could not be read");
      console.warn("pdf text extraction failed", describeError(error));
    }
    const fromText = extractFromText(text);

    const primary = found[0];
    if (primary) {
      const slips = [...found].sort(inReadingOrder).map((slip): PaymentSlip => {
        const fields = fieldsFromQr(slip.qr);
        fields.invoiceNumber ??= fromText.fields.invoiceNumber;
        // The text has one due date, which is not that of every instalment.
        if (slip === primary) fields.dueDate ??= fromText.fields.dueDate;
        return {
          page: slip.page,
          qr: slip.qr,
          text: slip.text,
          fields,
          primary: slip === primary,
        };
      });
      warnings.push(...primary.qr.warnings);
      if (slips.length > 1) warnings.push(slipsWarning(slips.length));
      return {
        source: "qr",
        qr: primary.qr,
        fields: slips.find((slip) => slip.primary)!.fields,
        slips,
        warnings,
      };
    }
    if (fromText.confidence === "none") {
      warnings.push("No QR-bill and no bill data were found in the PDF");
      return {
        source: "none",
        qr: null,
        fields: emptyFields(),
        slips: [],
        warnings,
      };
    }
    warnings.push(
      "No QR-bill was found; values were guessed from the text and need checking",
    );
    return {
      source: "text",
      qr: null,
      fields: fromText.fields,
      slips: [],
      warnings,
    };
  } finally {
    await doc.loadingTask.destroy();
  }
}
