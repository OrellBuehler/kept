import { describe, expect, it } from "vitest";
import { isChild, partsOfRefund } from "./health";
import { minor } from "./money";

const cost = { amount: minor(60000), coverage: "basic" as const };

describe("partsOfRefund", () => {
  it("takes the franchise first, then the co-payment, then what is not covered", () => {
    expect(
      partsOfRefund(cost, minor(27000), { franchise: 30000, coPayment: 70000 }),
    ).toEqual({ franchisePart: 30000, coPayment: 3000, notCovered: 0 });
    expect(
      partsOfRefund(cost, minor(27000), { franchise: 30000, coPayment: 1000 }),
    ).toEqual({ franchisePart: 30000, coPayment: 1000, notCovered: 2000 });
  });

  it("takes no more than a tenth for the co-payment", () => {
    expect(
      partsOfRefund(cost, minor(45000), { franchise: 0, coPayment: 70000 }),
    ).toEqual({ franchisePart: 0, coPayment: 5000, notCovered: 10000 });
  });

  it("knows a limit that is used up or passed", () => {
    expect(
      partsOfRefund(cost, minor(54000), { franchise: -500, coPayment: 70000 }),
    ).toEqual({ franchisePart: 0, coPayment: 6000, notCovered: 0 });
  });

  it("leaves both alone for a cost that does not count", () => {
    expect(
      partsOfRefund({ ...cost, coverage: "supplementary" }, minor(45000), {
        franchise: 30000,
        coPayment: 70000,
      }),
    ).toEqual({ franchisePart: 0, coPayment: 0, notCovered: 15000 });
  });

  it("never goes below zero", () => {
    expect(
      partsOfRefund(cost, minor(90000), { franchise: 30000, coPayment: 70000 }),
    ).toEqual({ franchisePart: 0, coPayment: 0, notCovered: 0 });
  });
});

describe("isChild", () => {
  it("is true until the end of the year of the 18th birthday", () => {
    expect(isChild(2008, 2026)).toBe(true);
    expect(isChild(2008, 2027)).toBe(false);
    expect(isChild(null, 2026)).toBe(false);
  });
});
