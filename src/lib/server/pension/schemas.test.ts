import { describe, expect, it } from "vitest";
import { parseCertificateForm, parsePensionQuery, parseProfileForm } from ".";

function form(fields: Record<string, string | string[]>) {
  const data = new FormData();
  for (const [key, value] of Object.entries(fields)) {
    for (const v of [value].flat()) data.append(key, v);
  }
  return data;
}

const certificate = {
  accountId: "account-1",
  asOf: "2026-01-01",
  savings: "100'000",
  projected: "400000.50",
};

describe("parseCertificateForm", () => {
  it("reads amounts, fills in the interest and leaves the rest unknown", () => {
    expect(parseCertificateForm(form(certificate))).toEqual({
      ok: true,
      data: {
        id: null,
        accountId: "account-1",
        accountName: null,
        asOf: "2026-01-01",
        savings: 10_000_000,
        projected: 40_000_050,
        interestBps: 125,
        yearlyPension: null,
        maxBuyIn: null,
        homeWithdrawal: null,
        early: [],
      },
    });
  });

  it.each([
    ["1.25", 125],
    ["2 %", 200],
    ["0", 0],
  ])("reads an interest of %s without floats", (interest, bps) => {
    expect(
      parseCertificateForm(form({ ...certificate, interest })),
    ).toMatchObject({ data: { interestBps: bps } });
  });

  it("reads the repeated early rows, youngest first, and skips empty ones", () => {
    const parsed = parseCertificateForm(
      form({
        ...certificate,
        yearlyPension: "20000",
        earlyAge: ["63", "", "60"],
        earlyCapital: ["350000", "", "300000"],
        earlyPension: ["17000", "", "14000"],
      }),
    );
    expect(parsed).toMatchObject({
      data: {
        early: [
          { age: 60, capital: 30_000_000, yearlyPension: 1_400_000 },
          { age: 63, capital: 35_000_000, yearlyPension: 1_700_000 },
        ],
      },
    });
  });

  it.each([
    [{ accountId: "" }, "accountId", "Choose an account or name a new one."],
    [{ asOf: "2026-02-30" }, "asOf", null],
    [{ savings: "" }, "savings", null],
    [{ savings: "-1" }, "savings", "The amount must not be negative."],
    [{ projected: "0" }, "projected", "Enter the projected savings at 65."],
    [
      { interest: "11" },
      "interest",
      "Enter an interest from 0 to 10 percent, e.g. 1.25.",
    ],
    [
      { earlyAge: "57", earlyCapital: "1" },
      "earlyAge",
      "Enter an age from 58 to 64.",
    ],
    [
      { earlyAge: ["60", "60"], earlyCapital: ["1", "2"] },
      "earlyAge",
      "Enter each age only once.",
    ],
    [{ earlyAge: "60" }, "earlyCapital", null],
    [
      { earlyAge: "60", earlyCapital: "1", earlyPension: "1" },
      "earlyPension",
      "Leave the pension empty: the certificate has no yearly pension at 65.",
    ],
    [
      { yearlyPension: "1", earlyAge: "60", earlyCapital: "1" },
      "earlyPension",
      "Enter the yearly pension at every earlier age too.",
    ],
  ])("refuses %o", (over, field, message) => {
    const parsed = parseCertificateForm(form({ ...certificate, ...over }));
    expect(parsed.ok).toBe(false);
    if (parsed.ok) return;
    expect(Object.keys(parsed.errors)).toEqual([field]);
    if (message) expect(parsed.errors[field]).toEqual([message]);
  });
});

describe("parseProfileForm", () => {
  it("drops what belongs to another way of filling in the AHV", () => {
    expect(
      parseProfileForm(
        form({
          birthMonth: "1985-04",
          ahvSource: "none",
          ahvMonthly: "nonsense",
          ahvIncome: "80000",
          ahvMissingYears: "3",
          monthlySpending: "0",
        }),
      ),
    ).toEqual({
      ok: true,
      data: {
        birthMonth: "1985-04",
        ahvSource: "none",
        ahvMonthly: null,
        ahvIncome: null,
        ahvMissingYears: 0,
        monthlySpending: null,
      },
    });
  });

  it("accepts an empty form", () => {
    expect(parseProfileForm(form({}))).toMatchObject({
      ok: true,
      data: { birthMonth: null, ahvSource: null },
    });
  });

  it.each([
    [{ birthMonth: "1985-13" }, "birthMonth"],
    [{ birthMonth: "2999-01" }, "birthMonth"],
    [{ ahvSource: "guess" }, "ahvSource"],
    [{ ahvSource: "amount" }, "ahvMonthly"],
    [{ ahvSource: "estimate" }, "ahvIncome"],
    [
      { ahvSource: "estimate", ahvIncome: "1", ahvMissingYears: "45" },
      "ahvMissingYears",
    ],
    [{ monthlySpending: "a lot" }, "monthlySpending"],
  ])("refuses %o", (fields, field) => {
    const parsed = parseProfileForm(form(fields));
    expect(parsed.ok).toBe(false);
    if (!parsed.ok) expect(Object.keys(parsed.errors)).toEqual([field]);
  });
});

describe("parsePensionQuery", () => {
  const parse = (query: string) =>
    parsePensionQuery(new URLSearchParams(query));

  it("reads the choice", () => {
    expect(parse("age=63&lump=25&buyIn=5000")).toEqual({
      age: 63,
      lumpBps: 2_500,
      buyIn: 500_000,
    });
  });

  it.each(["", "age=old&lump=200&buyIn=-5", "age=6.5&lump=-1&buyIn=much"])(
    "falls back to the defaults: %s",
    (query) => {
      expect(parse(query)).toEqual({ age: null, lumpBps: 0, buyIn: 0 });
    },
  );
});
