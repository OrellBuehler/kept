import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import {
  ahvYear,
  certificateProblem,
  earlierAgeAhead,
  estimateAhvMonthly,
  projectPension,
  retirementAges,
  type PensionCertificate,
  type PensionInput,
} from "./pension";

const chf = (francs: number) => minor(Math.round(francs * 100));

// Born in December: the pension starts on 1 January 2046, so all years are whole ones.
const BIRTH = "1980-12";
const certificate: PensionCertificate = {
  asOf: "2026-12-31",
  savings: chf(200_000),
  projected: chf(600_000),
  interestBps: 125,
  yearlyPension: chf(31_200),
  early: [],
};

const input = (over: Partial<PensionInput> = {}): PensionInput => ({
  birthMonth: BIRTH,
  today: "2027-01-01",
  retirementAge: 65,
  funds: [{ ...certificate, buyIn: minor(0) }],
  lumpSumBps: 0,
  ahvMonthly: minor(0),
  pillar3a: { value: minor(0), yearly: minor(0) },
  ...over,
});

const project = (over: Partial<PensionInput> = {}) =>
  projectPension(input(over))!;

const fund = (over: Partial<PensionCertificate> & { buyIn?: number } = {}) => [
  { ...certificate, ...over, buyIn: minor(over.buyIn ?? 0) },
];

/** The formula of docs/pension.md for whole years, written out independently. */
function closedForm(
  savings: number,
  projected: number,
  interest: number,
  otherInterest: number,
  weights: readonly number[],
): number {
  const n = weights.length;
  const credits = (rate: number) =>
    weights.reduce((sum, w, i) => sum + w * (1 + rate) ** (n - 1 - i), 0);
  const c = (projected - savings * (1 + interest) ** n) / credits(interest);
  return savings * (1 + otherInterest) ** n + c * credits(otherInterest);
}

/** Ages 47 to 65 in the years 2027 to 2045. */
const LEGAL_WEIGHTS = Array.from({ length: 19 }, (_, i) =>
  47 + i < 55 ? 15 : 18,
);

describe("projectPension", () => {
  it("gives the certificate's own capital and pension back", () => {
    const p = project();
    expect(p.from).toBe("2046-01");
    expect(p.capital).toBe(certificate.projected);
    expect(p.conversionBps).toBe(520);
    expect(p.lumpSum).toBe(0);
    expect(p.phases).toHaveLength(1);
    expect(p.phases[0]).toMatchObject({
      fromAge: 65,
      from: "2046-01",
      pensionFund: chf(2_600),
      total: chf(2_600),
    });
  });

  it("gives it back for a birthday and a certificate within the year too", () => {
    const p = project({
      birthMonth: "1984-05",
      funds: fund({ asOf: "2026-09-30" }),
    });
    expect(p.from).toBe("2049-06");
    expect(p.capital).toBe(certificate.projected);
  });

  it("moves the range with the interest, like the closed formula", () => {
    const expected = (rate: number) =>
      Math.round(
        (closedForm(200_000, 600_000, 0.0125, rate, LEGAL_WEIGHTS) *
          0.052 *
          100) /
          12,
      );
    const { low, high, total } = project().phases[0]!;
    expect(low).toBe(expected(0.0025));
    expect(high).toBe(expected(0.0225));
    expect(low).toBeLessThan(total);
    expect(high).toBeGreaterThan(total);
  });

  it("does not take the interest below zero", () => {
    const at = (interestBps: number) =>
      project({ funds: fund({ interestBps }) }).phases[0]!;
    expect(at(0).low).toBe(at(0).total);
    expect(at(50).low).toBeLessThan(at(50).total);
  });

  it("differs little from credits that stay the same every year", () => {
    const legal = closedForm(200_000, 600_000, 0.0125, 0.0225, LEGAL_WEIGHTS);
    const constant = closedForm(
      200_000,
      600_000,
      0.0125,
      0.0225,
      LEGAL_WEIGHTS.map(() => 1),
    );
    expect(constant).toBeGreaterThan(legal);
    expect(constant / legal - 1).toBeLessThan(0.01);
  });

  it("adds a buy-in with interest at the conversion rate", () => {
    const p = project({ funds: fund({ buyIn: 5_000_000 }) });
    const grown = 50_000 * 1.0125 ** 19;
    expect(p.capital).toBe(chf(600_000 + grown));
    expect(p.phases[0]!.pensionFund).toBe(
      chf(((600_000 + grown) * 0.052) / 12),
    );
  });

  it("turns a share into a lump sum spread to 90", () => {
    const p = project({ lumpSumBps: 2_500 });
    expect(p.lumpSum).toBe(chf(150_000));
    expect(p.phases[0]).toMatchObject({
      pensionFund: chf(1_950),
      lumpSum: chf(500),
      total: chf(2_450),
    });
    expect(p.conversionBps).toBe(520);
    expect(project({ lumpSumBps: 10_000 }).phases[0]).toMatchObject({
      pensionFund: 0,
      lumpSum: chf(2_000),
    });
  });

  it("pays a plan without a pension out as capital", () => {
    const p = project({ funds: fund({ yearlyPension: null }) });
    expect(p.lumpSum).toBe(chf(600_000));
    expect(p.conversionBps).toBeNull();
    expect(p.phases[0]).toMatchObject({ pensionFund: 0, lumpSum: chf(2_000) });
  });

  it("adds up several funds", () => {
    const p = project({
      funds: [...fund(), ...fund({ yearlyPension: null })],
      lumpSumBps: 5_000,
    });
    expect(p.capital).toBe(chf(1_200_000));
    expect(p.lumpSum).toBe(chf(900_000));
    expect(p.phases[0]!.pensionFund).toBe(chf(1_300));
    expect(p.conversionBps).toBe(520);
  });

  it("counts the AHV with its 13th pension, and pillar 3a without a return", () => {
    const p = project({
      ahvMonthly: chf(2_400),
      pillar3a: { value: chf(100_000), yearly: chf(7_000) },
    });
    expect(p.pillar3aCapital).toBe(chf(233_000));
    expect(p.phases).toHaveLength(1);
    expect(p.phases[0]).toMatchObject({
      ahv: chf(2_600),
      pensionFund: chf(2_600),
      pillar3a: chf(233_000 / 300),
      total: chf(5_200 + 776.67),
    });
  });

  it("warns when a lump sum follows a buy-in within three years", () => {
    const near = {
      today: "2043-06-01",
      funds: fund({ asOf: "2042-12-31", buyIn: 1_000_000 }),
    };
    expect(project({ ...near, lumpSumBps: 1 }).buyInBlocksLumpSum).toBe(true);
    expect(project(near).buyInBlocksLumpSum).toBe(false);
    expect(
      project({ ...near, today: "2042-12-31", lumpSumBps: 1 })
        .buyInBlocksLumpSum,
    ).toBe(false);
  });

  it("has nothing to plan once the retirement age is reached", () => {
    expect(projectPension(input({ today: "2046-01-01" }))).toBeNull();
    expect(projectPension(input({ today: "2045-12-10" }))).not.toBeNull();
  });
});

describe("early retirement", () => {
  const early = [
    { age: 60, capital: chf(460_000), yearlyPension: chf(20_240) },
    { age: 58, capital: chf(410_000), yearlyPension: chf(16_400) },
  ];
  const funds = fund({ early });

  it("is offered from the earliest age every certificate gives", () => {
    const offered = (certs: PensionCertificate[], today = "2027-01-01") =>
      retirementAges(certs, BIRTH, today);
    expect(offered([{ ...certificate, early }])).toEqual([
      58, 59, 60, 61, 62, 63, 64, 65,
    ]);
    expect(
      offered([
        { ...certificate, early },
        {
          ...certificate,
          early: [
            { age: 63, capital: chf(500_000), yearlyPension: chf(25_000) },
          ],
        },
      ]),
    ).toEqual([63, 64, 65]);
    expect(offered([{ ...certificate, early }, certificate])).toEqual([65]);
    expect(offered([])).toEqual([65]);
    expect(offered([{ ...certificate, early }], "2043-06-01")).toEqual([
      63, 64, 65,
    ]);
  });

  it("uses the certificate's values, and goes straight between them", () => {
    const at = (retirementAge: number) => project({ retirementAge, funds });
    expect(at(60).capital).toBe(chf(460_000));
    expect(at(60).phases[0]!.pensionFund).toBe(chf(20_240 / 12));
    expect(at(59).capital).toBe(chf(435_000));
    expect(at(59).conversionBps).toBe(420);
    expect(at(65).capital).toBe(chf(600_000));
  });

  it("shows the years before the AHV on their own", () => {
    const p = project({
      retirementAge: 62,
      funds,
      ahvMonthly: chf(2_400),
      pillar3a: { value: chf(100_000), yearly: minor(0) },
    });
    expect(p.phases.map((x) => [x.fromAge, x.from, x.ahv])).toEqual([
      [62, "2043-01", 0],
      [65, "2046-01", chf(2_600)],
    ]);
    expect(p.phases[0]!.pillar3a).toBe(chf(100_000 / (28 * 12)));
  });

  it("pays pillar 3a from 60 at the earliest", () => {
    const p = project({
      retirementAge: 58,
      funds,
      ahvMonthly: chf(2_400),
      pillar3a: { value: chf(108_000), yearly: minor(0) },
    });
    expect(p.phases.map((x) => [x.fromAge, x.pillar3a])).toEqual([
      [58, 0],
      [60, chf(300)],
      [65, chf(300)],
    ]);
  });
});

describe("certificateProblem", () => {
  it("accepts a certificate, also one rounded to hundreds", () => {
    expect(certificateProblem(certificate, BIRTH)).toBeNull();
    const last = { ...certificate, asOf: "2045-11-30", interestBps: 0 };
    expect(
      certificateProblem({ ...last, projected: chf(199_950) }, BIRTH),
    ).toBeNull();
  });

  it("names what does not fit", () => {
    expect(
      certificateProblem({ ...certificate, projected: chf(210_000) }, BIRTH),
    ).toBe("projected_too_low");
    expect(
      certificateProblem({ ...certificate, asOf: "2046-01-01" }, BIRTH),
    ).toBe("after_retirement");
    expect(
      certificateProblem(
        {
          ...certificate,
          early: [
            { age: 63, capital: chf(610_000), yearlyPension: chf(30_000) },
          ],
        },
        BIRTH,
      ),
    ).toBe("early_too_high");
    expect(
      certificateProblem(
        {
          ...certificate,
          early: [
            {
              age: 63,
              capital: minor(certificate.projected - 1),
              yearlyPension: minor(certificate.yearlyPension! + 1),
            },
          ],
        },
        BIRTH,
      ),
    ).toBe("early_too_high");
  });
});

describe("earlierAgeAhead", () => {
  it("is true until the pension could start at 64", () => {
    expect(earlierAgeAhead("1962-06", "2026-06-10")).toBe(true);
    expect(earlierAgeAhead("1962-06", "2026-07-01")).toBe(false);
    expect(earlierAgeAhead("1962-06", "2026-12-23")).toBe(false);
  });
});

describe("estimateAhvMonthly", () => {
  it.each([
    [36_288, 1_719],
    [46_872, 1_935],
    [45_360, 1_915],
    [0, 1_260],
    [15_120, 1_260],
    [90_720, 2_520],
    [250_000, 2_520],
  ])("gives scale 44 of 2026 for an income of %i", (income, pension) => {
    expect(estimateAhvMonthly(chf(income), 0, 2026)).toBe(chf(pension));
  });

  it("takes the next step of the table for an income in between", () => {
    expect(estimateAhvMonthly(chf(35_000), 0, 2026)).toBe(chf(1_719));
  });

  it("uses the amounts of 2027 and shortens for missing years", () => {
    expect(estimateAhvMonthly(chf(300_000), 0, 2027)).toBe(chf(2_560));
    expect(estimateAhvMonthly(chf(300_000), 4, 2027)).toBe(chf(2_327));
    expect(estimateAhvMonthly(chf(300_000), 44, 2027)).toBe(0);
  });

  it("marks years without known amounts", () => {
    expect(ahvYear(2027)).toEqual({ minimum: chf(1_280), unconfirmed: false });
    expect(ahvYear(2031)).toEqual({ minimum: chf(1_280), unconfirmed: true });
    expect(ahvYear(2020)).toEqual({ minimum: chf(1_260), unconfirmed: true });
  });
});
