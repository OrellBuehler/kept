import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import type { PensionPhase } from "$lib/pension";
import type { PensionScenario } from "$lib/pension-types";
import {
  barOf,
  choiceOf,
  earlyNote,
  gapOf,
  isChanged,
  isSameChoice,
  lumpOptions,
  notFound,
  parseBuyIn,
  partsOf,
  queryOf,
  rangeOf,
  roundToTen,
  taxOf,
} from "./view";

function phase(
  parts: Partial<
    Record<"ahv" | "pensionFund" | "lumpSum" | "pillar3a", number>
  >,
): PensionPhase {
  const ahv = minor(parts.ahv ?? 0);
  const pensionFund = minor(parts.pensionFund ?? 0);
  const lumpSum = minor(parts.lumpSum ?? 0);
  const pillar3a = minor(parts.pillar3a ?? 0);
  const total = minor(ahv + pensionFund + lumpSum + pillar3a);
  return {
    fromAge: 65,
    from: "2050-04",
    ahv,
    pensionFund,
    lumpSum,
    pillar3a,
    total,
    low: total,
    high: total,
  };
}

const scenario: PensionScenario = {
  age: 63,
  lumpBps: 2_500,
  buyIn: minor(500_050),
  maxBuyIn: minor(4_000_000),
  buyInAccountId: "a",
};

describe("roundToTen", () => {
  it("rounds to 10 francs", () => {
    expect(roundToTen(523_499)).toBe(523_000);
    expect(roundToTen(523_500)).toBe(524_000);
    expect(roundToTen(0)).toBe(0);
  });
});

describe("partsOf", () => {
  it("adds up to the rounded total", () => {
    const parts = partsOf(
      phase({ ahv: 230_400, pensionFund: 184_400, pillar3a: 105_400 }),
    );
    expect(parts.map((p) => [p.key, p.amount])).toEqual([
      ["ahv", 231_000],
      ["pensionFund", 184_000],
      ["pillar3a", 105_000],
    ]);
    expect(parts.reduce((n, p) => n + p.amount, 0)).toBe(520_000);
  });

  it("leaves out what is nothing or rounds to nothing", () => {
    expect(
      partsOf(phase({ pensionFund: 100_000, lumpSum: 200 })).map((p) => p.key),
    ).toEqual(["pensionFund"]);
    expect(partsOf(phase({}))).toEqual([]);
  });
});

describe("rangeOf", () => {
  it("is null when both ends round to the same figure", () => {
    expect(rangeOf({ low: minor(519_600), high: minor(520_400) })).toBeNull();
    expect(rangeOf({ low: minor(490_400), high: minor(559_600) })).toEqual({
      low: 490_000,
      high: 560_000,
    });
  });
});

describe("barOf", () => {
  const parts = partsOf(phase({ ahv: 300_000, pensionFund: 100_000 }));

  it("fills the bar and marks spending inside it", () => {
    const bar = barOf(parts, minor(300_000));
    expect(bar.segments.map((s) => s.width)).toEqual([75, 25]);
    expect(bar.marker).toBe(75);
  });

  it("leaves room when the spending is larger", () => {
    const bar = barOf(parts, minor(800_000));
    expect(bar.segments.map((s) => s.width)).toEqual([37.5, 12.5]);
    expect(bar.marker).toBe(100);
  });

  it("has no marker without spending, and nothing without money", () => {
    expect(barOf(parts, null).marker).toBeNull();
    expect(barOf([], null)).toEqual({ segments: [], marker: null });
  });
});

describe("gapOf", () => {
  it("compares the rounded figures", () => {
    expect(gapOf(minor(520_000), minor(480_000))).toEqual({
      kind: "less",
      amount: 40_000,
    });
    expect(gapOf(minor(520_000), minor(560_000))).toEqual({
      kind: "more",
      amount: 40_000,
    });
    expect(gapOf(minor(520_400), minor(519_600))).toEqual({
      kind: "same",
      amount: 0,
    });
  });
});

describe("choiceOf", () => {
  it("follows the scenario until something is picked", () => {
    expect(choiceOf({}, [63, 64, 65], scenario)).toEqual({
      age: 63,
      lumpBps: 2_500,
      buyIn: "5000.50",
    });
    expect(
      choiceOf({ age: 64, lumpBps: 0, buyIn: "" }, [63, 64, 65], scenario),
    ).toEqual({ age: 64, lumpBps: 0, buyIn: "" });
  });

  it("drops a picked age that is no longer offered", () => {
    expect(choiceOf({ age: 58 }, [63, 64, 65], scenario).age).toBe(63);
  });

  it("knows when something differs from the defaults", () => {
    expect(isChanged({ age: 65, lumpBps: 0, buyIn: " " })).toBe(false);
    expect(isChanged({ age: 63, lumpBps: 0, buyIn: "" })).toBe(true);
    expect(isChanged({ age: 65, lumpBps: 0, buyIn: "x" })).toBe(true);
  });
});

describe("parseBuyIn", () => {
  const max = minor(4_000_000);

  it("reads an amount and caps it", () => {
    expect(parseBuyIn("5'000", max)).toEqual({
      value: 500_000,
      error: null,
      capped: false,
    });
    expect(parseBuyIn("50000", max)).toEqual({
      value: 4_000_000,
      error: null,
      capped: true,
    });
  });

  it("counts nothing for what is not an amount", () => {
    expect(parseBuyIn("lots", max)).toMatchObject({
      value: 0,
      error: "Enter a valid amount, e.g. 5000.",
    });
    expect(parseBuyIn("-5", max)).toMatchObject({
      value: 0,
      error: "The amount must not be negative.",
    });
    expect(parseBuyIn("", max)).toMatchObject({ value: 0, error: null });
    expect(parseBuyIn("500", null)).toMatchObject({ value: 0, error: null });
  });
});

describe("lumpOptions", () => {
  it("keeps a share from a link", () => {
    expect(lumpOptions(0)).toEqual([0, 2_500, 5_000, 7_500, 10_000]);
    expect(lumpOptions(3_000)).toEqual([0, 2_500, 3_000, 5_000, 7_500, 10_000]);
  });
});

describe("earlyNote", () => {
  const without = { early: [] };
  const withValues = {
    early: [{ age: 63, capital: minor(1), yearlyPension: null }],
  };

  it("explains a single age by the missing early values", () => {
    expect(earlyNote([65], [without], true)).toContain("the certificate's");
    expect(earlyNote([65], [withValues, without], true)).toContain(
      "every certificate",
    );
  });

  it("says nothing when ages can be tried or age is the reason", () => {
    expect(earlyNote([63, 64, 65], [without], true)).toBeNull();
    expect(earlyNote([65], [withValues], true)).toBeNull();
    expect(earlyNote([65], [], true)).toBeNull();
    expect(earlyNote([65], [without], false)).toBeNull();
  });
});

describe("the choice in the address", () => {
  const choice = (age: number, lumpBps: number, buyIn: number) => ({
    age,
    lumpBps,
    buyIn: minor(buyIn),
  });

  it("names only what is not the default", () => {
    expect(queryOf(choice(65, 0, 0))).toBe("");
    expect(queryOf(choice(63, 0, 0))).toBe("?age=63");
    expect(queryOf(choice(65, 1_250, 500_050))).toBe(
      "?lump=12.5&buyIn=5000.50",
    );
  });

  it("tells when the server has answered another one", () => {
    expect(isSameChoice(choice(63, 0, 1), choice(63, 0, 1))).toBe(true);
    expect(isSameChoice(choice(63, 0, 1), choice(63, 0, 2))).toBe(false);
    expect(isSameChoice(choice(63, 0, 1), choice(64, 0, 1))).toBe(false);
    expect(isSameChoice(choice(63, 0, 1), choice(63, 5, 1))).toBe(false);
  });
});

describe("taxOf", () => {
  it("rounds so that the figures add up", () => {
    const shown = taxOf({
      canton: { code: "BE", name: "Bern", town: "Bern" },
      married: false,
      ratesOf: 2026,
      payouts: [
        {
          year: 2046,
          pensionFund: minor(10_500_400),
          pillar3a: minor(12_026_400),
          federalTax: minor(303_499),
          cantonalTax: minor(984_499),
          net: minor(21_238_802),
        },
      ],
      tax: minor(1_287_998),
      net: minor(21_238_802),
      savedApart: minor(386_597),
    });
    expect(shown.payouts[0]).toMatchObject({
      pensionFund: 10_500_000,
      pillar3a: 12_026_000,
      federalTax: 303_000,
      cantonalTax: 984_000,
      net: 21_239_000,
    });
    expect(shown).toMatchObject({
      tax: 1_287_000,
      net: 21_239_000,
      savedApart: 387_000,
    });
  });
});

describe("notFound", () => {
  const found = {
    asOf: "2026-01-01",
    savings: minor(1),
    projected: minor(2),
    interestBps: 125,
    yearlyPension: minor(1),
    maxBuyIn: minor(0),
    homeWithdrawal: null,
    early: [{ age: 63, capital: minor(1), yearlyPension: null }],
  };

  it("names what the form still needs", () => {
    expect(notFound(found)).toEqual([]);
    expect(
      notFound({ ...found, asOf: null, maxBuyIn: null, early: [] }),
    ).toEqual(["the date", "maximum buy-in", "retiring earlier"]);
  });
});
