import {
  minor,
  parseAmount,
  shareToInput,
  toDecimalString,
  type Minor,
} from "$lib/money";
import { REFERENCE_AGE, type PensionPhase } from "$lib/pension";
import type { PensionFundView, PensionScenario } from "$lib/pension-types";
import type { LumpSumTax, ReadCertificate } from "./types";

/** Monthly figures are shown to 10 francs. */
const STEP = 1_000;

export const roundToTen = (value: number): Minor =>
  minor(Math.round(value / STEP) * STEP);

const SOURCES = [
  { key: "ahv", label: "AHV", color: "bg-chart-2" },
  { key: "pensionFund", label: "Pension fund", color: "bg-chart-1" },
  { key: "lumpSum", label: "Lump sum", color: "bg-chart-4" },
  { key: "pillar3a", label: "Pillar 3a", color: "bg-chart-3" },
] as const;

export type Part = (typeof SOURCES)[number] & { amount: Minor };

/**
 * Where a month's money comes from, rounded so that the parts add up to the
 * rounded total; those that round to nothing are left out.
 */
export function partsOf(phase: PensionPhase): Part[] {
  const parts = SOURCES.map((source) => ({
    ...source,
    steps: Math.floor(phase[source.key] / STEP),
    rest: phase[source.key] % STEP,
  }));
  let left =
    roundToTen(phase.total) / STEP - parts.reduce((n, p) => n + p.steps, 0);
  for (const part of parts.toSorted((a, b) => b.rest - a.rest)) {
    if (left-- <= 0) break;
    part.steps++;
  }
  return parts
    .filter((p) => p.steps > 0)
    .map(({ steps, rest: _, ...p }) => ({
      ...p,
      amount: minor(steps * STEP),
    }));
}

/** Null when the lower and the higher interest lead to the same rounded figure. */
export function rangeOf(phase: Pick<PensionPhase, "low" | "high">) {
  const low = roundToTen(phase.low);
  const high = roundToTen(phase.high);
  return low === high ? null : { low, high };
}

/**
 * The stacked bar in percent of the larger of income and spending, so that
 * spending above the income leaves a part of the bar empty.
 */
export function barOf(parts: readonly Part[], spending: Minor | null) {
  const income = parts.reduce((sum, p) => sum + p.amount, 0);
  const scale = Math.max(income, spending ?? 0);
  if (scale === 0) return { segments: [], marker: null };
  return {
    segments: parts.map((p) => ({ ...p, width: (p.amount / scale) * 100 })),
    marker: spending === null ? null : (spending / scale) * 100,
  };
}

/** How much the monthly spending is above or below the income. */
export function gapOf(income: Minor, spending: Minor) {
  const above = roundToTen(spending) - roundToTen(income);
  return {
    kind: above > 0 ? "more" : above < 0 ? "less" : "same",
    amount: minor(Math.abs(above)),
  } as const;
}

/** What the user has changed under "What if"; the rest follows the page. */
export interface Picked {
  age?: number;
  lumpBps?: number;
  buyIn?: string;
}

export const DEFAULT_PICK: Required<Picked> = {
  age: REFERENCE_AGE,
  lumpBps: 0,
  buyIn: "",
};

export function choiceOf(
  picked: Picked,
  ages: readonly number[],
  scenario: PensionScenario,
): Required<Picked> {
  return {
    age:
      picked.age !== undefined && ages.includes(picked.age)
        ? picked.age
        : scenario.age,
    lumpBps: picked.lumpBps ?? scenario.lumpBps,
    buyIn:
      picked.buyIn ??
      (scenario.buyIn > 0
        ? toDecimalString(scenario.buyIn)
        : DEFAULT_PICK.buyIn),
  };
}

export const isChanged = (choice: Required<Picked>) =>
  choice.age !== DEFAULT_PICK.age ||
  choice.lumpBps !== DEFAULT_PICK.lumpBps ||
  choice.buyIn.trim() !== DEFAULT_PICK.buyIn;

/** The typed buy-in, never above the certificate's maximum. */
export function parseBuyIn(text: string, max: Minor | null) {
  const none = { value: minor(0), error: null, capped: false };
  if (max === null || text.trim() === "") return none;
  let value: Minor;
  try {
    value = parseAmount(text);
  } catch (err) {
    if (!(err instanceof SyntaxError || err instanceof RangeError)) throw err;
    return { ...none, error: "Enter a valid amount, e.g. 5000." };
  }
  if (value < 0) {
    return { ...none, error: "The amount must not be negative." };
  }
  return value > max
    ? { value: max, error: null, capped: true }
    : { value, error: null, capped: false };
}

type Choice = Pick<PensionScenario, "age" | "lumpBps" | "buyIn">;

/** The query string that asks the server for a choice; empty for the defaults. */
export function queryOf(choice: Choice): string {
  const params = new URLSearchParams();
  if (choice.age !== DEFAULT_PICK.age) params.set("age", String(choice.age));
  if (choice.lumpBps !== DEFAULT_PICK.lumpBps) {
    params.set("lump", shareToInput(choice.lumpBps));
  }
  if (choice.buyIn > 0) params.set("buyIn", toDecimalString(choice.buyIn));
  const query = params.toString();
  return query && `?${query}`;
}

export const isSameChoice = (a: Choice, b: Choice) =>
  a.age === b.age && a.lumpBps === b.lumpBps && a.buyIn === b.buyIn;

/** The tax with every figure rounded so that they still add up. */
export function taxOf(tax: LumpSumTax) {
  const payouts = tax.payouts.map((p) => {
    const pensionFund = roundToTen(p.pensionFund);
    const pillar3a = roundToTen(p.pillar3a);
    const federalTax = roundToTen(p.federalTax);
    const cantonalTax = roundToTen(p.cantonalTax);
    const net = minor(pensionFund + pillar3a - federalTax - cantonalTax);
    return { ...p, pensionFund, pillar3a, federalTax, cantonalTax, net };
  });
  const sum = (part: (p: (typeof payouts)[number]) => number) =>
    minor(payouts.reduce((n, p) => n + part(p), 0));
  return {
    payouts,
    tax: sum((p) => p.federalTax + p.cantonalTax),
    net: sum((p) => p.net),
    savedApart: roundToTen(tax.savedApart),
  };
}

/** The numbers of a certificate the PDF did not say, as the form calls them. */
export function notFound(certificate: ReadCertificate): string[] {
  const names = {
    asOf: "the date",
    savings: "savings today",
    projected: "projected savings",
    interestBps: "projection interest",
    yearlyPension: "yearly pension",
    maxBuyIn: "maximum buy-in",
  } as const;
  const missing: string[] = (Object.keys(names) as (keyof typeof names)[])
    .filter((key) => certificate[key] === null)
    .map((key) => names[key]);
  return certificate.early.length > 0
    ? missing
    : [...missing, "retiring earlier"];
}

/** Quarters, and whatever else a link asked for. */
export function lumpOptions(current: number): number[] {
  return [...new Set([0, 2_500, 5_000, 7_500, 10_000, current])].sort(
    (a, b) => a - b,
  );
}

/**
 * Why no age but 65 can be tried, when the certificates are the reason.
 * `ahead`: an earlier age is still ahead.
 */
export function earlyNote(
  ages: readonly number[],
  funds: readonly Pick<PensionFundView, "early">[],
  ahead: boolean,
): string | null {
  if (!ahead || ages.length !== 1 || funds.every((f) => f.early.length > 0)) {
    return null;
  }
  return funds.length === 1
    ? "Ages before 65 appear once the certificate's early values are entered."
    : "Ages before 65 appear once every certificate has its early values.";
}
