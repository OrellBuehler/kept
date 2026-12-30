import type { Minor } from "$lib/money";
import type {
  PensionPageData,
  PensionProfileView,
  PensionProjectionView,
} from "$lib/pension-types";

export interface Canton {
  code: string;
  name: string;
  /** The main town, whose tax rates are used. */
  town: string;
}

/** What is paid out once within a calendar year. */
export interface Payout {
  year: number;
  pensionFund: Minor;
  pillar3a: Minor;
  federalTax: Minor;
  /** Includes the tax of the municipality. */
  cantonalTax: Minor;
  /** After the tax. */
  net: Minor;
}

export interface LumpSumTax {
  canton: Canton;
  married: boolean;
  /** The tax year of the rates. */
  ratesOf: number;
  /** By year. */
  payouts: Payout[];
  tax: Minor;
  net: Minor;
  /** Less tax with pillar 3a paid out in an earlier year; 0 when not possible. */
  savedApart: Minor;
}

export interface PensionProfile extends PensionProfileView {
  /** The code of the canton, such as `BE`. */
  canton: string | null;
  married: boolean | null;
}

export interface PensionData extends PensionPageData {
  profile: PensionProfile;
  projection:
    | (PensionProjectionView & {
        /** Null without a canton, and when nothing is paid out once. */
        lumpSumTax: LumpSumTax | null;
      })
    | null;
  /** By name. */
  cantons: Canton[];
}

/** What was read from the PDF of a certificate; null was not found. */
export interface ReadCertificate {
  asOf: string | null;
  savings: Minor | null;
  projected: Minor | null;
  interestBps: number | null;
  yearlyPension: Minor | null;
  maxBuyIn: Minor | null;
  homeWithdrawal: Minor | null;
  early: { age: number; capital: Minor; yearlyPension: Minor | null }[];
}
