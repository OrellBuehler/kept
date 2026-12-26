import { normalizeIban } from "$lib/iban";
import { isValidQrr, isValidScor, normalizeReference } from "$lib/references";
import {
  GENERIC_WORDS,
  LINK_WINDOW_DAYS,
  daysApart,
} from "$lib/server/transfers/plan";

/**
 * Which rows of a statement are payments the user already added by hand (or
 * an app logged for them). Pure: no database access.
 */

/** Statement and typed date may lie this far apart when nothing else ties the two together. */
const UNRELATED_WINDOW_DAYS = 3;

interface PaymentText {
  bookingDate: string;
  amount: number;
  counterpartyName: string | null;
  counterpartyIban: string | null;
  description: string | null;
  reference: string | null;
}

export interface StatementRow extends PaymentText {
  key: string;
  valueDate: string | null;
}

export interface ManualRow extends PaymentText {
  id: string;
}

interface Pair {
  row: StatementRow;
  manual: ManualRow;
  /** How much ties the two together: shared words, or infinite for the same reference or IBAN. */
  likeness: number;
  distance: number;
}

/** Company forms and card boilerplate, on top of the words common in transfers. */
const COMMON_WORDS = new Set([
  "gmbh",
  "sagl",
  "sarl",
  "ltd",
  "inc",
  "und",
  "the",
  "and",
  "der",
  "die",
  "das",
  "les",
  "des",
  "von",
  "vom",
  "card",
  "karte",
  "carte",
  "carta",
  "uberweisung",
  "kauf",
  "einkauf",
  "achat",
  "acquisto",
  "purchase",
  "kartenzahlung",
  "debitkarte",
  "kreditkarte",
  "visa",
  "mastercard",
  "maestro",
  "twint",
  "apple",
  "google",
  "pay",
]);

/** Lower case, without accents, and with ae/oe/ue read as the umlaut a bank could not print. */
export function nameWords(...texts: (string | null)[]): Set<string> {
  const out = new Set<string>();
  const plain = texts
    .filter((t) => t !== null)
    .join(" ")
    .normalize("NFD")
    .replace(/[\p{M}'’]/gu, "")
    .toLowerCase()
    .replaceAll("ß", "ss");
  for (const word of plain.split(/[^\p{L}\p{N}]+/u)) {
    // Short numbers are branches, terminals and card endings.
    if (word.length < 3 || (/^\d+$/.test(word) && word.length < 6)) continue;
    if (GENERIC_WORDS.has(word) || COMMON_WORDS.has(word)) continue;
    out.add(word.replace(/([aou])e/g, "$1"));
  }
  return out;
}

/** Banks cut and join names ("COOPPRONTO", "MCDONALDS"), so a longer word may contain the other. */
function sameWord(a: string, b: string): boolean {
  if (a === b) return true;
  const [short, long] = a.length < b.length ? [a, b] : [b, a];
  return short.length >= 4 && long.includes(short);
}

export function sharedWords(
  a: ReadonlySet<string>,
  b: ReadonlySet<string>,
): number {
  let n = 0;
  for (const word of a) {
    if ([...b].some((other) => sameWord(word, other))) n += 1;
  }
  return n;
}

const isStructured = (reference: string): boolean =>
  isValidQrr(reference) || isValidScor(reference);

/** Null when an IBAN or a structured reference shows they are different payments. */
function likenessOf(
  row: StatementRow,
  rowWords: ReadonlySet<string>,
  manual: ManualRow,
  manualWords: ReadonlySet<string>,
): number | null {
  if (row.reference !== null && manual.reference !== null) {
    if (
      normalizeReference(row.reference) === normalizeReference(manual.reference)
    ) {
      return Infinity;
    }
    if (isStructured(row.reference) && isStructured(manual.reference)) {
      return null;
    }
  }
  if (row.counterpartyIban !== null && manual.counterpartyIban !== null) {
    return normalizeIban(row.counterpartyIban) ===
      normalizeIban(manual.counterpartyIban)
      ? Infinity
      : null;
  }
  return sharedWords(manualWords, rowWords);
}

function possiblePairs(
  rows: readonly StatementRow[],
  manuals: readonly ManualRow[],
): Pair[] {
  const byAmount = new Map<
    number,
    { manual: ManualRow; words: Set<string> }[]
  >();
  for (const manual of manuals) {
    const entry = {
      manual,
      words: nameWords(manual.counterpartyName, manual.description),
    };
    const same = byAmount.get(manual.amount);
    if (same) same.push(entry);
    else byAmount.set(manual.amount, [entry]);
  }
  const pairs: Pair[] = [];
  for (const row of rows) {
    const candidates = byAmount.get(row.amount);
    if (!candidates) continue;
    const rowWords = nameWords(row.counterpartyName, row.description);
    for (const { manual, words } of candidates) {
      // A card payment is booked days later; its value date is often the day in the shop.
      const distance = Math.min(
        daysApart(row.bookingDate, manual.bookingDate),
        row.valueDate === null
          ? Infinity
          : daysApart(row.valueDate, manual.bookingDate),
      );
      if (distance > LINK_WINDOW_DAYS) continue;
      const likeness = likenessOf(row, rowWords, manual, words);
      if (likeness === null) continue;
      if (likeness === 0 && distance > UNRELATED_WINDOW_DAYS) continue;
      pairs.push({ row, manual, likeness, distance });
    }
  }
  return pairs;
}

const byMatch = (a: Pair, b: Pair): number =>
  (a.likeness === b.likeness ? 0 : b.likeness - a.likeness) ||
  a.distance - b.distance ||
  a.manual.bookingDate.localeCompare(b.manual.bookingDate) ||
  a.row.key.localeCompare(b.row.key) ||
  a.manual.id.localeCompare(b.manual.id);

/**
 * Row key -> id of the payment added by hand that the row stands for: the same
 * amount within a few days, one to one. Shared words, the same IBAN or the same
 * reference decide first, then the closest date. Names may differ entirely
 * (a brand and the company behind it, "Lunch" and a restaurant); such a pair
 * has to be closer in time.
 */
export function matchManual(
  rows: readonly StatementRow[],
  manuals: readonly ManualRow[],
): Map<string, string> {
  const pairs = possiblePairs(rows, manuals).sort(byMatch);
  const byManual = new Map<string, Pair>();
  const byRow = new Map<string, Pair>();
  const take = (pair: Pair) => {
    byManual.set(pair.manual.id, pair);
    byRow.set(pair.row.key, pair);
  };
  const options = new Map<string, Pair[]>();
  for (const pair of pairs) {
    const own = options.get(pair.manual.id);
    if (own) own.push(pair);
    else options.set(pair.manual.id, [pair]);
    if (byManual.has(pair.manual.id) || byRow.has(pair.row.key)) continue;
    take(pair);
  }

  // A run of equal payments, such as a coffee every day that is booked two days
  // later, pairs up by date and leaves some at both ends. Moving the others
  // along makes room for them, but never to a row that fits them less well.
  const place = (
    manualId: string,
    minLikeness: number,
    tried: Set<string>,
  ): boolean => {
    for (const pair of options.get(manualId) ?? []) {
      if (pair.likeness < minLikeness || tried.has(pair.row.key)) continue;
      tried.add(pair.row.key);
      const holder = byRow.get(pair.row.key);
      if (!holder || place(holder.manual.id, holder.likeness, tried)) {
        take(pair);
        return true;
      }
    }
    return false;
  };
  for (const id of options.keys()) {
    if (!byManual.has(id)) place(id, 0, new Set());
  }
  return new Map([...byRow].map(([key, pair]) => [key, pair.manual.id]));
}
