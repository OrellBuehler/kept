import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import { EXAMPLE_IBAN } from "$lib/testing/fixtures/bill-identifiers";
import {
  annualCost,
  counterpartyKey,
  detectSeries,
  expectedDates,
  monthlyCost,
  priceChange,
  type DetectInput,
} from "./detect";

function tx(
  bookingDate: string,
  amount: number,
  over: Partial<DetectInput> = {},
): DetectInput {
  return {
    bookingDate,
    amount: minor(amount),
    currency: "CHF",
    counterpartyName: "Example Streaming",
    counterpartyIban: null,
    description: null,
    reversal: false,
    ...over,
  };
}

const monthly = (
  day: string,
  amounts: number[],
  over: Partial<DetectInput> = {},
) =>
  amounts.map((a, i) =>
    tx(`2026-${String(i + 1).padStart(2, "0")}-${day}`, a, over),
  );

describe("counterpartyKey", () => {
  it("prefers the IBAN, then the name, then the description", () => {
    const base = {
      counterpartyIban: null,
      counterpartyName: null,
      description: null,
    };
    expect(
      counterpartyKey({
        ...base,
        counterpartyIban: "ch93 0076 2011 6238 5295 7",
        counterpartyName: "X",
      }),
    ).toBe(`iban:${EXAMPLE_IBAN}`);
    expect(
      counterpartyKey({ ...base, counterpartyName: "Café  Müller 1234" }),
    ).toBe("name:cafe muller");
    expect(counterpartyKey({ ...base, description: "Gym fee 04/26" })).toBe(
      "desc:gym fee",
    );
    expect(counterpartyKey(base)).toBeNull();
  });
});

describe("detectSeries", () => {
  it("detects a monthly subscription", () => {
    const [s] = detectSeries(monthly("05", [-1290, -1290, -1290, -1290]));
    expect(s).toMatchObject({
      cadence: "monthly",
      name: "Example Streaming",
      currency: "CHF",
      amount: -1290,
      firstDate: "2026-01-05",
      lastDate: "2026-04-05",
      occurrences: 4,
    });
  });

  it("detects weekly, quarterly and yearly cadences", () => {
    const weekly = [
      "2026-01-02",
      "2026-01-09",
      "2026-01-16",
      "2026-01-23",
      "2026-01-30",
    ].map((d) => tx(d, -500, { counterpartyName: "Weekly Co" }));
    const quarterly = [
      "2025-10-15",
      "2026-01-15",
      "2026-04-15",
      "2026-07-15",
    ].map((d) => tx(d, -8000, { counterpartyName: "Quarterly Co" }));
    const yearly = ["2024-03-01", "2025-03-02", "2026-03-01"].map((d) =>
      tx(d, -12000, { counterpartyName: "Yearly Co" }),
    );
    const found = detectSeries([...weekly, ...quarterly, ...yearly]);
    expect(Object.fromEntries(found.map((s) => [s.name, s.cadence]))).toEqual({
      "Weekly Co": "weekly",
      "Quarterly Co": "quarterly",
      "Yearly Co": "yearly",
    });
  });

  it("needs enough occurrences", () => {
    expect(detectSeries(monthly("05", [-1290, -1290]))).toEqual([]);
    expect(detectSeries([tx("2026-01-05", -1000)])).toEqual([]);
  });

  it("ignores irregular gaps", () => {
    const rows = [
      "2026-01-03",
      "2026-01-19",
      "2026-03-30",
      "2026-04-02",
      "2026-07-21",
    ].map((d) => tx(d, -1000));
    expect(detectSeries(rows)).toEqual([]);
  });

  it("keeps a series with a missing month", () => {
    const rows = [
      "2026-01-05",
      "2026-02-05",
      "2026-04-05",
      "2026-05-05",
      "2026-06-05",
    ].map((d) => tx(d, -1290));
    const [s] = detectSeries(rows);
    expect(s).toMatchObject({ cadence: "monthly", occurrences: 5 });
  });

  it("tolerates bank-day jitter in the booking date", () => {
    const rows = [
      "2026-01-30",
      "2026-03-02",
      "2026-03-31",
      "2026-04-30",
      "2026-06-01",
    ].map((d) => tx(d, -4500));
    expect(detectSeries(rows)[0]?.cadence).toBe("monthly");
  });

  it("follows amount drift and one-off outliers", () => {
    const rows = [
      ...monthly("10", [-9000, -9200, -8900, -9100]),
      tx("2026-05-10", -90000),
    ];
    const [s] = detectSeries(rows);
    expect(s).toMatchObject({
      cadence: "monthly",
      occurrences: 4,
      lastAmount: -9100,
    });
  });

  it("reports a price change through the previous amount", () => {
    const [s] = detectSeries(monthly("05", [-1290, -1290, -1290, -1490]));
    expect(s).toMatchObject({ lastAmount: -1490, previousAmount: -1290 });
    expect(priceChange(s!.lastAmount, s!.previousAmount)).toEqual({
      previous: -1290,
      latest: -1490,
      delta: -200,
    });
  });

  it("splits groups by currency", () => {
    const rows = [
      ...monthly("05", [-1000, -1000, -1000]),
      ...monthly("07", [-1000, -1000, -1000], { currency: "EUR" }),
    ];
    const found = detectSeries(rows);
    expect(found.map((s) => s.currency).sort()).toEqual(["CHF", "EUR"]);
  });

  it("groups by IBAN even when the name varies", () => {
    const iban = EXAMPLE_IBAN;
    const rows = [
      tx("2026-01-05", -2000, {
        counterpartyIban: iban,
        counterpartyName: "Landlord AG",
      }),
      tx("2026-02-05", -2000, {
        counterpartyIban: iban,
        counterpartyName: "LANDLORD AG Zurich",
      }),
      tx("2026-03-05", -2000, {
        counterpartyIban: iban,
        counterpartyName: null,
      }),
    ];
    const [s] = detectSeries(rows);
    expect(s).toMatchObject({
      occurrences: 3,
      counterpartyIban: iban,
      name: "LANDLORD AG Zurich",
    });
  });

  it("separates income from payments to the same payee", () => {
    const rows = [
      ...monthly("25", [500000, 500000, 500000], {
        counterpartyName: "Employer",
      }),
      ...monthly("26", [-500, -500, -500], { counterpartyName: "Employer" }),
    ];
    const found = detectSeries(rows);
    expect(found.map((s) => s.amount).sort((a, b) => a - b)).toEqual([
      -500, 500000,
    ]);
  });

  it("lets a refund cancel the payment it reverses", () => {
    const rows = [
      tx("2026-01-05", -1290),
      tx("2026-02-05", -1290),
      tx("2026-03-05", -1290),
      tx("2026-03-12", 1290),
      tx("2026-04-05", -1290),
    ];
    const [s] = detectSeries(rows);
    expect(s).toMatchObject({ occurrences: 3, lastDate: "2026-04-05" });
    expect(s!.firstDate).toBe("2026-01-05");
  });

  it("drops reversal rows that have no counterpart", () => {
    const rows = [
      ...monthly("05", [-1290, -1290, -1290]),
      tx("2026-04-06", -1290, { reversal: true }),
    ];
    const [s] = detectSeries(rows);
    expect(s?.occurrences).toBe(3);
  });

  it("skips rows without any payee information", () => {
    const rows = monthly("05", [-1000, -1000, -1000], {
      counterpartyName: null,
      description: null,
    });
    expect(detectSeries(rows)).toEqual([]);
  });
});

/** One payment per month on the 5th, starting January 2025. */
const run = (amounts: number[], over: Partial<DetectInput> = {}) =>
  amounts.map((a, i) =>
    tx(
      `${2025 + Math.floor(i / 12)}-${String((i % 12) + 1).padStart(2, "0")}-05`,
      a,
      over,
    ),
  );

const times = (n: number, amount: number) =>
  Array.from<number>({ length: n }).fill(amount);

describe("detectSeries after a price jump", () => {
  it.each([1, 2, 5, 6, 7, 12])(
    "keeps one series with %i payments at the new price",
    (n) => {
      const found = detectSeries(run([...times(6, -1000), ...times(n, -1500)]));
      expect(found).toEqual([
        expect.objectContaining({
          key: "name:example streaming|CHF|out",
          cadence: "monthly",
          firstDate: "2025-01-05",
          occurrences: 6 + n,
          amount: -1500,
          lastAmount: -1500,
          previousAmount: n === 1 ? -1000 : -1500,
        }),
      ]);
    },
  );

  it.each([
    ["a doubling", -1000, -2000],
    ["a price halved", -3000, -1500],
  ])("follows %s with as many payments on both sides", (_, before, after) => {
    const [s] = detectSeries(run([...times(4, before), ...times(4, after)]));
    expect(s).toMatchObject({ occurrences: 8, lastAmount: after });
  });

  it("follows a yearly fee that rises by half", () => {
    const rows = [
      tx("2023-03-01", -10000),
      tx("2024-03-01", -10000),
      tx("2025-03-01", -10000),
      tx("2026-03-04", -15000),
    ];
    expect(detectSeries(rows)[0]).toMatchObject({
      cadence: "yearly",
      occurrences: 4,
      lastAmount: -15000,
      previousAmount: -10000,
    });
  });

  it("follows several rises in a row", () => {
    const [s] = detectSeries(
      run([...times(3, -1000), ...times(3, -1600), ...times(3, -2600)]),
    );
    expect(s).toMatchObject({ occurrences: 9, lastAmount: -2600 });
  });

  it("takes a jumped payment only around the expected date", () => {
    const base = run(times(6, -1000));
    const late = detectSeries([...base, tx("2025-07-09", -1500)]);
    expect(late[0]).toMatchObject({ occurrences: 7, lastAmount: -1500 });
    const off = detectSeries([...base, tx("2025-07-19", -1500)]);
    expect(off[0]).toMatchObject({ occurrences: 6, lastAmount: -1000 });
  });

  it("leaves out an amount of more than three times the price", () => {
    const [s] = detectSeries(run([...times(6, -1000), -3100]));
    expect(s).toMatchObject({ occurrences: 6, lastAmount: -1000 });
  });

  it("does not jump again from a price seen only once", () => {
    const [s] = detectSeries(run([...times(4, -1000), -2500, -6000]));
    expect(s).toMatchObject({ occurrences: 5, lastAmount: -2500 });
  });

  it("does not keep a cancelled series alive with unrelated purchases", () => {
    const rows = [
      ...run(times(12, -990)),
      tx("2026-01-07", -2500),
      tx("2026-02-04", -1350),
      tx("2026-03-08", -2800),
      tx("2026-04-06", -450),
    ];
    const [s] = detectSeries(rows);
    expect(s).toMatchObject({ occurrences: 13, lastDate: "2026-01-07" });
  });

  it("does not report the usual price after a single spike as a drop", () => {
    const phone = [-5000, -5100, -5250, -5000, -5150, -5200];
    const [s] = detectSeries(run([...phone, -14000, -5100]));
    expect(s).toMatchObject({
      occurrences: 8,
      amount: -5100,
      lastAmount: -5100,
      previousAmount: -5200,
    });
  });

  it("reports the return from a price paid twice", () => {
    const [s] = detectSeries(run([...times(6, -1000), -1500, -1500, -1000]));
    expect(s).toMatchObject({ lastAmount: -1000, previousAmount: -1500 });
  });

  it("finds nothing in irregular purchases at one shop", () => {
    const rows = (
      [
        ["2026-01-03", -8420],
        ["2026-01-09", -2310],
        ["2026-01-12", -15600],
        ["2026-01-27", -4490],
        ["2026-02-02", -6720],
        ["2026-02-19", -990],
        ["2026-02-21", -13250],
        ["2026-03-15", -3380],
        ["2026-03-18", -7810],
        ["2026-04-01", -2050],
        ["2026-05-11", -5120],
        ["2026-05-13", -5090],
      ] as const
    ).map(([date, amount]) => tx(date, amount));
    expect(detectSeries(rows)).toEqual([]);
  });

  it("does not swallow other purchases from the same payee", () => {
    const rows = [
      ...run(times(6, -1000)),
      tx("2025-02-17", -1800),
      tx("2025-04-22", -2400),
      tx("2025-07-20", -2000),
    ];
    const [s] = detectSeries(rows);
    expect(s).toMatchObject({
      occurrences: 6,
      lastDate: "2025-06-05",
      lastAmount: -1000,
    });
  });

  it("ignores a large one-off purchase between two payments", () => {
    const rows = [...run(times(6, -1000)), tx("2025-03-20", -19900)];
    const [s] = detectSeries(rows);
    expect(s).toMatchObject({ occurrences: 6, previousAmount: -1000 });
  });

  it("does not fill a skipped payment with a large purchase", () => {
    const rows = [
      ...run(times(3, -1000)),
      tx("2025-04-05", -19900),
      tx("2025-05-05", -1000),
    ];
    const [s] = detectSeries(rows);
    expect(s).toMatchObject({
      occurrences: 4,
      lastAmount: -1000,
      previousAmount: -1000,
    });
  });

  it("is not extended by a refunded charge or by a refund", () => {
    const rows = [
      ...run(times(6, -1000)),
      tx("2025-07-05", -1500),
      tx("2025-07-12", 1500),
      tx("2025-08-05", 500),
    ];
    const found = detectSeries(rows);
    expect(found).toHaveLength(1);
    expect(found[0]).toMatchObject({ occurrences: 6, lastAmount: -1000 });
  });
});

describe("detectSeries for income with a one-off amount", () => {
  const salary = 500_000;
  const usual = (rows: DetectInput[]) => {
    const found = detectSeries(rows);
    expect(found).toHaveLength(1);
    const s = found[0]!;
    return { ...s, change: priceChange(s.lastAmount, s.previousAmount) };
  };

  it.each([
    ["a 13th salary", 1_000_000],
    ["a bonus of a quarter and more", 650_000],
    ["three times the salary", 1_500_000],
    ["less after unpaid leave", 250_000],
  ])("keeps the usual amount after %s", (_, amount) => {
    const rows = run([...times(11, salary), amount]);
    expect(usual(rows)).toMatchObject({
      amount: salary,
      lastAmount: amount,
      lastDate: "2025-12-05",
      occurrences: 12,
      change: null,
    });
  });

  it("does not report the next normal salary as a drop", () => {
    const rows = run([...times(11, salary), 1_000_000, salary]);
    expect(usual(rows)).toMatchObject({
      amount: salary,
      lastAmount: salary,
      occurrences: 13,
      change: null,
    });
  });

  it("takes a raise of more than a quarter once it is paid twice", () => {
    const after = (n: number) =>
      usual(run([...times(6, salary), ...times(n, 700_000)]));
    expect(after(1)).toMatchObject({ amount: salary, change: null });
    expect(after(2)).toMatchObject({
      amount: 700_000,
      change: { previous: salary, latest: 700_000, delta: 200_000 },
    });
    expect(after(3)).toMatchObject({ amount: 700_000, change: null });
    expect(after(9)).toMatchObject({ amount: 700_000, occurrences: 15 });
  });

  it("shows a raise within a quarter at once", () => {
    const rows = run([...times(6, salary), 550_000]);
    expect(usual(rows)).toMatchObject({
      amount: 550_000,
      change: { previous: salary, latest: 550_000 },
    });
  });

  it("keeps the usual amount with half a 13th salary in June and December", () => {
    const year = [...times(5, salary), 750_000, ...times(5, salary), 750_000];
    expect(usual(run(year))).toMatchObject({ amount: salary, change: null });
    expect(usual(run([...year, ...year.slice(0, 7)]))).toMatchObject({
      amount: salary,
      occurrences: 19,
      change: null,
    });
  });

  it("goes on after a one-off that follows a confirmed raise", () => {
    const rows = run([
      ...times(8, salary),
      ...times(3, 700_000),
      1_400_000,
      700_000,
    ]);
    expect(usual(rows)).toMatchObject({
      amount: 700_000,
      lastDate: "2026-01-05",
      occurrences: 13,
      change: null,
    });
  });

  it.each([
    ["on the same day", "2025-12-05", salary],
    ["on the same day with another amount", "2025-12-05", 460_000],
    ["in the middle of the month", "2025-11-19", salary],
    ["shortly after the salary", "2025-12-09", 460_000],
  ])("leaves a 13th salary paid on its own %s aside", (_, date, amount) => {
    const rows = [...run(times(12, salary)), tx(date, amount)];
    expect(usual(rows)).toMatchObject({
      amount: salary,
      lastAmount: salary,
      lastDate: "2025-12-05",
      change: null,
    });
    expect(usual([...rows, tx("2026-01-05", salary)])).toMatchObject({
      amount: salary,
      lastDate: "2026-01-05",
      change: null,
    });
  });

  it("finds a young series despite a 13th salary paid on its own", () => {
    const rows = [...run(times(5, salary)), tx("2025-04-19", salary)];
    expect(usual(rows)).toMatchObject({
      cadence: "monthly",
      amount: salary,
      lastDate: "2025-05-05",
      change: null,
    });
  });

  it("leaves half a 13th salary paid on its own aside", () => {
    const rows = [
      ...run(times(12, salary)),
      tx("2025-06-05", 250_000),
      tx("2025-12-19", 250_000),
    ];
    expect(usual(rows)).toMatchObject({
      amount: salary,
      lastDate: "2025-12-05",
      occurrences: 12,
      change: null,
    });
  });
});

describe("expectedDates", () => {
  it("counts from the last payment and clamps month ends without drifting", () => {
    expect(
      expectedDates("2026-01-31", "monthly", "2026-02-01", "2026-05-31"),
    ).toEqual(["2026-02-28", "2026-03-31", "2026-04-30", "2026-05-31"]);
  });

  it("includes both bounds and excludes the last payment itself", () => {
    expect(
      expectedDates("2026-01-05", "weekly", "2026-01-12", "2026-01-26"),
    ).toEqual(["2026-01-12", "2026-01-19", "2026-01-26"]);
    expect(
      expectedDates("2026-01-05", "weekly", "2026-01-05", "2026-01-05"),
    ).toEqual([]);
  });

  it("steps quarterly and yearly", () => {
    expect(
      expectedDates("2026-01-15", "quarterly", "2026-02-01", "2026-12-31"),
    ).toEqual(["2026-04-15", "2026-07-15", "2026-10-15"]);
    expect(
      expectedDates("2026-03-01", "yearly", "2027-01-01", "2028-12-31"),
    ).toEqual(["2027-03-01", "2028-03-01"]);
  });
});

describe("costs and price change", () => {
  it("annualises each cadence exactly", () => {
    expect(annualCost(minor(-1000), "weekly")).toBe(-52000);
    expect(annualCost(minor(-1000), "monthly")).toBe(-12000);
    expect(annualCost(minor(-1000), "quarterly")).toBe(-4000);
    expect(annualCost(minor(-1000), "yearly")).toBe(-1000);
    expect(monthlyCost(minor(-1000), "yearly")).toBe(-83);
  });

  it("ignores changes of 1% or less", () => {
    expect(priceChange(minor(-10050), minor(-10000))).toBeNull();
    expect(priceChange(minor(-10000), null)).toBeNull();
    expect(priceChange(minor(-10200), minor(-10000))?.delta).toBe(-200);
  });
});
