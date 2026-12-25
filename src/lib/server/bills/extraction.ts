import type { Minor } from "$lib/money";
import { billFromExtraction, pdfErrorMessage, type BillDraft } from "./draft";
import { readDocument } from "./documents";
import {
  PdfExtractError,
  extractBillFromPdf,
  type BillExtraction,
  type PaymentSlip,
} from "./pdf-extract";
import type { BillExtractionMeta } from "./bills";
import {
  billsBySlip,
  billsOfDocument,
  matchingSlip,
  slipValues,
  type SlipValues,
} from "./slips";

const CACHE_LIMIT = 50;
const cache = new Map<string, BillExtraction>();

const key = (userId: string, documentId: string) => `${userId}:${documentId}`;

/** Remembers an extraction so the form shown after an upload does not scan the PDF again. */
export function cacheExtraction(
  userId: string,
  documentId: string,
  extraction: BillExtraction,
): void {
  const k = key(userId, documentId);
  cache.delete(k);
  cache.set(k, extraction);
  if (cache.size > CACHE_LIMIT) {
    const oldest = cache.keys().next().value;
    if (oldest !== undefined) cache.delete(oldest);
  }
}

export function clearExtractionCache(): void {
  cache.clear();
}

export interface SlipOption {
  /** 1-based in reading order: the `slip` query parameter of the new bill page. */
  number: number;
  page: number;
  amount: Minor | null;
  currency: string;
  creditorName: string;
  reference: string | null;
  message: string | null;
  /** The slip the draft is filled in from. */
  selected: boolean;
  /** The bill already made from this slip. */
  billId: string | null;
}

export interface DocumentDraft {
  draft: BillDraft | null;
  extraction: BillExtractionMeta;
  /** Empty unless the PDF has more than one slip. */
  slips: SlipOption[];
}

export interface DraftOptions {
  refresh?: boolean;
  /** The number of the slip to fill in. */
  slip?: number;
  /** Fill in the slip these values were taken from. */
  like?: SlipValues;
}

/** The extraction as if `slip` were the one the form is prefilled from. */
function forSlip(
  extraction: BillExtraction,
  slip: PaymentSlip,
): BillExtraction {
  if (slip.primary) return extraction;
  const primaryOnly = extraction.qr?.warnings ?? [];
  return {
    ...extraction,
    qr: slip.qr,
    fields: slip.fields,
    warnings: [
      ...extraction.warnings.filter((w) => !primaryOnly.includes(w)),
      ...slip.qr.warnings,
    ],
  };
}

async function chooseSlip(
  userId: string,
  documentId: string,
  slips: readonly PaymentSlip[],
  options: DraftOptions,
): Promise<{ chosen: number; billed: (string | null)[] }> {
  const values = slips.map((s) => slipValues(s.qr));
  const billed = billsBySlip(values, await billsOfDocument(userId, documentId));
  const primary = slips.findIndex((s) => s.primary);
  let chosen: number | null = null;
  if (options.slip !== undefined && slips[options.slip - 1]) {
    chosen = options.slip - 1;
  } else if (options.like) {
    chosen = matchingSlip(values, options.like);
  } else if (billed[primary] !== null) {
    chosen = billed.indexOf(null);
  }
  return { chosen: chosen === null || chosen < 0 ? primary : chosen, billed };
}

/** The cached extraction of a stored document, reading the PDF when there is none. */
export async function extractionOfDocument(
  userId: string,
  documentId: string,
  refresh = false,
): Promise<BillExtraction> {
  const cached = refresh ? undefined : cache.get(key(userId, documentId));
  if (cached) return cached;
  const { bytes } = await readDocument(userId, documentId);
  const extraction = await extractBillFromPdf(bytes);
  cacheExtraction(userId, documentId, extraction);
  return extraction;
}

/**
 * Extraction for a stored document as a form draft. A PDF that cannot be read
 * yields no draft and the reason as a warning, so the user can still fill the form by hand.
 * With several payment slips and none asked for, the draft is of the slip `pdf-extract`
 * prefills from, or once that has a bill, of the first one without.
 */
export async function draftForDocument(
  userId: string,
  documentId: string,
  options: DraftOptions = {},
): Promise<DocumentDraft> {
  let extraction: BillExtraction;
  try {
    extraction = await extractionOfDocument(
      userId,
      documentId,
      options.refresh,
    );
  } catch (err) {
    if (!(err instanceof PdfExtractError)) throw err;
    console.warn("bill extraction failed", err.code);
    return {
      draft: null,
      extraction: { source: "none", warnings: [pdfErrorMessage(err.code)] },
      slips: [],
    };
  }
  const { slips, source } = extraction;
  if (slips.length < 2) {
    const { draft, warnings } = billFromExtraction(extraction);
    return { draft, extraction: { source, warnings }, slips: [] };
  }
  const { chosen, billed } = await chooseSlip(
    userId,
    documentId,
    slips,
    options,
  );
  const { draft, warnings } = billFromExtraction(
    forSlip(extraction, slips[chosen]!),
  );
  return {
    draft,
    extraction: { source, warnings },
    slips: slips.map((s, i) => ({
      number: i + 1,
      page: s.page,
      amount: slipValues(s.qr).amount,
      currency: s.qr.currency,
      creditorName: s.qr.creditor.name,
      reference: s.qr.reference,
      message: s.qr.message,
      selected: i === chosen,
      billId: billed[i]!,
    })),
  };
}
