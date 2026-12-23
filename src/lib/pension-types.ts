import { minor, type Minor } from "$lib/money";
import {
  projectPension,
  REFERENCE_AGE,
  type CertificateProblem,
  type EarlyRetirement,
  type PensionFundInput,
  type PensionInput,
  type PensionProjection,
} from "$lib/pension";

/**
 * The data of the pension page. The web page and both apps are built from it:
 * released apps depend on these names, so change them additively only.
 * Amounts are CHF minor units; null means not known.
 */

export const PENSION_AHV_SOURCES = ["amount", "estimate", "none"] as const;
export type PensionAhvSource = (typeof PENSION_AHV_SOURCES)[number];

export const CERTIFICATE_PROBLEMS: Record<CertificateProblem, string> = {
  projected_too_low:
    "The projected savings are lower than today's savings with interest. Check the two numbers.",
  after_retirement: "This date is after your 65th birthday.",
  early_too_high:
    "The savings and the pension cannot be higher at an earlier age than at a later one.",
};

export const PENSION_WARNINGS = [
  /** A buy-in now and a lump sum within three years do not go together. */
  "buy_in_lump_sum",
  /** A home withdrawal must be repaid before a buy-in. */
  "home_withdrawal_first",
  /** A married person needs the partner's written consent for a lump sum. */
  "lump_sum_consent",
  /** Stopping early does not end the contributions to AHV. */
  "ahv_until_65",
  /** A reference age or a supplement of their own applies to these birth years. */
  "ahv_women_born_1961_1969",
] as const;
export type PensionWarning = (typeof PENSION_WARNINGS)[number];

export interface PensionProfileView {
  /** YYYY-MM */
  birthMonth: string | null;
  /** Null until the user has answered. */
  ahvSource: PensionAhvSource | null;
  /** Source "amount": the monthly pension at 65 without the 13th. */
  ahvMonthly: Minor | null;
  /** Source "estimate": the average yearly income. */
  ahvIncome: Minor | null;
  ahvMissingYears: number;
  /** Typed by the user; null means their own average. */
  monthlySpending: Minor | null;
}

export interface PensionAccountView {
  id: string;
  name: string;
  archived: boolean;
}

/** A pension account the estimate leaves out. */
export interface PensionUncountedView {
  accountId: string;
  name: string;
  /**
   * `empty`: it has a certificate, but its balance is zero since: the money has
   * moved. `no_certificate`: it holds money and has no certificate.
   */
  reason: "empty" | "no_certificate";
}

export interface PensionCertificateView {
  id: string;
  accountId: string;
  accountName: string;
  /** YYYY-MM-DD */
  asOf: string;
  savings: Minor;
  projected: Minor;
  interestBps: number;
  yearlyPension: Minor | null;
  maxBuyIn: Minor | null;
  homeWithdrawal: Minor | null;
  /** By age, youngest first. */
  early: EarlyRetirement[];
  /** What does not fit about the numbers; see `CERTIFICATE_PROBLEMS`. */
  problem: CertificateProblem | null;
}

export interface PensionFundView extends PensionFundInput {
  accountId: string;
  homeWithdrawal: Minor | null;
}

export interface PensionInputView extends PensionInput {
  funds: PensionFundView[];
}

/** What the user tries out; nothing of it is stored. */
export interface PensionChoice {
  age: number;
  /** Share of the pension fund taken as a lump sum, in basis points. */
  lumpBps: number;
  buyIn: Minor;
  /** The fund the buy-in goes into; null when no certificate allows one. */
  buyInAccountId: string | null;
}

export interface PensionScenario extends PensionChoice {
  maxBuyIn: Minor | null;
}

export interface PensionProjectionView extends PensionProjection {
  warnings: PensionWarning[];
}

export type PensionMissing = "certificate" | "birthMonth" | "ahv";

export interface PensionPageData {
  /** YYYY-MM-DD */
  today: string;
  profile: PensionProfileView;
  /** The user's pension accounts in CHF, in display order. */
  accounts: PensionAccountView[];
  /** All certificates, newest first. */
  certificates: PensionCertificateView[];
  /** Ids of the newest certificate of each account that counts. */
  current: string[];
  /** The accounts left out although they are not archived. */
  uncounted: PensionUncountedView[];
  /**
   * Monthly. `own` true: typed by the user; false: the average of their
   * payments. Null with neither.
   */
  spending: { monthly: Minor; own: boolean } | null;
  pillar3a: { value: Minor; yearly: Minor };
  /** The monthly AHV pension at 65 without the 13th; null while not answered. */
  ahv: { monthly: Minor; unconfirmed: boolean } | null;
  /** The retirement ages that can be tried. */
  ages: number[];
  /** What the defaults are computed from; null while birth month or AHV is missing. */
  input: PensionInputView | null;
  scenario: PensionScenario;
  /**
   * The estimate for `scenario`. Null while something in `missing` other than
   * the certificate is open; null with `missing` empty once 65 is reached.
   */
  projection: PensionProjectionView | null;
  missing: PensionMissing[];
}

/** The defaults with a choice applied. */
export function pensionScenarioInput(
  input: PensionInputView,
  choice: PensionChoice,
): PensionInputView {
  return {
    ...input,
    retirementAge: choice.age,
    lumpSumBps: choice.lumpBps,
    funds: input.funds.map((f) => ({
      ...f,
      buyIn: f.accountId === choice.buyInAccountId ? choice.buyIn : minor(0),
    })),
  };
}

function warningsOf(
  input: PensionInputView,
  projection: PensionProjection,
): PensionWarning[] {
  const birthYear = Number(input.birthMonth.slice(0, 4));
  const applies: Record<PensionWarning, boolean> = {
    buy_in_lump_sum: projection.buyInBlocksLumpSum,
    home_withdrawal_first:
      input.funds.some((f) => f.buyIn > 0) &&
      input.funds.some((f) => (f.homeWithdrawal ?? 0) > 0),
    lump_sum_consent: projection.lumpSum > 0,
    ahv_until_65: input.retirementAge < REFERENCE_AGE,
    ahv_women_born_1961_1969:
      input.ahvMonthly > 0 && birthYear >= 1961 && birthYear <= 1969,
  };
  return PENSION_WARNINGS.filter((code) => applies[code]);
}

/** `projectPension` with the warnings that go with it. */
export function pensionProjection(
  input: PensionInputView,
): PensionProjectionView | null {
  const projection = projectPension(input);
  return (
    projection && {
      ...projection,
      warnings: warningsOf(input, projection),
    }
  );
}
