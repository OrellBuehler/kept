import type { Minor } from "$lib/money";
import type { HealthCoverage, HealthPayer } from "$lib/health-types";

/** A yearly limit: `used` is from the insurer's statements, `expected` includes the estimates. */
export interface Meter {
  limit: Minor;
  used: Minor;
  expected: Minor;
}

export interface HealthPerson {
  id: string;
  name: string;
  birthYear: number | null;
  child: boolean;
  franchise: Meter;
  coPayment: Meter;
  costs: Minor;
  own: Minor;
  refunded: Minor;
  open: Minor;
  hasCosts: boolean;
}

export type HealthStatus =
  | "to_submit"
  | "submitted"
  | "refund_due"
  | "refunded"
  | "own"
  | "at_insurer"
  | "settled";

export interface HealthCost {
  id: string;
  personId: string;
  billId: string | null;
  treatmentDate: string;
  provider: string;
  amount: Minor;
  coverage: HealthCoverage;
  payer: HealthPayer;
  submittedOn: string | null;
  refundTransactionId: string | null;
  refunded: boolean;
  note: string | null;
  franchisePart: Minor;
  coPayment: Minor;
  notCovered: Minor;
  /** Null when only the insurer's statement can tell. */
  refund: Minor | null;
  /** The parts are an estimate: the insurer's statement is not entered yet. */
  estimated: boolean;
  status: HealthStatus;
}

export interface HealthBill {
  id: string;
  name: string | null;
  amount: Minor | null;
  currency: string;
  date: string | null;
  likely: boolean;
}

export interface HealthPayment {
  id: string;
  date: string;
  name: string | null;
  amount: Minor;
  /** What the refunds linked to it do not explain. */
  left: Minor;
  likely: boolean;
}

export interface HealthData {
  today: string;
  currentYear: number;
  year: number;
  years: number[];
  people: HealthPerson[];
  costs: HealthCost[];
  bills: HealthBill[];
  payments: HealthPayment[];
  open: { year: number; count: number }[];
}
