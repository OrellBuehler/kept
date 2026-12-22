import { minor, parseAmount, type Minor } from "$lib/money";
import {
  COLUMN_WORDS,
  countDataRows,
  detectColumns,
  previewTabular,
  type DetectedColumn,
  type PreviewRow,
} from "$lib/server/importers/csv";
import {
  DELIMITERS,
  ENCODINGS,
  type CsvMappingProfile,
  type CsvMappingProfileInput,
} from "$lib/server/importers/mapping";
import { readCsv, readXlsx } from "$lib/server/importers/tabular";
import { ImportFormatError } from "$lib/server/importers/types";
import { getAccount } from "$lib/server/ledger/accounts";
import { LedgerError } from "$lib/server/ledger/errors";
import type { AccountType } from "$lib/ledger-types";
import { cachedParse } from "./cache";
import { getPendingMeta, readPending } from "./pending";
import { getCsvProfile, parseProfileSafe } from "./profiles";
import { isStatementFormat } from "./statements";

export interface MappingContext {
  pendingId: string;
  fileName: string;
  format: "csv" | "xlsx";
  account: { id: string; name: string; currency: string };
  detected: DetectedColumn[];
  /** First 20 raw rows of the file. */
  sampleRows: string[][];
  /** Rows parsed with the profile, first 50 (invalid rows carry `error`). */
  preview: PreviewRow[];
  /** The profile that produced `preview`; null when the draft is invalid. */
  profile: CsvMappingProfile | null;
  /** What the mapping form should start with (saved profile, the draft, or a guess). */
  draft: CsvMappingProfileInput;
  /** Whether the draft came from the account's saved profile. */
  saved: boolean;
  savedName: string | null;
  rowCount: number;
  /** Rows below the header row, excluding blank lines and footer rows. */
  dataRowCount: number;
  /** Validation problems of the draft, or structural problems such as a missing column. */
  errors: string[];
}

const SAMPLE_ROWS = 20;
const PREVIEW_ROWS = 50;

const DATE_PATTERNS: [RegExp, NonNullable<CsvMappingProfile["dateFormat"]>][] =
  [
    [/^\d{4}-\d{2}-\d{2}/, "YYYY-MM-DD"],
    [/^\d{1,2}\.\d{1,2}\.\d{4}/, "DD.MM.YYYY"],
    [/^\d{1,2}\.\d{1,2}\.\d{2}$/, "DD.MM.YY"],
    [/^\d{1,2}\/\d{1,2}\/\d{4}/, "DD/MM/YYYY"],
    [/^\d{8}$/, "YYYYMMDD"],
  ];

function dateFormatOf(sample: string) {
  return DATE_PATTERNS.find(([re]) => re.test(sample))?.[1];
}

/** Whether a cell is a date; eight digits only count when they name a plausible one. */
function isDate(cell: string): boolean {
  const format = dateFormatOf(cell);
  return (
    format !== undefined &&
    (format !== "YYYYMMDD" ||
      /^(19|20)\d\d(0[1-9]|1[0-2])(0[1-9]|[12]\d|3[01])$/.test(cell))
  );
}

/** A number as exports write it: grouping marks, a sign or brackets, no currency. */
const NUMBER = /^[-+(]?[\d.,'’ ]+\)?-?$/;
/** An amount that carries its currency or a debit/credit letter in the cell. */
const NUMBER_WITH_UNIT =
  /^(?:[A-Z]{3}|[€$£])?\s*[-+(]?\d[\d.,'’ ]*[.,]\d{2}\)?-?\s*(?:[A-Z]{3}|[€$£]|[SHCD])?$/;

// Header words, lower case and without accents.
const BALANCE_WORD =
  /saldo|solde|balance|kontost|^(bal|sld|sdo|stand|guthaben|disponible|disponibile|verfugbar|verfuegbar|available)$/;
const DEBIT_NAME =
  /^(belastung(en)?|lastschrift(en)?|abbuchung(en)?|soll|ausgaben?|auszahlung(en)?|(zahlungs)?ausg(a|ae)nge?|debit(s|ed)?|dr|withdrawals?|expenses?|outflows?|out|money out|paid out|retraits?|depenses?|sorties?|addebit[oi]|dare|uscit[ae]|preliev[oi])$/;
const CREDIT_NAME =
  /^(gutschrift(en)?|haben|einnahmen?|einzahlung(en)?|(zahlungs)?eing(a|ae)nge?|credit(s|ed)?|cr|deposits?|income|inflows?|in|money in|paid in|versements?|recettes?|entrees?|accredit[oi]|avere|entrat[ae]|versament[oi])$/;
const AMOUNT_WORD = /amount|betrag|montant|importo|^(amt|btr|umsatz)$/;
const BARE_AMOUNT_WORD = /^(amount|betrag|montant|importo|amt|btr)$/;
const FILLER_WORD = /^(in|en|de|du|des|a|au|votre|chf|fr|sfr|eur|usd|gbp)$/;
const DIRECTION_WORD = /^(sens|segno|vorzeichen|richtung|direction|indicator)$/;
const BILLED_WORD =
  /^(abrechnung|billing|billed|buchung|booked|gebucht|charged|settle)/;
/** Words that make a number something other than what was booked on the account. */
const OTHER_NUMBER_WORD =
  /^(original|origine|ursprung|fremd|foreign|etranger|ester[oa]|einzel|detail|gebuhr|gebuehr)|^(fx|fees?|spesen|frais|commissione?|tax|mwst|vat|tva|iva|rate|taux|tasso)$|kurs$/;
const IDENTIFIER_WORD =
  /^(nr|no|num|numero|number|id|ref|reference|referenz|riferimento|account|konto|compte|conto|iban|card|karte|carte|carta|bic|blz|clearing|code|plz|zip|qty|quantity|anzahl|menge|stuck|stueck|quantite|quantita)$|(nummer|nr)$/;

/** Words a column may use to say money in or money out: [in, out]. */
const MARKS: [string, string][] = [
  ["CRDT", "DBIT"],
  ["Credit", "Debit"],
  ["Crédit", "Débit"],
  ["CR", "DR"],
  ["C", "D"],
  ["Haben", "Soll"],
  ["H", "S"],
  ["Gutschrift", "Belastung"],
  ["Gutschrift", "Lastschrift"],
  ["Accredito", "Addebito"],
  ["Avere", "Dare"],
  ["Entrata", "Uscita"],
  ["Entrée", "Sortie"],
  ["Eingang", "Ausgang"],
  ["IN", "OUT"],
  ["+", "-"],
];
/** Upper case words the importer knows without being told (see the profile schema). */
const DEFAULT_CREDIT = ["CRDT", "CREDIT", "CR", "C"];
const DEFAULT_DEBIT = ["DBIT", "DEBIT", "DR", "D"];

type Role = "balance" | "debit" | "credit" | "amount";

interface Column {
  index: number;
  name: string;
  words: string[];
  role: Role | null;
  /** The cells of the payment rows, in file order. */
  cells: string[];
  /** Every filled cell is a number; also true for a column with none. */
  numeric: boolean;
  dateLike: boolean;
}

const isSet = (cell: string) => cell !== "";
const nonZero = (cell: string) => /[1-9]/.test(cell);
const isNegative = (cell: string) => /^[-(]|-$/.test(cell) && nonZero(cell);
const hasWord = (column: Column, pattern: RegExp) =>
  column.words.some((word) => pattern.test(word));

function headerWords(name: string): string[] {
  return name
    .toLowerCase()
    .normalize("NFD")
    .replace(/\p{M}/gu, "")
    .split(/[^\p{L}\p{N}]+/u)
    .filter(isSet);
}

function roleOf(words: string[]): Role | null {
  if (words.some((word) => BALANCE_WORD.test(word))) return "balance";
  const core = words
    .filter((w) => !FILLER_WORD.test(w) && !BARE_AMOUNT_WORD.test(w))
    .map((w) => w.replace(/s?betrag$/, ""));
  for (const text of [words.join(" "), core.join(" ")]) {
    if (DEBIT_NAME.test(text)) return "debit";
    if (CREDIT_NAME.test(text)) return "credit";
  }
  return words.some((word) => AMOUNT_WORD.test(word)) ? "amount" : null;
}

/** The columns under the first line, with the cells of the rows that are payments. */
function paymentColumns(
  rows: string[][],
  detected: DetectedColumn[],
  dateIndex: number | undefined,
): Column[] {
  const text = (row: string[], index: number) =>
    (row[index] ?? "").replace(/\s+/g, " ").trim();
  const body = rows.slice(1).filter((row) => row.some((c) => c.trim() !== ""));
  // Rows without a date are totals or notes.
  const dated =
    dateIndex === undefined
      ? []
      : body.filter((row) => isDate(text(row, dateIndex)));
  const payments = dated.length > 0 ? dated : body;
  return detected.map(({ index, name }) => {
    const cells = payments.map((row) => text(row, index));
    const filled = cells.filter(isSet);
    const words = headerWords(name);
    return {
      index,
      name,
      words,
      role: roleOf(words),
      cells,
      numeric: filled.every((c) => NUMBER.test(c) && /\d/.test(c)),
      dateLike: filled.length > 0 && filled.every(isDate),
    };
  });
}

/** The amount column by its name; undefined when there is none or several could be it. */
function namedAmount(columns: Column[], currency: string): Column | undefined {
  let pool = columns.filter(
    (c) => c.role === "amount" && !c.dateLike && !hasWord(c, OTHER_NUMBER_WORD),
  );
  const numeric = pool.filter((c) => c.numeric);
  if (numeric.length > 0) pool = numeric;
  const first = pool[0];
  if (pool.every((c) => c.cells.every((v, i) => v === first!.cells[i]))) {
    return first;
  }
  const preferences: ((c: Column) => boolean)[] = [
    (c) => hasWord(c, BILLED_WORD),
    (c) =>
      c.words.every((w) => BARE_AMOUNT_WORD.test(w) || FILLER_WORD.test(w)),
    (c) => c.words.includes(currency.toLowerCase()),
    (c) => c.cells.every(isSet),
  ];
  for (const preference of preferences) {
    const [match, ...others] = pool.filter(preference);
    if (match && others.length === 0) return match;
  }
  return undefined;
}

/** A cell in thousandths, to compare amounts with balances; null when it is not money. */
function thousandths(cell: string, decimal: "." | ","): Minor | null {
  const digits = cell
    .replace(/[^\d.,]/g, "")
    .split(decimal === "," ? "." : ",")
    .join("")
    .replace(",", ".");
  if (!/^\d{1,12}(\.\d{1,3})?$/.test(digits)) return null;
  const value = parseAmount(digits, 3);
  return isNegative(cell) ? minor(-value) : value;
}

/**
 * Whether `balance` moves from one filled row to the next by what `amount` adds
 * up to in between, with the oldest or the newest payment first.
 */
function runsAs(balance: (Minor | null)[], amount: (Minor | null)[]): boolean {
  const filled = balance.flatMap((value, row) =>
    value === null ? [] : [{ value, row }],
  );
  const sum = (from: number, to: number) =>
    Math.abs(amount.slice(from, to).reduce<number>((t, v) => t + (v ?? 0), 0));
  let links = 0;
  let oldestFirst = 0;
  let newestFirst = 0;
  for (let k = 1; k < filled.length; k++) {
    const a = filled[k - 1]!;
    const b = filled[k]!;
    const change = Math.abs(b.value - a.value);
    const forward = sum(a.row + 1, b.row + 1);
    const backward = sum(a.row, b.row);
    if (change === 0 && forward === 0 && backward === 0) continue;
    links++;
    if (change === forward) oldestFirst++;
    if (change === backward) newestFirst++;
  }
  return (
    links > 0 && Math.max(oldestFirst, newestFirst) >= Math.ceil(links * 0.8)
  );
}

/**
 * The columns that could hold the amount: money under a name that says nothing
 * (and `lone`, when given), without those that run as the balance of another
 * column of money.
 */
function amountCandidates(
  columns: Column[],
  decimal: "." | ",",
  lone?: Column,
): Column[] {
  const money = columns.flatMap((column) => {
    const filled = column.cells.filter(isSet);
    // Plain whole numbers that are long, or named like one, are ids.
    const ids = filled.every(
      (c) =>
        /^\d+$/.test(c) && (c.length >= 7 || hasWord(column, IDENTIFIER_WORD)),
    );
    if (!column.numeric || column.dateLike || ids) return [];
    const values = column.cells.map((c) => thousandths(c, decimal));
    // Exchange rates and the like have more decimals than money.
    if (values.some((v, i) => v === null && column.cells[i] !== "")) return [];
    return [{ column, values }];
  });
  return money
    .filter(
      ({ column }) =>
        column === lone ||
        (column.role === null && !hasWord(column, OTHER_NUMBER_WORD)),
    )
    .filter(
      (b) =>
        !money.some(
          (a) =>
            a !== b &&
            runsAs(b.values, a.values) &&
            !runsAs(a.values, b.values),
        ),
    )
    .map(({ column }) => column);
}

/**
 * The amount column of a file whose names do not say: the only candidate, and
 * filled on every payment.
 */
function unnamedAmount(
  columns: Column[],
  decimal: "." | ",",
): Column | undefined {
  const [only, ...others] = amountCandidates(columns, decimal);
  if (!only || others.length > 0 || !only.cells.every(isSet)) return undefined;
  // Unsigned, next to a column with nothing in it: that may be its other half.
  const halfOfAPair =
    !only.cells.some(isNegative) &&
    columns.some(
      (c) => c.name !== `Column ${c.index + 1}` && !c.cells.some(isSet),
    );
  if (halfOfAPair) return undefined;
  const amountsAsText = columns.some(
    (c) => !c.numeric && c.cells.some((v) => NUMBER_WITH_UNIT.test(v)),
  );
  return amountsAsText ? undefined : only;
}

interface Split {
  credit?: Column;
  debit?: Column;
}

/**
 * Money out and money in as two columns. At most one of them holds a value per
 * payment, and money in is never negative (the importer drops the sign).
 */
function splitColumns(columns: Column[]): { named: number; split?: Split } {
  const named = columns.filter(
    (c) =>
      (c.role === "debit" || c.role === "credit") &&
      c.numeric &&
      !c.dateLike &&
      !hasWord(c, OTHER_NUMBER_WORD),
  );
  const [debit, ...moreDebits] = named.filter((c) => c.role === "debit");
  const [credit, ...moreCredits] = named.filter((c) => c.role === "credit");
  const fits =
    moreDebits.length === 0 &&
    moreCredits.length === 0 &&
    !credit?.cells.some(isNegative) &&
    (credit && debit
      ? credit.cells.every((v, i) => !(nonZero(v) && nonZero(debit.cells[i]!)))
      : // Alone, it must be filled on every payment: a gap means it has a partner.
        (credit ?? debit)?.cells.every(isSet) === true);
  return {
    named: named.length,
    ...(fits ? { split: { credit, debit } } : {}),
  };
}

interface Marker {
  column: Column;
  /** Only when the file uses words the importer does not know by itself. */
  values?: { credit: string[]; debit: string[] };
}

const sameWord = (a: string, b: string) => a.toUpperCase() === b.toUpperCase();
const markedIn = (value: string) => MARKS.find(([w]) => sameWord(w, value));
const markedOut = (value: string) => MARKS.find(([, w]) => sameWord(w, value));

/** The column that says whether an amount is money in or money out, when the sign does not. */
function findMarker(columns: Column[], amount: Column): Marker | undefined {
  const signed = amount.cells.some(isNegative);
  for (const column of columns) {
    if (column === amount || column.numeric || !column.cells.every(isSet)) {
      continue;
    }
    const values = [...new Set(column.cells)];
    const saysDirection =
      hasWord(column, DIRECTION_WORD) ||
      (column.words.some((w) => DEBIT_NAME.test(w) || /^[ds]$/.test(w)) &&
        column.words.some((w) => CREDIT_NAME.test(w) || /^[ch]$/.test(w)));
    if (!values.every((v) => markedIn(v) || markedOut(v))) {
      // The name is clear and the words are not: the preview asks for them.
      if (saysDirection && values.length <= 3 && !signed) return { column };
      continue;
    }
    const credit = values.filter(markedIn);
    const debit = values.filter(markedOut);
    const bothSides = credit.length > 0 && debit.length > 0;
    if (!saysDirection && !bothSides && values.some((v) => v.length < 3)) {
      continue;
    }
    // Signed amounts whose money out is already negative need no marker.
    const out = amount.cells.filter((_, i) => markedOut(column.cells[i]!));
    const plus = out.filter((v) => nonZero(v) && !isNegative(v)).length;
    const minus = out.filter(isNegative).length;
    if (plus > 0 ? plus < minus : minus > 0 || signed) continue;

    const known =
      credit.every((v) => DEFAULT_CREDIT.includes(v.toUpperCase())) &&
      debit.every((v) => DEFAULT_DEBIT.includes(v.toUpperCase()));
    if (known) return { column };
    return {
      column,
      values: {
        credit: credit.length > 0 ? credit : [markedOut(debit[0]!)![0]],
        debit: debit.length > 0 ? debit : [markedIn(credit[0]!)![1]],
      },
    };
  }
  return undefined;
}

/** Whether most filled cells of a column are amounts without a minus sign. */
function mostlyPositive(rows: string[][], column: number): boolean {
  let positive = 0;
  let negative = 0;
  for (const row of rows.slice(1)) {
    const cell = (row[column] ?? "").trim();
    if (!/\d/.test(cell)) continue;
    if (/^[-(]|-$/.test(cell)) negative += 1;
    else positive += 1;
  }
  return positive > negative;
}

/**
 * A first guess: first date-like column, then the amount as one column, one
 * column plus a money in/out marker, or a money out / money in pair. A running
 * balance is never the amount. What cannot be told is left unset, so the user
 * is asked. Card statements list purchases as positive amounts, so for a credit
 * card account whose file is mostly positive the sign is inverted: money spent
 * leaves the account.
 */
export function guessProfile(
  rows: string[][],
  currency: string,
  accountType?: AccountType,
): CsvMappingProfileInput {
  const columns = detectColumns(rows, 1);
  const dateColumn = columns.find(
    (c) => c.samples.length > 0 && dateFormatOf(c.samples[0]!),
  );
  const payments = paymentColumns(rows, columns, dateColumn?.index);
  const numbers = payments.filter((c) => c.numeric && !c.dateLike);
  const commaDecimals = (cells: string[]) =>
    cells.some((v) => /,\d{1,2}\)?-?$/.test(v));

  let amount = namedAmount(payments, currency);
  const decimal = commaDecimals(
    [...numbers, ...(amount ? [amount] : [])].flatMap((c) => c.cells),
  )
    ? ","
    : ".";
  const { named, split: pair } = splitColumns(payments);
  const both = pair?.credit && pair.debit ? pair : undefined;
  const signedAmount =
    amount !== undefined &&
    amount.cells.every(isSet) &&
    amount.cells.some(isNegative);
  let split: Split | undefined;
  if (both && !signedAmount) {
    if (!amount) split = both;
    else if ([both.credit!, both.debit!].some((c) => c.cells.some(nonZero))) {
      // Both readings must say the same, or it is not clear which is meant.
      const size = (cell: string) => Math.abs(thousandths(cell, decimal) ?? 0);
      const agrees = amount.cells.every(
        (v, i) =>
          v === "" ||
          size(v) ===
            size(both.credit!.cells[i]!) + size(both.debit!.cells[i]!),
      );
      if (agrees) split = both;
      else amount = undefined;
    }
  }
  const hasAmountName = payments.some(
    (c) => c.role === "amount" && !hasWord(c, OTHER_NUMBER_WORD),
  );
  if (!split && !hasAmountName) {
    const lone = pair?.credit ?? pair?.debit;
    if (named === 0) amount = unnamedAmount(payments, decimal);
    else if (!both && lone) {
      // Alone, it must be the only money in the file that a balance does not explain.
      const [only, ...others] = amountCandidates(payments, decimal, lone);
      if (only === lone && others.length === 0) split = pair;
    }
  }
  // The importer finds a column by its name, so a second one of that name cannot be chosen.
  const reachable = (c: Column | undefined) =>
    c !== undefined && payments.findIndex((o) => o.name === c.name) === c.index;
  if (split) {
    amount = undefined;
    if ([split.credit, split.debit].some((c) => c && !reachable(c))) {
      split = undefined;
    }
  } else if (!reachable(amount)) {
    amount = undefined;
  }
  const marker = amount && findMarker(payments.filter(reachable), amount);
  const amountColumns = [amount, split?.credit, split?.debit].filter(
    (c) => c !== undefined,
  );
  const taken = [
    dateColumn?.index,
    marker?.column.index,
    ...amountColumns.map((c) => c.index),
  ];

  const descriptionColumn = columns.find(
    (c) =>
      !taken.includes(c.index) &&
      !/date|datum|valuta|amount|betrag|credit|debit|saldo|balance/i.test(
        c.name,
      ) &&
      /descr|text|purpose|memo|details|verwendung|mitteilung/i.test(c.name),
  );
  taken.push(descriptionColumn?.index);
  const currencyColumn = columns.find(
    (c) =>
      !taken.includes(c.index) &&
      /^(currency|w(ä|ae?)hrung|devise|monnaie|valuta|ccy)$/i.test(
        c.name.trim(),
      ) &&
      c.samples.length > 0 &&
      c.samples.every((s) => /^[A-Za-z]{3}$/.test(s)),
  );
  const counterpartyColumn = columns.find(
    (c) =>
      !taken.includes(c.index) &&
      c !== currencyColumn &&
      /merchant|counterparty|payee|h(ä|ae?)ndler|empf(ä|ae?)nger|auftraggeber|beg(ü|ue?)nstigte/i.test(
        c.name,
      ),
  );
  const invertSign =
    accountType === "credit_card" &&
    amount !== undefined &&
    !marker &&
    mostlyPositive(rows, amount.index);
  const amountSamples = (
    amountColumns.length > 0 ? amountColumns : numbers
  ).flatMap((c) => c.cells);
  const decimalComma = commaDecimals(amountSamples);
  const thousands = amountSamples.some((s) => s.includes("'"))
    ? "'"
    : decimalComma && amountSamples.some((s) => /\d\.\d{3}/.test(s))
      ? "."
      : "";
  return {
    delimiter: "auto",
    encoding: "auto",
    headerRow: 1,
    dateFormat:
      (dateColumn && dateFormatOf(dateColumn.samples[0]!)) || "YYYY-MM-DD",
    decimalSeparator: decimalComma ? "," : ".",
    thousandsSeparator: thousands,
    amountMode: split ? "split" : marker ? "single_with_indicator" : "single",
    ...(invertSign ? { invertSign: true } : {}),
    ...(marker?.values
      ? {
          indicatorCreditValues: marker.values.credit,
          indicatorDebitValues: marker.values.debit,
        }
      : {}),
    defaultCurrency: currency,
    columns: {
      bookingDate: dateColumn?.name ?? "",
      ...(amount ? { amount: amount.name } : {}),
      ...(split?.credit ? { credit: split.credit.name } : {}),
      ...(split?.debit ? { debit: split.debit.name } : {}),
      ...(marker ? { indicator: marker.column.name } : {}),
      ...(descriptionColumn ? { description: descriptionColumn.name } : {}),
      ...(currencyColumn ? { currency: currencyColumn.name } : {}),
      ...(counterpartyColumn
        ? { counterpartyName: counterpartyColumn.name }
        : {}),
    },
  } as CsvMappingProfileInput;
}

/**
 * A profile issue reads "columns.amount: …"; the person setting up the file
 * knows no field names.
 */
function plainIssue(issue: string): string {
  const match = /^([\w.]+): (.*)$/s.exec(issue);
  if (!match) return issue;
  const [, path = "", message = ""] = match;
  if (path === "thousandsSeparator") return message;
  if (path === "defaultCurrency") return "Choose the currency of this file.";
  if (path === "columns") return "Choose the columns for the date and amount.";
  const [group, key = ""] = path.split(".");
  if (group !== "columns" || !(key in COLUMN_WORDS)) {
    return "Some settings for reading this file are not valid. Check them under Advanced.";
  }
  const words = COLUMN_WORDS[key as keyof typeof COLUMN_WORDS];
  if (message.includes("by name")) {
    return `This file is read without column names, so choose the column for ${words} by its position.`;
  }
  if (message.includes("together")) {
    return "Choose both the original amount and the original currency, or neither.";
  }
  if (message.includes("and/or")) {
    return "Choose a column for money in or money out.";
  }
  return `Choose a column for ${words}.`;
}

function pick<T extends readonly string[]>(
  options: T,
  value: unknown,
): T[number] | undefined {
  return typeof value === "string" &&
    (options as readonly string[]).includes(value)
    ? (value as T[number])
    : undefined;
}

function plainObject(value: unknown): Record<string, unknown> | null {
  return typeof value === "object" && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : null;
}

/**
 * Everything the mapping page needs: detected columns, raw sample rows and a
 * row-by-row preview of the draft (or saved) profile. `draftProfile` is
 * untrusted input and is validated here; an invalid draft yields
 * `profile: null`, `preview: []` and `errors`.
 */
export async function mappingContext(
  userId: string,
  pendingId: string,
  draftProfile?: unknown,
): Promise<MappingContext> {
  const meta = await getPendingMeta(userId, pendingId);
  const readBytes = async () => (await readPending(userId, pendingId)).bytes;
  if (isStatementFormat(meta.format)) {
    throw new LedgerError(
      "invalid",
      "Statement files (camt, MT940) need no column mapping.",
      "profile",
    );
  }
  const account = await getAccount(userId, meta.accountId);
  const saved = await getCsvProfile(userId, account.id);

  const draftObject =
    draftProfile === undefined ? null : plainObject(draftProfile);
  const errors: string[] = [];
  if (draftProfile !== undefined && draftObject === null) {
    errors.push("The profile must be an object.");
  }
  const source: Record<string, unknown> | null =
    draftObject ??
    (saved ? (saved.profile as unknown as Record<string, unknown>) : null);

  const delimiter = pick(DELIMITERS, source?.delimiter) ?? "auto";
  const encoding = pick(ENCODINGS, source?.encoding) ?? "auto";
  const decimalSeparator = source?.decimalSeparator === "," ? "," : ".";

  let rows: string[][] = [];
  try {
    rows =
      meta.format === "xlsx"
        ? await cachedParse(meta, `xlsx:${decimalSeparator}`, async () =>
            readXlsx(await readBytes(), { decimalSeparator }),
          )
        : await cachedParse(meta, `csv:${delimiter}:${encoding}`, async () =>
            readCsv(await readBytes(), { delimiter, encoding }),
          );
  } catch (err) {
    if (!(err instanceof ImportFormatError)) throw err;
    errors.push(err.message);
  }

  const draft: CsvMappingProfileInput =
    (source as CsvMappingProfileInput | null) ??
    guessProfile(rows, account.currency, account.type);

  let profile: CsvMappingProfile | null = null;
  let preview: PreviewRow[] = [];
  if (errors.length === 0) {
    const parsed = parseProfileSafe(draft);
    if (parsed.ok) {
      try {
        preview = previewTabular(rows, parsed.profile, { limit: PREVIEW_ROWS });
        profile = parsed.profile;
      } catch (err) {
        if (!(err instanceof ImportFormatError)) throw err;
        errors.push(err.message);
      }
    } else if (source !== null) {
      errors.push(...new Set(parsed.issues.map(plainIssue)));
    }
  }

  const headerRow = Number.isInteger(source?.headerRow)
    ? (source!.headerRow as number)
    : 1;
  return {
    pendingId: meta.id,
    fileName: meta.fileName,
    format: meta.format,
    account: { id: account.id, name: account.name, currency: account.currency },
    detected: detectColumns(rows, Math.max(0, headerRow)),
    sampleRows: rows.slice(0, SAMPLE_ROWS),
    preview,
    profile,
    draft,
    saved: draftObject === null && saved !== null,
    savedName: saved?.name ?? null,
    rowCount: rows.length,
    dataRowCount: countDataRows(
      rows,
      Math.max(0, headerRow),
      Number.isInteger(source?.skipFooterRows) &&
        (source!.skipFooterRows as number) > 0
        ? (source!.skipFooterRows as number)
        : 0,
    ),
    errors,
  };
}
