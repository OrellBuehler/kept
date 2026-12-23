import { minor, type Minor } from "$lib/money";

/**
 * What old-age pension to expect in Switzerland, in CHF minor units. The rules
 * and their sources are in docs/pension.md. An estimate: amounts are computed
 * as decimals and rounded once at the end.
 */

export const PENSION_CURRENCY = "CHF";
export const REFERENCE_AGE = 65;
/** A fund may let people retire from this age on. */
export const EARLIEST_PENSION_AGE = 58;
/** Pillar 3a is paid out at most five years before the reference age. */
export const PILLAR_3A_AGE = REFERENCE_AGE - 5;
/** One-off amounts are spread evenly up to this age. */
export const SPREAD_TO_AGE = 90;
/** Offered when the certificate does not name the interest it projects with. */
export const DEFAULT_INTEREST_BPS = 125;
const RANGE_BPS = 100;
/** Certificates round the projection, some to whole hundreds. */
const ROUNDING = 10_000;
/** Benefits from a buy-in cannot be taken as a lump sum for this long. */
const BUY_IN_BLOCK_MONTHS = 36;

export const FULL_CONTRIBUTION_YEARS = 44;

/** Minimum AHV pension per month at full contribution years, by year; the maximum is twice that. */
const AHV_MINIMUM: Readonly<Record<number, Minor>> = {
  2025: minor(126_000),
  2026: minor(126_000),
  2027: minor(128_000),
};

export interface EarlyRetirement {
  age: number;
  capital: Minor;
  yearlyPension: Minor | null;
}

export interface PensionCertificate {
  /** YYYY-MM-DD */
  asOf: string;
  savings: Minor;
  /** Savings at 65 including interest, as the certificate projects them. */
  projected: Minor;
  /** The interest the certificate projects with. */
  interestBps: number;
  /** Null for a plan that pays capital only. */
  yearlyPension: Minor | null;
  early: readonly EarlyRetirement[];
}

export type CertificateProblem =
  /** The certificate is from after the 65th birthday. */
  | "after_retirement"
  /** Today's savings with interest alone are more than the projection. */
  | "projected_too_low"
  /** An early value is above the one of a later age. */
  | "early_too_high";

/** Months since year 0. */
const monthOf = (year: number, month: number) => year * 12 + month - 1;

function birthIndex(birthMonth: string): number {
  const [year, month] = birthMonth.split("-").map(Number) as [number, number];
  return monthOf(year, month);
}

/** The month boundary nearest to a date: 31 December counts as 1 January. */
function dateIndex(date: string): number {
  const [year, month, day] = date.split("-").map(Number) as [
    number,
    number,
    number,
  ];
  return monthOf(year, month) + (day > 15 ? 1 : 0);
}

/** Pensions start on the first of the month after the birthday. */
const startAt = (birth: number, age: number) => birth + age * 12 + 1;

const monthText = (index: number) =>
  `${Math.floor(index / 12)}-${String((index % 12) + 1).padStart(2, "0")}`;

/** Yearly savings credits by age, in percent of the insured salary (BVG art. 16). */
function creditWeight(age: number): number {
  if (age < 25) return 0;
  if (age < 35) return 7;
  if (age < 45) return 10;
  if (age < 55) return 15;
  return 18;
}

/**
 * Grows savings month boundary to month boundary: interest on the balance at
 * the start of each calendar year, the year's credits without interest, both
 * pro rata for a part of a year. `credit` is the credit per point of weight.
 */
function grow(
  savings: number,
  credit: number,
  rate: number,
  birth: number,
  from: number,
  to: number,
): number {
  const birthYear = Math.floor(birth / 12);
  let balance = savings;
  let at = from;
  while (at < to) {
    const year = Math.floor(at / 12);
    const end = Math.min(to, (year + 1) * 12);
    const part = (end - at) / 12;
    balance =
      balance * (1 + rate * part) +
      credit * creditWeight(year - birthYear) * part;
    at = end;
  }
  return balance;
}

/** What the projection holds beyond today's savings with interest. */
function impliedCredits(cert: PensionCertificate, birth: number): number {
  return (
    cert.projected -
    grow(
      cert.savings,
      0,
      cert.interestBps / 10_000,
      birth,
      dateIndex(cert.asOf),
      startAt(birth, REFERENCE_AGE),
    )
  );
}

/** The credit per point of weight that takes the savings to the projection. */
function creditPerPoint(cert: PensionCertificate, birth: number): number {
  const onePoint = grow(
    0,
    1,
    cert.interestBps / 10_000,
    birth,
    dateIndex(cert.asOf),
    startAt(birth, REFERENCE_AGE),
  );
  return onePoint > 0 ? impliedCredits(cert, birth) / onePoint : 0;
}

/** The certificate's values by age, the early ones first. */
function pointsOf(cert: PensionCertificate): EarlyRetirement[] {
  const pays = cert.yearlyPension !== null;
  return [
    ...cert.early
      .filter((e) => (e.yearlyPension !== null) === pays)
      .toSorted((a, b) => a.age - b.age),
    {
      age: REFERENCE_AGE,
      capital: cert.projected,
      yearlyPension: cert.yearlyPension,
    },
  ];
}

export function certificateProblem(
  cert: PensionCertificate,
  birthMonth: string,
): CertificateProblem | null {
  const birth = birthIndex(birthMonth);
  if (dateIndex(cert.asOf) >= startAt(birth, REFERENCE_AGE)) {
    return "after_retirement";
  }
  if (impliedCredits(cert, birth) < -ROUNDING) return "projected_too_low";
  const points = pointsOf(cert);
  return points.some((p, i) => {
    const earlier = points[i - 1];
    return (
      earlier !== undefined &&
      (earlier.capital > p.capital ||
        (earlier.yearlyPension ?? 0) > (p.yearlyPension ?? 0))
    );
  })
    ? "early_too_high"
    : null;
}

/** Whether the pension could still start before 65. */
export const earlierAgeAhead = (birthMonth: string, today: string): boolean =>
  startAt(birthIndex(birthMonth), REFERENCE_AGE - 1) > dateIndex(today);

/** The ages still ahead that all of the certificates give values for. */
export function retirementAges(
  certificates: readonly PensionCertificate[],
  birthMonth: string,
  today: string,
): number[] {
  const first =
    certificates.length === 0
      ? REFERENCE_AGE
      : Math.max(
          EARLIEST_PENSION_AGE,
          ...certificates.map((c) => pointsOf(c)[0]!.age),
        );
  const birth = birthIndex(birthMonth);
  return Array.from(
    { length: REFERENCE_AGE - first + 1 },
    (_, i) => first + i,
  ).filter((age) => startAt(birth, age) > dateIndex(today));
}

/** Capital and conversion rate the certificate gives at an age, straight between its values. */
function certifiedAt(
  cert: PensionCertificate,
  age: number,
): { capital: number; conversion: number | null } {
  const points = pointsOf(cert);
  const conversion = (p: EarlyRetirement) =>
    p.yearlyPension === null || p.capital === 0
      ? null
      : p.yearlyPension / p.capital;
  const upper = points.find((p) => p.age >= age)!;
  const lower = points.findLast((p) => p.age <= age) ?? upper;
  const share =
    upper.age === lower.age ? 0 : (age - lower.age) / (upper.age - lower.age);
  const between = (a: number, b: number) => a + (b - a) * share;
  const low = conversion(lower);
  const high = conversion(upper);
  return {
    capital: between(lower.capital, upper.capital),
    conversion: low === null || high === null ? null : between(low, high),
  };
}

export interface PensionFundInput extends PensionCertificate {
  /** A one-off buy-in paid today. */
  buyIn: Minor;
}

export interface PensionInput {
  /** YYYY-MM */
  birthMonth: string;
  /** YYYY-MM-DD */
  today: string;
  retirementAge: number;
  funds: readonly PensionFundInput[];
  /** Share of the pension fund taken as a lump sum, in basis points. */
  lumpSumBps: number;
  /** AHV pension per month at 65, without the 13th; 0 for none. */
  ahvMonthly: Minor;
  pillar3a: { value: Minor; yearly: Minor };
}

interface MonthlyParts {
  /** With the 13th pension, spread over the year. */
  ahv: Minor;
  pensionFund: Minor;
  /** The lump sum of the pension fund, spread to 90. */
  lumpSum: Minor;
  /** Spread to 90. */
  pillar3a: Minor;
  total: Minor;
}

export interface PensionPhase extends MonthlyParts {
  fromAge: number;
  /** YYYY-MM */
  from: string;
  /** The total with the pension fund's interest one point lower and higher. */
  low: Minor;
  high: Minor;
}

export interface PensionProjection {
  /** The month the pensions start, YYYY-MM. */
  from: string;
  /** One entry, or one more for each income that starts later. */
  phases: PensionPhase[];
  /** Savings in the pension fund at retirement, buy-in included. */
  capital: Minor;
  /** Paid out once at retirement. */
  lumpSum: Minor;
  pillar3aCapital: Minor;
  /** Yearly pension per savings; null for plans that pay capital only. */
  conversionBps: number | null;
  /** A buy-in now and a lump sum within three years do not go together. */
  buyInBlocksLumpSum: boolean;
}

/** Null when there is nothing to plan ahead: the retirement age is reached. */
export function projectPension(input: PensionInput): PensionProjection | null {
  const birth = birthIndex(input.birthMonth);
  const now = dateIndex(input.today);
  const start = startAt(birth, input.retirementAge);
  if (start <= now) return null;

  const share = input.lumpSumBps / 10_000;
  const spreadMonths = (from: number) => startAt(birth, SPREAD_TO_AGE) - from;

  const fundsAt = (shiftBps: number) => {
    let capital = 0;
    /** The part a pension is paid on, and that yearly pension without a lump sum. */
    let convertible = 0;
    let fullPension = 0;
    for (const fund of input.funds) {
      const from = dateIndex(fund.asOf);
      const credit = creditPerPoint(fund, birth);
      const rateBps = Math.max(0, fund.interestBps + shiftBps);
      const at = (bps: number) =>
        grow(fund.savings, credit, bps / 10_000, birth, from, start);
      const certified = certifiedAt(fund, input.retirementAge);
      const projected = at(fund.interestBps);
      const savings =
        (projected > 0
          ? (certified.capital * at(rateBps)) / projected
          : certified.capital) +
        grow(fund.buyIn, 0, rateBps / 10_000, birth, now, start);
      capital += savings;
      if (certified.conversion !== null) {
        convertible += savings;
        fullPension += savings * certified.conversion;
      }
    }
    return {
      capital,
      convertible,
      fullPension,
      pension: fullPension * (1 - share),
      lumpSum: capital - convertible * (1 - share),
    };
  };
  const funds = fundsAt(0);
  const lower = fundsAt(-RANGE_BPS);
  const higher = fundsAt(RANGE_BPS);

  const ahvStart = startAt(birth, REFERENCE_AGE);
  const pillar3aStart = Math.max(start, startAt(birth, PILLAR_3A_AGE));
  const pillar3aCapital =
    input.pillar3a.value + (input.pillar3a.yearly * (start - now)) / 12;

  const partsFrom = (month: number, f: typeof funds): MonthlyParts => {
    const ahv = minor(
      month >= ahvStart ? Math.round((input.ahvMonthly * 13) / 12) : 0,
    );
    const pensionFund = minor(Math.round(f.pension / 12));
    const lumpSum = minor(Math.round(f.lumpSum / spreadMonths(start)));
    const pillar3a = minor(
      month >= pillar3aStart
        ? Math.round(pillar3aCapital / spreadMonths(pillar3aStart))
        : 0,
    );
    return {
      ahv,
      pensionFund,
      lumpSum,
      pillar3a,
      total: minor(ahv + pensionFund + lumpSum + pillar3a),
    };
  };

  const starts = new Set([start]);
  if (pillar3aCapital > 0) starts.add(pillar3aStart);
  if (input.ahvMonthly > 0) starts.add(ahvStart);

  return {
    from: monthText(start),
    phases: [...starts]
      .toSorted((a, b) => a - b)
      .map((month) => ({
        fromAge: (month - 1 - birth) / 12,
        from: monthText(month),
        ...partsFrom(month, funds),
        low: partsFrom(month, lower).total,
        high: partsFrom(month, higher).total,
      })),
    capital: minor(Math.round(funds.capital)),
    lumpSum: minor(Math.round(funds.lumpSum)),
    pillar3aCapital: minor(Math.round(pillar3aCapital)),
    conversionBps:
      funds.convertible > 0
        ? Math.round((funds.fullPension / funds.convertible) * 10_000)
        : null,
    buyInBlocksLumpSum:
      funds.lumpSum > 0 &&
      input.funds.some((f) => f.buyIn > 0) &&
      start - now < BUY_IN_BLOCK_MONTHS,
  };
}

export interface AhvYear {
  minimum: Minor;
  /** The year is not in the table; the nearest known year is used instead. */
  unconfirmed: boolean;
}

export function ahvYear(year: number): AhvYear {
  const known = AHV_MINIMUM[year];
  if (known !== undefined) return { minimum: known, unconfirmed: false };
  const years = Object.keys(AHV_MINIMUM).map(Number);
  const nearest = Math.min(
    Math.max(year, Math.min(...years)),
    Math.max(...years),
  );
  return { minimum: AHV_MINIMUM[nearest]!, unconfirmed: true };
}

/**
 * A rough AHV pension per month from the average yearly income (scale 44,
 * AHVG art. 34), without income splitting, child-raising credits and revaluation.
 */
export function estimateAhvMonthly(
  averageIncome: Minor,
  missingYears: number,
  year: number,
): Minor {
  const m = ahvYear(year).minimum / 100;
  const income = averageIncome / 100;
  const step = 1.2 * m;
  const base = 12 * m;
  const steps = Math.ceil(Math.max(0, income - base) / step - 1e-9);
  const relevant = Math.min(72 * m, base + step * steps);
  const full = Math.round(
    relevant <= 36 * m
      ? 0.74 * m + (13 / 600) * relevant
      : 1.04 * m + (8 / 600) * relevant,
  );
  const years = Math.max(0, FULL_CONTRIBUTION_YEARS - missingYears);
  return minor(Math.round((full * years) / FULL_CONTRIBUTION_YEARS) * 100);
}
