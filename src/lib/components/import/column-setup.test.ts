import { describe, expect, it } from "vitest";
import {
  answerGap,
  dateFormatFor,
  findColumnGaps,
  gapMessage,
  looksLikeData,
  numberMarksFor,
  SINGLE_FIELDS,
  toPositions,
  type Choices,
} from "./column-setup";

const file = (...names: string[]) =>
  names.map((name, index) => ({ index, name, samples: [] }));

const choices = (
  columns: Partial<Choices["columns"]>,
  description: string[] = [],
): Choices => ({
  columns: {
    ...(Object.fromEntries(
      SINGLE_FIELDS.map((f) => [f, ""]),
    ) as Choices["columns"]),
    ...columns,
  },
  description,
});

const saved = {
  bookingDate: "Date",
  amount: "Amount",
  currency: "Currency",
  externalId: "Entry Ref",
  balance: "Balance",
  description: ["Text", "Memo"],
};

const single = { byIndex: false, amountMode: "single" } as const;

describe("findColumnGaps", () => {
  it("finds nothing when the file has every column, however it is spaced", () => {
    const detected = file(
      "date",
      "AMOUNT",
      " Currency ",
      "Entry  Ref",
      "Balance",
      "Text",
      "Memo",
    );
    expect(findColumnGaps(saved, detected, single)).toEqual([]);
  });

  it("names every column the file lacks and keeps the setup untouched", () => {
    const detected = file("Date", "Amount", "Ccy", "Reference No", "Text");
    const before = structuredClone(saved);
    const gaps = findColumnGaps(saved, detected, single);
    expect(gaps.map((g) => [g.field, g.column, g.optional])).toEqual([
      ["currency", "Currency", true],
      ["description", "Memo", true],
      ["externalId", "Entry Ref", true],
      ["balance", "Balance", true],
    ]);
    expect(saved).toEqual(before);
  });

  it("marks date and amount as columns a file cannot do without", () => {
    const gaps = findColumnGaps(
      { bookingDate: "Date", amount: "Amount" },
      file("Datum", "Betrag"),
      single,
    );
    expect(gaps.map((g) => g.optional)).toEqual([false, false]);
  });

  it("ignores amount columns the chosen layout does not use", () => {
    const gaps = findColumnGaps(
      { bookingDate: "Date", amount: "Gone", credit: "In", debit: "Out" },
      file("Date", "In", "Out"),
      { byIndex: false, amountMode: "split" },
    );
    expect(gaps).toEqual([]);
  });

  it("checks positions against the width of a file without names", () => {
    const gaps = findColumnGaps(
      { bookingDate: "0", amount: "2", currency: 3 },
      file("Column 1", "Column 2", "Column 3"),
      { byIndex: true, amountMode: "single" },
    );
    expect(gaps.map((g) => g.column)).toEqual(["3"]);
    expect(gapMessage(gaps[0]!, { used: true, byIndex: true })).toBe(
      "This file has no column 4 that you used for the currency.",
    );
  });

  it("says in plain words what is missing", () => {
    const [gap] = findColumnGaps(
      { externalId: "Entry Ref" },
      file("Date"),
      single,
    );
    expect(gapMessage(gap!, { used: true, byIndex: false })).toBe(
      "This file has no column “Entry Ref” that you used for the bank's own ID.",
    );
  });
});

describe("answerGap", () => {
  const detected = file("Date", "Amount", "Reference No", "Note");
  const gap = findColumnGaps({ externalId: "Entry Ref" }, detected, single)[0]!;

  it("takes another column or none, and leaves the old choice alone", () => {
    const start = choices({ externalId: "Entry Ref" });

    expect(answerGap(start, gap, "Reference No").columns.externalId).toBe(
      "Reference No",
    );
    expect(answerGap(start, gap, "").columns.externalId).toBe("");
    expect(start.columns.externalId).toBe("Entry Ref");
  });

  it("replaces one description column in place, also on a second answer", () => {
    const memo = findColumnGaps(
      { description: ["Memo", "Date"] },
      detected,
      single,
    )[0]!;
    const start = choices({}, ["Memo", "Date"]);
    const first = answerGap(start, memo, "Note");
    expect(first.description).toEqual(["Note", "Date"]);
    const dropped = answerGap(first, memo, "", "Note");
    expect(dropped.description).toEqual(["Date"]);
    expect(answerGap(dropped, memo, "Note", "").description).toEqual([
      "Date",
      "Note",
    ]);
  });
});

describe("files without column names", () => {
  it("tells a payment from a line of names", () => {
    expect(looksLikeData(["2026-11-02", "Sample Cafe", "-4.50"])).toBe(true);
    expect(looksLikeData(["02.11.2026", "Sample Cafe", "1'850.00"])).toBe(true);
    expect(looksLikeData(["Date", "Amount"])).toBe(false);
    expect(looksLikeData(["Example export"])).toBe(false);
  });

  it("keeps the guessed columns by position", () => {
    const detected = file("2026-11-02", "Sample Cafe", "-4.50");
    const out = toPositions(
      choices({ bookingDate: "2026-11-02", amount: "-4.50" }, ["Sample Cafe"]),
      detected,
    );
    expect(out.columns.bookingDate).toBe("0");
    expect(out.columns.amount).toBe("2");
    expect(out.columns.currency).toBe("");
    expect(out.description).toEqual(["1"]);
  });
});

describe("formats taken from a chosen column", () => {
  it("keeps a date format that already fits", () => {
    expect(dateFormatFor("03/04/2026", "MM/DD/YYYY")).toBe("MM/DD/YYYY");
    expect(dateFormatFor("02.11.2026", "YYYY-MM-DD")).toBe("DD.MM.YYYY");
    expect(dateFormatFor("n/a", "DD.MM.YY")).toBe("DD.MM.YY");
  });

  it("reads the decimal and thousands marks", () => {
    const current = { decimal: ".", thousands: "" };
    expect(numberMarksFor(["-4,50"], current)).toEqual({
      decimal: ",",
      thousands: "",
    });
    expect(numberMarksFor(["1'850,00"], current)).toEqual({
      decimal: ",",
      thousands: "'",
    });
    expect(numberMarksFor(["100"], current)).toEqual(current);
    expect(numberMarksFor(["-4,50"], { decimal: ".", thousands: "," })).toEqual(
      { decimal: ",", thousands: "" },
    );
  });
});
