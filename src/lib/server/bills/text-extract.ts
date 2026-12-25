import { isQrIban, isValidIban, normalizeIban } from "$lib/iban";
import { parseAmount, type Minor } from "$lib/money";
import { isValidQrr, isValidScor, normalizeReference } from "$lib/references";

export interface BillFields {
  creditorName: string | null;
  creditorIban: string | null;
  amount: Minor | null;
  currency: "CHF" | "EUR" | null;
  reference: string | null;
  referenceType: "QRR" | "SCOR" | "NON" | null;
  /** YYYY-MM-DD */
  dueDate: string | null;
  invoiceNumber: string | null;
}

export type TextConfidence = "medium" | "low" | "none";

export interface TextExtraction {
  fields: BillFields;
  /**
   * medium: a validated IBAN plus an amount or validated reference were found.
   * low: something was found but it is incomplete. none: nothing usable.
   */
  confidence: TextConfidence;
}

const MAX_AMOUNT = 99_999_999_999;

const NUM =
  "(?:\\d{1,3}(?:\\.\\d{3})+,\\d{2}|\\d{1,3}(?:,\\d{3})+\\.\\d{2}|\\d{1,3}(?:[ '’  ]\\d{3})+[.,]\\d{2}|\\d+[.,]\\d{2})";
const NOT_DIGIT_BEFORE = "(?<![\\d.,])";
// Not followed by a digit or a further separator+digit: keeps "12.03.2024" from reading as 12.03.
const NOT_DIGIT_AFTER = "(?!\\d|[.,]\\d)";

const AMOUNT_KEYWORDS = [
  "gesamtbetrag",
  "rechnungsbetrag",
  "endbetrag",
  "betrag",
  "total",
  "zu zahlen",
  "montant",
  "à payer",
  "importo",
  "totale",
  "amount due",
  "amount",
  "balance due",
]
  .map((k) => k.replace(/ /g, "\\s+"))
  .join("|");

/** Specific total labels outrank generic ones ("Betrag", "Total"). */
const STRONG_KEYWORD =
  /^(?:gesamtbetrag|rechnungsbetrag|endbetrag|total\s+amount|montant\s+total|total\s+à\s+payer|montant\s+à\s+payer|importo\s+totale|totale\s+da\s+pagare|zu\s+zahlen|amount\s+due|total\s+due|balance\s+due)/iu;
const TAX_AFTER_KEYWORD =
  /^(?:betrag|total|totale|montant|importo|amount)\s*(?:mwst|mehrwertsteuer|tva|iva|vat|steuer|tax)(?!\p{L})/iu;
const TAX_BEFORE_KEYWORD =
  /(?:mwst|mehrwertsteuer|tva|iva|vat|steuer|tax)\.?:?\s*$/iu;
const MAX_TEXT_CHARS = 2_000_000;

const KEYWORD_AMOUNT = new RegExp(
  `(?<!\\p{L})(?:${AMOUNT_KEYWORDS})(?!\\p{L})[^\\d]{0,30}?(?:(CHF|EUR)\\s*)?${NOT_DIGIT_BEFORE}(${NUM})${NOT_DIGIT_AFTER}(?:\\s*(CHF|EUR))?`,
  "giu",
);
const CURRENCY_FIRST = new RegExp(
  `(?<![A-Z])(CHF|EUR)\\s*${NOT_DIGIT_BEFORE}(${NUM})${NOT_DIGIT_AFTER}`,
  "g",
);
const CURRENCY_LAST = new RegExp(
  `${NOT_DIGIT_BEFORE}(${NUM})${NOT_DIGIT_AFTER}\\s*(CHF|EUR)(?![A-Z])`,
  "g",
);

const DATE =
  "(\\d{1,2})[./](\\d{1,2})[./](\\d{4}|\\d{2})|(\\d{4})-(\\d{2})-(\\d{2})";
const DUE_KEYWORDS = [
  "zahlbar\\s+(?:bis|innert|spätestens)(?:\\s+zum|\\s+am)?",
  "zahlungsfrist",
  "fälligkeitsdatum",
  "fälligkeit",
  "fällig(?:\\s+am|\\s+bis)?",
  "payable\\s+(?:by|until|on)",
  "payment\\s+due(?:\\s+date)?",
  "due\\s+(?:date|on|by)",
  "pay\\s+by",
  "date\\s+d['’]échéance",
  "échéance",
  "payable\\s+jusqu['’]au",
  "payer\\s+avant(?:\\s+le)?",
  "scadenza",
  "da\\s+pagare\\s+entro(?:\\s+il)?",
  "pagabile\\s+entro(?:\\s+il)?",
  "termine\\s+di\\s+pagamento",
].join("|");
const DUE_DATE = new RegExp(
  `(?<!\\p{L})(?:${DUE_KEYWORDS})(?!\\p{L})[^\\d]{0,30}?(?:${DATE})`,
  "giu",
);

const INVOICE_NUMBER = new RegExp(
  "(?<!\\p{L})(?:rechnungs?[-\\s]?(?:nummer|nr\\.?)|invoice\\s*(?:number|no\\.?|#)|facture\\s*(?:numéro|n°|no\\.?)|fattura\\s*(?:numero|n°|no\\.?)|numéro\\s+de\\s+facture|numero\\s+fattura)\\s*[:.]?\\s*([A-Z0-9][A-Z0-9\\-/.]{2,30})",
  "iu",
);

const NON_NAME_LABEL =
  /^(referenz|reference|riferimento|zusätzliche|informations?|informazioni|zahlbar\s+durch|payable\s+by|payable\s+par|pagabile\s+da|währung|monnaie|valuta|betrag|montant|importo|annahmestelle|point\s+de\s+dépôt|punto\s+di|empfangsschein|récépissé|ricevuta|zahlteil|section\s+paiement|sezione\s+pagamento|konto|compte|conto|account)/iu;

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

function findIban(text: string): string | null {
  const tokens = text.split(/\s+/);
  for (let i = 0; i < tokens.length; i++) {
    if (!/^[A-Z]{2}\d{2}[A-Z0-9]*$/.test(tokens[i])) continue;
    let candidate = "";
    for (let j = i; j < Math.min(tokens.length, i + 9); j++) {
      if (!/^[A-Z0-9]+$/.test(tokens[j])) break;
      candidate += tokens[j];
      if (candidate.length > 34) break;
      if (isValidIban(candidate)) return normalizeIban(candidate);
    }
  }
  return null;
}

function findReferences(text: string): {
  qrr: string | null;
  scor: string | null;
} {
  let qrr: string | null = null;
  const qrrPattern = /(?<!\d)(?:\d{2}(?: ?\d{5}){5}|\d{27})(?!\d)/g;
  for (const match of text.matchAll(qrrPattern)) {
    const ref = normalizeReference(match[0]);
    if (isValidQrr(ref)) {
      qrr = ref;
      break;
    }
  }

  let scor: string | null = null;
  const tokens = text.split(/\s+/);
  outer: for (let i = 0; i < tokens.length; i++) {
    if (!/^RF\d{2}[A-Z0-9]*$/.test(tokens[i])) continue;
    let candidate = "";
    for (let j = i; j < Math.min(tokens.length, i + 7); j++) {
      if (!/^[A-Z0-9]+$/.test(tokens[j])) break;
      candidate += tokens[j];
      if (candidate.length > 25) break;
      if (isValidScor(candidate)) {
        scor = candidate;
        break outer;
      }
    }
  }
  return { qrr, scor };
}

/** Every NUM match ends in exactly two decimals, so separators can simply be dropped. */
function toDecimal(raw: string): string {
  const digits = raw.replace(/\D/g, "");
  return `${digits.slice(0, -2) || "0"}.${digits.slice(-2)}`;
}

function tryAmount(raw: string): Minor | null {
  try {
    const amount = parseAmount(toDecimal(raw));
    return amount >= 1 && amount <= MAX_AMOUNT ? amount : null;
  } catch (error) {
    if (error instanceof SyntaxError || error instanceof RangeError)
      return null;
    throw error;
  }
}

type FoundAmount = { amount: Minor; currency: "CHF" | "EUR" | null };

/**
 * Ranks keyword matches by label specificity, then by whether a currency is
 * attached; the last match wins only as a tie-break. VAT lines are skipped.
 */
function findAmount(text: string): FoundAmount | null {
  let best: (FoundAmount & { score: number }) | null = null;
  for (const m of text.matchAll(KEYWORD_AMOUNT)) {
    const amount = tryAmount(m[2]);
    if (amount === null) continue;
    const before = text.slice(Math.max(0, m.index - 12), m.index);
    if (TAX_AFTER_KEYWORD.test(m[0]) || TAX_BEFORE_KEYWORD.test(before)) {
      continue;
    }
    const currency = ((m[1] ?? m[3])?.toUpperCase() as "CHF" | "EUR") ?? null;
    const score = (STRONG_KEYWORD.test(m[0]) ? 2 : 0) + (currency ? 1 : 0);
    if (!best || score >= best.score) best = { amount, currency, score };
  }
  if (best) return { amount: best.amount, currency: best.currency };
  let fallback: FoundAmount | null = null;
  for (const m of text.matchAll(CURRENCY_FIRST)) {
    const amount = tryAmount(m[2]);
    if (amount !== null) fallback = { amount, currency: m[1] as "CHF" | "EUR" };
  }
  if (fallback) return fallback;
  for (const m of text.matchAll(CURRENCY_LAST)) {
    const amount = tryAmount(m[1]);
    if (amount !== null) fallback = { amount, currency: m[2] as "CHF" | "EUR" };
  }
  return fallback;
}

function toIsoDate(y: number, m: number, d: number): string | null {
  if (y < 100) y += 2000;
  const date = new Date(Date.UTC(y, m - 1, d));
  if (
    date.getUTCFullYear() !== y ||
    date.getUTCMonth() !== m - 1 ||
    date.getUTCDate() !== d
  ) {
    return null;
  }
  return date.toISOString().slice(0, 10);
}

function findDueDate(text: string): string | null {
  for (const m of text.matchAll(DUE_DATE)) {
    const iso = dateOfMatch(m);
    if (iso) return iso;
  }
  return null;
}

const NOT_A_NAME =
  /\d[\d'\u2019 ]*[.,]\d{2}\b|\b(?:CHF|EUR|USD|GBP)\b|\b(?:total|summe|gesamt|betrag|amount|montant|importo|saldo|mwst|tva|vat)\b/iu;

const TERM_PATTERNS = [
  // "net" terms first: a shorter term before them is for the cash discount.
  /(?<!\d)(\d{1,3})\s*(?:tage[n]?\s+netto|jours\s+nets?|giorni\s+netto|days\s+net)(?!\p{L})/iu,
  /(?<!\p{L})(?:netto|net)\s+(\d{1,3})\s*(?:tage[n]?|days|jours|giorni)(?!\p{L})/iu,
  /(?<!\p{L})(?:zahlbar|zahlungsfrist|zahlungsbedingungen?|zahlungskonditionen|payable|payment\s+terms?|conditions\s+de\s+paiement|délai\s+de\s+paiement|pagabile|termine\s+di\s+pagamento)(?!\p{L})[^\d\n]{0,30}?(\d{1,3})\s*(?:tage[n]?|days|jours|giorni)(?!\p{L})(?![^\n]{0,20}(?:skonto|escompte|sconto|discount))/iu,
];
const INVOICE_DATE = new RegExp(
  `(?<!\\p{L})(?:rechnungsdatum|belegdatum|datum|invoice\\s+date|date\\s+de\\s+(?:la\\s+)?facture|date|data\\s+(?:della\\s+)?fattura|data)(?!\\p{L})[^\\d\\n]{0,30}?(?:${DATE})`,
  "iu",
);

function dateOfMatch(m: RegExpMatchArray): string | null {
  return m[4]
    ? toIsoDate(Number(m[4]), Number(m[5]), Number(m[6]))
    : toIsoDate(Number(m[3]), Number(m[2]), Number(m[1]));
}

/** "30 Tage netto" counted from the invoice date; only used when no due date is printed. */
function findTermDueDate(text: string): string | null {
  let days = 0;
  for (const pattern of TERM_PATTERNS) {
    days = Number(pattern.exec(text)?.[1] ?? 0);
    if (days > 0) break;
  }
  if (days < 1 || days > 365) return null;
  const match = INVOICE_DATE.exec(text);
  const issued = match && dateOfMatch(match);
  if (!issued) return null;
  const due = new Date(`${issued}T00:00:00Z`);
  due.setUTCDate(due.getUTCDate() + days);
  return due.toISOString().slice(0, 10);
}

function findCreditorName(text: string, iban: string): string | null {
  const lines = text.split(/\r?\n/).map((l) => l.trim());
  const at = lines.findIndex(
    (l) => l !== "" && normalizeIban(l).includes(iban),
  );
  if (at < 0) return null;
  for (let i = at + 1; i < Math.min(lines.length, at + 4); i++) {
    const line = lines[i];
    if (line === "") continue;
    if (NON_NAME_LABEL.test(line) || NOT_A_NAME.test(line)) return null;
    if (/\p{L}/u.test(line) && line.length <= 70 && !/^\d/.test(line))
      return line;
    return null;
  }
  return null;
}

/**
 * Input beyond 2 million characters is ignored.
 * Best-effort extraction from plain PDF text (German, French, Italian, English).
 * Every returned value is either validated (IBAN, reference, real calendar date,
 * amount range) or explicitly heuristic (creditor name, invoice number).
 */
export function extractFromText(input: string): TextExtraction {
  const text =
    input.length > MAX_TEXT_CHARS ? input.slice(0, MAX_TEXT_CHARS) : input;
  const fields = emptyFields();

  const iban = findIban(text);
  fields.creditorIban = iban;

  const { qrr, scor } = findReferences(text);
  if (qrr && (!iban || isQrIban(iban))) {
    fields.reference = qrr;
    fields.referenceType = "QRR";
  } else if (scor) {
    fields.reference = scor;
    fields.referenceType = "SCOR";
  } else if (qrr) {
    fields.reference = qrr;
    fields.referenceType = "QRR";
  }

  const amount = findAmount(text);
  if (amount) {
    fields.amount = amount.amount;
    fields.currency = amount.currency;
  }

  fields.dueDate = findDueDate(text) ?? findTermDueDate(text);
  fields.invoiceNumber =
    INVOICE_NUMBER.exec(text)?.[1]?.replace(/[.\-/]+$/, "") ?? null;
  if (iban) fields.creditorName = findCreditorName(text, iban);

  const found =
    iban !== null ||
    fields.reference !== null ||
    fields.amount !== null ||
    fields.dueDate !== null ||
    fields.invoiceNumber !== null;
  let confidence: TextConfidence = "none";
  if (found) {
    confidence =
      iban && (fields.amount !== null || fields.reference !== null)
        ? "medium"
        : "low";
  }
  return { fields, confidence };
}
