import { CADENCE_PER_YEAR, type Cadence } from "$lib/recurring-types";
import { normalizeIban } from "$lib/iban";
import { minor, type Minor } from "$lib/money";
import { addDays, addMonths, daysBetween } from "$lib/server/dashboard/dates";

export interface DetectInput {
  bookingDate: string;
  amount: Minor;
  currency: string;
  counterpartyName: string | null;
  counterpartyIban: string | null;
  description: string | null;
  reversal: boolean;
}

export interface DetectedSeries {
  /** Payee identity + currency + direction; stable across runs. */
  key: string;
  name: string;
  counterpartyIban: string | null;
  cadence: Cadence;
  currency: string;
  /**
   * Signed: negative for payments, positive for income. What the series pays
   * now: `lastAmount`, except for income after a single jumped payment.
   */
  amount: Minor;
  firstDate: string;
  lastDate: string;
  lastAmount: Minor;
  /** What `lastAmount` is compared with to report a price change. */
  previousAmount: Minor;
  occurrences: number;
}

interface CadenceRule {
  /** Average days between occurrences. */
  days: number;
  /** Allowed deviation of a gap, in days, per cadence step. */
  tolerance: number;
  /** Occurrences needed before a series is suggested. */
  minOccurrences: number;
}

const RULES: Record<Cadence, CadenceRule> = {
  weekly: { days: 7, tolerance: 2, minOccurrences: 4 },
  monthly: { days: 30.44, tolerance: 5, minOccurrences: 3 },
  quarterly: { days: 91.31, tolerance: 8, minOccurrences: 3 },
  yearly: { days: 365.25, tolerance: 12, minOccurrences: 2 },
};

/** Days a payment can be early or late and still be the expected one. */
export function cadenceTolerance(cadence: Cadence): number {
  return RULES[cadence].tolerance;
}

/** A gap of up to this many cadence steps still fits (MAX_STEPS - 1 skipped payments). */
const MAX_STEPS = 3;
/** Share of gaps that must match the cadence (a missed payment still matches). */
const MIN_FIT = 0.75;
/** Share of gaps that must be exactly one cadence step. */
const MIN_EXACT = 0.5;
/** Amounts within this fraction of each other are the same price. */
const AMOUNT_TOLERANCE = 0.25;
/**
 * A payment on the expected date is still the series at up to this factor more
 * or less: an introductory price ending or a larger plan often costs two to two
 * and a half times as much; far beyond that it is more likely something else.
 */
const MAX_PRICE_JUMP = 3;
/** A payment and an opposite one of the same size within this many days cancel out. */
const REFUND_WINDOW_DAYS = 45;
/** A price change smaller than this fraction of the previous amount is noise. */
const PRICE_CHANGE_THRESHOLD = 0.01;

function words(text: string): string {
  return text
    .normalize("NFD")
    .replace(/[̀-ͯ]/g, "")
    .toLowerCase()
    .split(/[^a-z0-9]+/)
    .filter((w) => w !== "" && !/^\d+$/.test(w))
    .join(" ");
}

/** Identity of the payee: IBAN, else counterparty name, else the description. */
export function counterpartyKey(
  t: Pick<DetectInput, "counterpartyIban" | "counterpartyName" | "description">,
): string | null {
  const iban = t.counterpartyIban ? normalizeIban(t.counterpartyIban) : "";
  if (iban) return `iban:${iban}`;
  const name = t.counterpartyName ? words(t.counterpartyName) : "";
  if (name) return `name:${name}`;
  const description = t.description ? words(t.description) : "";
  return description ? `desc:${description}` : null;
}

/** The `key` of the series a payment can belong to; null without a payee. */
export function seriesKey(
  t: Pick<
    DetectInput,
    | "amount"
    | "currency"
    | "counterpartyIban"
    | "counterpartyName"
    | "description"
  >,
): string | null {
  const payee = counterpartyKey(t);
  return payee === null
    ? null
    : `${payee}|${t.currency}|${t.amount < 0 ? "out" : "in"}`;
}

function median(values: number[]): number {
  const sorted = [...values].sort((a, b) => a - b);
  const mid = Math.floor(sorted.length / 2);
  return sorted.length % 2
    ? sorted[mid]!
    : (sorted[mid - 1]! + sorted[mid]!) / 2;
}

/**
 * Drops payments that were cancelled: reversal rows, and refunds that match an
 * earlier payment of the same size in the opposite direction.
 */
function cancelOut(rows: DetectInput[]): DetectInput[] {
  const sorted = [...rows].sort((a, b) =>
    a.bookingDate.localeCompare(b.bookingDate),
  );
  const gone = new Set<DetectInput>();
  sorted.forEach((later, i) => {
    if (gone.has(later)) return;
    for (let j = i - 1; j >= 0; j--) {
      const earlier = sorted[j]!;
      const age = daysBetween(earlier.bookingDate, later.bookingDate);
      if (age > REFUND_WINDOW_DAYS) break;
      if (gone.has(earlier)) continue;
      if (earlier.amount === -later.amount) {
        gone.add(earlier);
        gone.add(later);
        return;
      }
    }
  });
  return sorted.filter((t) => !gone.has(t) && !t.reversal);
}

/**
 * One payment per cycle: of two less than half a cycle apart, the one further
 * from the usual amount or the expected date is an extra, such as a 13th salary
 * paid on its own.
 */
function onePerCycle(payments: DetectInput[], cadence: Cadence): DetectInput[] {
  const out: DetectInput[] = [];
  for (const t of payments) {
    const taken = out[out.length - 1];
    if (
      !taken ||
      daysBetween(taken.bookingDate, t.bookingDate) >= RULES[cadence].days / 2
    ) {
      out.push(t);
      continue;
    }
    const before = out.slice(-4, -1);
    if (before.length === 0) continue;
    const usual = median(before.map((b) => b.amount));
    const due = occurrenceAfter(
      before[before.length - 1]!.bookingDate,
      cadence,
      1,
    );
    const closer =
      Math.abs(t.amount - usual) - Math.abs(taken.amount - usual) ||
      Math.abs(daysBetween(due, t.bookingDate)) -
        Math.abs(daysBetween(due, taken.bookingDate));
    if (closer < 0) out[out.length - 1] = t;
  }
  return out;
}

/** `extras`: up to one more payment per three cycles does not disturb the rhythm. */
function fitCadence(payments: DetectInput[], extras: boolean): Cadence | null {
  let best: { cadence: Cadence; exact: number } | null = null;
  for (const cadence of Object.keys(RULES) as Cadence[]) {
    const rule = RULES[cadence];
    let own = payments;
    if (extras) {
      const regular = onePerCycle(payments, cadence);
      if ((payments.length - regular.length) * 3 <= regular.length) {
        own = regular;
      }
    }
    if (own.length < rule.minOccurrences) continue;
    const gaps = own
      .slice(1)
      .map((t, i) => daysBetween(own[i]!.bookingDate, t.bookingDate));
    const maxSteps = cadence === "yearly" ? 1 : MAX_STEPS;
    let fits = 0;
    let exact = 0;
    for (const gap of gaps) {
      const steps = Math.round(gap / rule.days);
      if (steps < 1 || steps > maxSteps) continue;
      if (Math.abs(gap - steps * rule.days) > rule.tolerance * steps) continue;
      fits++;
      if (steps === 1) exact++;
    }
    if (fits / gaps.length < MIN_FIT || exact / gaps.length < MIN_EXACT) {
      continue;
    }
    if (!best || exact > best.exact) best = { cadence, exact };
  }
  return best?.cadence ?? null;
}

function samePrice(a: DetectInput, b: DetectInput): boolean {
  const price = Math.abs(a.amount);
  return Math.abs(Math.abs(b.amount) - price) <= price * AMOUNT_TOLERANCE;
}

/** Whether `next` is at an established price: the level's, or twice in a row. */
function settles(
  level: DetectInput,
  previous: DetectInput,
  next: DetectInput,
): boolean {
  return samePrice(level, next) || samePrice(previous, next);
}

/**
 * Adds to `core`, the payments at one price, those that continue its rhythm at
 * another one. Walking both ways from the first core payment, a slot without a
 * core payment takes a payment dated within the cadence's tolerance of it. A
 * changed price is only taken on the very next slot after a payment at an
 * established price seen at least twice, and has to be paid again before the
 * series goes on from it, so unrelated purchases cannot keep it alive.
 */
function followPriceChanges(
  core: DetectInput[],
  side: DetectInput[],
  cadence: Cadence,
): DetectInput[] {
  const { tolerance } = RULES[cadence];
  const maxSteps = cadence === "yearly" ? 1 : MAX_STEPS;
  const series = new Set(core);

  const walk = (direction: 1 | -1, ahead: DetectInput[]) => {
    let previous: DetectInput | undefined = core[0]!;
    let level = core[0]!;
    while (previous) {
      const from: DetectInput = previous;
      const known = [...series].filter((t) => samePrice(level, t)).length;
      previous = undefined;
      for (let step = 1; step <= maxSteps && !previous; step++) {
        const due = occurrenceAfter(
          from.bookingDate,
          cadence,
          direction * step,
        );
        const off = (t: DetectInput) => daysBetween(due, t.bookingDate);
        if (ahead[0] && direction * off(ahead[0]) <= tolerance) break;
        previous = side
          .filter((t) => {
            if (series.has(t) || Math.abs(off(t)) > tolerance) return false;
            if (samePrice(level, t)) return true;
            if (step > 1) return false;
            if (samePrice(from, t)) return true;
            const factor = t.amount / level.amount;
            return (
              samePrice(level, from) &&
              known >= 2 &&
              factor <= MAX_PRICE_JUMP &&
              factor >= 1 / MAX_PRICE_JUMP
            );
          })
          .sort(
            (a, b) =>
              Math.abs(a.amount - level.amount) -
                Math.abs(b.amount - level.amount) ||
              Math.abs(off(a)) - Math.abs(off(b)),
          )[0];
      }
      if (previous) series.add(previous);
      else previous = ahead.shift();
      if (previous && settles(level, from, previous)) level = previous;
    }
  };
  walk(1, core.slice(1));
  walk(-1, []);
  return side.filter((t) => series.has(t));
}

interface Fit {
  cadence: Cadence;
  payments: DetectInput[];
}

/** The series made of the payments at about `price` and those that continue them. */
function seriesAt(side: DetectInput[], price: number): Fit | null {
  const core = side.filter(
    (t) => Math.abs(Math.abs(t.amount) - price) <= price * AMOUNT_TOLERANCE,
  );
  const cadence = fitCadence(core, side[0]!.amount > 0);
  if (!cadence) return null;
  return { cadence, payments: followPriceChanges(core, side, cadence) };
}

/**
 * The series around the median amount. When a price change left no rhythm
 * there, the latest price is tried too, but only counts when the series then
 * explains most of the payee's payments.
 */
function findSeries(side: DetectInput[]): Fit | null {
  const usual = seriesAt(side, median(side.map((t) => Math.abs(t.amount))));
  if (usual) return usual;
  const latest = seriesAt(side, Math.abs(side[side.length - 1]!.amount));
  return latest && latest.payments.length >= side.length * MIN_FIT
    ? latest
    : null;
}

/**
 * What a series pays now. For money out that is simply the latest payment,
 * compared with the usual price when the one before it was a single jump.
 * Income keeps its usual amount after a single jumped one (13th salary, bonus,
 * unpaid leave) until a second in a row shows that it is the new level.
 */
function standing(payments: DetectInput[]) {
  const latest = payments[payments.length - 1]!;
  let level = payments[0]!;
  let before = level;
  for (let i = 1; i < payments.length; i++) {
    const t = payments[i]!;
    if (settles(level, payments[i - 1]!, t)) {
      before = level;
      level = t;
    }
  }
  if (latest.amount < 0) {
    const previous = payments[payments.length - 2]!;
    return {
      latest,
      amount: latest.amount,
      previousAmount:
        level === latest && samePrice(before, latest)
          ? before.amount
          : previous.amount,
    };
  }
  return {
    latest,
    amount: level.amount,
    previousAmount: latest === level ? before.amount : latest.amount,
  };
}

/**
 * Finds regular payments. Transactions are grouped by payee (IBAN, else name,
 * else description), currency and direction. Refunds and reversals cancel the
 * payment they belong to. The payments at about the usual amount must follow a
 * weekly, monthly, quarterly or yearly rhythm (skipped occurrences are
 * tolerated); other amounts belong to the series only where they continue that
 * rhythm, as after a price change.
 */
export function detectSeries(transactions: DetectInput[]): DetectedSeries[] {
  const groups = new Map<string, DetectInput[]>();
  for (const t of transactions) {
    const payee = counterpartyKey(t);
    if (payee === null || t.amount === 0) continue;
    const bucket = `${payee}|${t.currency}`;
    const list = groups.get(bucket);
    if (list) list.push(t);
    else groups.set(bucket, [t]);
  }

  const out: DetectedSeries[] = [];
  for (const [bucket, rows] of groups) {
    const settled = cancelOut(rows);
    for (const sign of [-1, 1]) {
      const side = settled.filter((t) => Math.sign(t.amount) === sign);
      if (side.length < 2) continue;
      const fit = findSeries(side);
      if (!fit) continue;
      const { cadence, payments: kept } = fit;
      const {
        latest: last,
        amount,
        previousAmount,
      } = standing(sign > 0 ? onePerCycle(kept, cadence) : kept);
      const named = [...kept].reverse().find((t) => t.counterpartyName?.trim());
      const fallback = bucket.split("|")[0]!.replace(/^[a-z]+:/, "");
      out.push({
        key: seriesKey(last)!,
        name: (named?.counterpartyName ?? last.description ?? fallback)
          .trim()
          .slice(0, 100),
        counterpartyIban: last.counterpartyIban
          ? normalizeIban(last.counterpartyIban)
          : null,
        cadence,
        currency: last.currency,
        amount,
        firstDate: kept[0]!.bookingDate,
        lastDate: last.bookingDate,
        lastAmount: last.amount,
        previousAmount,
        occurrences: kept.length,
      });
    }
  }
  return out.sort((a, b) => a.key.localeCompare(b.key));
}

/** The n-th occurrence after `last`, counted from `last` so month-end clamping never drifts. */
export function occurrenceAfter(
  last: string,
  cadence: Cadence,
  n: number,
): string {
  switch (cadence) {
    case "weekly":
      return addDays(last, 7 * n);
    case "monthly":
      return addMonths(last, n);
    case "quarterly":
      return addMonths(last, 3 * n);
    case "yearly":
      return addMonths(last, 12 * n);
  }
}

/** Dates in [from, to] (inclusive) on which the series is expected after `last`. */
export function expectedDates(
  last: string,
  cadence: Cadence,
  from: string,
  to: string,
): string[] {
  const out: string[] = [];
  for (let n = 1; ; n++) {
    const date = occurrenceAfter(last, cadence, n);
    if (date > to) break;
    if (date >= from) out.push(date);
  }
  return out;
}

export function annualCost(amount: Minor, cadence: Cadence): Minor {
  return minor(amount * CADENCE_PER_YEAR[cadence]);
}

export function monthlyCost(amount: Minor, cadence: Cadence): Minor {
  return minor(Math.round(annualCost(amount, cadence) / 12));
}

export interface PriceChange {
  previous: Minor;
  latest: Minor;
  /** latest - previous, signed like the amounts. */
  delta: Minor;
}

/** Set when the latest amount differs from the previous one by more than 1%. */
export function priceChange(
  latest: Minor,
  previous: Minor | null,
): PriceChange | null {
  if (previous === null || previous === 0) return null;
  const delta = latest - previous;
  if (Math.abs(delta) <= Math.abs(previous) * PRICE_CHANGE_THRESHOLD) {
    return null;
  }
  return { previous, latest, delta: minor(delta) };
}
