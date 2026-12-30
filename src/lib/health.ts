import { minor, type Minor } from "$lib/money";
import type { HealthCoverage } from "$lib/health-types";

export const HEALTH_CURRENCY = "CHF";

/** What the law offers (KVV art. 93 and 103). */
export const FRANCHISES = [300, 500, 1000, 1500, 2000, 2500];
export const CHILD_FRANCHISES = [0, 100, 200, 300, 400, 500, 600];

/** A child until the end of the year it turns 18. */
export function isChild(birthYear: number | null, year: number): boolean {
  return birthYear !== null && year - birthYear <= 18;
}

export interface StatementParts {
  franchisePart: Minor;
  coPayment: Minor;
  notCovered: Minor;
}

/**
 * What a refund says about a cost: the rest stays with the insured, as franchise
 * while there is some left, then as co-payment. A refund is nine tenths of what is
 * above the franchise, so what is more than its tenth is not covered.
 */
export function partsOfRefund(
  cost: { amount: Minor; coverage: HealthCoverage },
  refund: Minor,
  left: { franchise: number; coPayment: number },
): StatementParts {
  const own = Math.max(0, cost.amount - refund);
  const counts = cost.coverage === "basic";
  const franchise = counts ? Math.min(own, Math.max(0, left.franchise)) : 0;
  const coPayment = counts
    ? Math.min(
        own - franchise,
        Math.max(0, left.coPayment),
        Math.round(refund / 9),
      )
    : 0;
  return {
    franchisePart: minor(franchise),
    coPayment: minor(coPayment),
    notCovered: minor(own - franchise - coPayment),
  };
}
