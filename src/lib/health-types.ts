/** How the basic health insurance treats a cost. Only `basic` counts towards the franchise. */
export const HEALTH_COVERAGES = [
  "basic",
  "exempt",
  "supplementary",
  "none",
] as const;
export type HealthCoverage = (typeof HEALTH_COVERAGES)[number];

/** Who pays the bill of the doctor: the user, who is refunded, or the insurer directly. */
export const HEALTH_PAYERS = ["me", "insurer"] as const;
export type HealthPayer = (typeof HEALTH_PAYERS)[number];

export const HEALTH_COVERAGE_LABELS: Record<HealthCoverage, string> = {
  basic: "Basic insurance",
  exempt: "Basic insurance, no franchise",
  supplementary: "Supplementary insurance",
  none: "Not insured",
};

export const HEALTH_PAYER_LABELS: Record<HealthPayer, string> = {
  me: "I pay and get a refund",
  insurer: "The insurer pays directly",
};
