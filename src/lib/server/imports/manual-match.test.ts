import { describe, expect, it } from "vitest";
import {
  EXAMPLE_IBAN,
  EXAMPLE_IBAN_OTHER,
  EXAMPLE_SCOR,
  EXAMPLE_SCOR_FORMATTED,
} from "$lib/testing/fixtures/bill-identifiers";
import {
  matchManual,
  nameWords,
  type ManualRow,
  type StatementRow,
} from "./manual-match";

const row = (key: string, over: Partial<StatementRow> = {}): StatementRow => ({
  key,
  bookingDate: "2024-03-10",
  valueDate: null,
  amount: -1990,
  counterpartyName: null,
  counterpartyIban: null,
  description: null,
  reference: null,
  ...over,
});

const manual = (id: string, over: Partial<ManualRow> = {}): ManualRow => ({
  id,
  bookingDate: "2024-03-10",
  amount: -1990,
  counterpartyName: null,
  counterpartyIban: null,
  description: null,
  reference: null,
  ...over,
});

const match = (rows: StatementRow[], manuals: ManualRow[]) =>
  Object.fromEntries(matchManual(rows, manuals));

const day = (n: number) => `2024-03-${String(n).padStart(2, "0")}`;

describe("matchManual", () => {
  it.each([
    ["Example Shop", "EXAMPLE SHOP 4321 BASEL"],
    ["Example Shop", "Card purchase EXAMPLESHOP Basel"],
    ["Café Müller", "CAFE MUELLER"],
    ["McExample's", "MCEXAMPLES 0012"],
    ["Muster Bäckerei", "Kartenzahlung MUSTER BAECKEREI AG"],
  ])("recognises %s as %s five days later", (typed, printed) => {
    expect(
      match(
        [row("r", { description: printed, bookingDate: day(15) })],
        [manual("m", { counterpartyName: typed })],
      ),
    ).toEqual({ r: "m" });
  });

  it("needs the same amount and direction", () => {
    const m = [manual("m", { counterpartyName: "Example Shop" })];
    const same = { counterpartyName: "Example Shop" };
    expect(match([row("r", { ...same, amount: -1991 })], m)).toEqual({});
    expect(match([row("r", { ...same, amount: 1990 })], m)).toEqual({});
  });

  it("ends the window after five days, or three when the names have nothing in common", () => {
    const at = (typed: string | null, printed: string | null, date: string) =>
      match(
        [row("r", { counterpartyName: printed, bookingDate: date })],
        [manual("m", { counterpartyName: typed })],
      );
    expect(at("Example Shop", "Example Shop", day(16))).toEqual({});
    expect(at("Lunch", "Example Restaurant", day(13))).toEqual({ r: "m" });
    expect(at("Lunch", "Example Restaurant", day(14))).toEqual({});
    expect(at(null, null, day(7))).toEqual({ r: "m" });
    expect(at(null, null, day(6))).toEqual({});
  });

  it("goes by the value date when that is closer than the booking date", () => {
    expect(
      match(
        [
          row("r", {
            counterpartyName: "Example Shop",
            bookingDate: day(20),
            valueDate: day(11),
          }),
        ],
        [manual("m", { counterpartyName: "Example Shop" })],
      ),
    ).toEqual({ r: "m" });
  });

  it("does not count payment boilerplate, branch numbers or company forms as a name", () => {
    expect([
      ...nameWords("Kartenzahlung TWINT Überweisung 4321 GmbH", "Apple Pay"),
    ]).toEqual([]);
    expect([...nameWords("Invoice 2024017", "Zürich")]).toEqual([
      "invoice",
      "2024017",
      "zurich",
    ]);
  });

  it("prefers the name over the date", () => {
    expect(
      match(
        [
          row("other", { counterpartyName: "Sample Kiosk Basel" }),
          row("same", {
            counterpartyName: "EXAMPLE SHOP BASEL",
            bookingDate: day(12),
          }),
        ],
        [manual("m", { counterpartyName: "Example Shop Basel" })],
      ),
    ).toEqual({ same: "m" });
  });

  it("matches one to one and leaves the rest new", () => {
    const shop = { counterpartyName: "Example Shop" };
    expect(
      match(
        [
          row("a", { ...shop, bookingDate: day(10) }),
          row("b", { ...shop, bookingDate: day(12) }),
        ],
        [manual("m", { ...shop, bookingDate: day(12) })],
      ),
    ).toEqual({ b: "m" });
  });

  it("keeps different IBANs and different structured references apart", () => {
    expect(
      match(
        [row("r", { counterpartyIban: EXAMPLE_IBAN })],
        [manual("m", { counterpartyIban: EXAMPLE_IBAN_OTHER })],
      ),
    ).toEqual({});
    expect(
      match(
        [
          row("r", {
            counterpartyIban: EXAMPLE_IBAN,
            reference: EXAMPLE_SCOR,
          }),
        ],
        [
          manual("m", {
            counterpartyIban: EXAMPLE_IBAN,
            reference: "RF712348231",
          }),
        ],
      ),
    ).toEqual({});
  });

  it("takes the same reference over a different IBAN, however it is typed", () => {
    expect(
      match(
        [
          row("r", {
            counterpartyIban: EXAMPLE_IBAN,
            reference: EXAMPLE_SCOR,
          }),
        ],
        [
          manual("m", {
            counterpartyIban: EXAMPLE_IBAN_OTHER,
            reference: EXAMPLE_SCOR_FORMATTED.toLowerCase(),
          }),
        ],
      ),
    ).toEqual({ r: "m" });
  });

  it.each([
    ["Example Coffee", "EXAMPLE COFFEE 12"],
    ["Coffee", "Sample Bakery"],
  ])(
    "finds a partner for each payment of a long run booked two days later: %s, %s",
    (typed, printed) => {
      const days = Array.from({ length: 20 }, (_, i) => i + 1);
      const found = matchManual(
        days.map((d) =>
          row(`r${String(d).padStart(2, "0")}`, {
            counterpartyName: printed,
            bookingDate: day(d + 2),
          }),
        ),
        days.map((d) =>
          manual(`m${d}`, { counterpartyName: typed, bookingDate: day(d) }),
        ),
      );
      expect(found.size).toBe(20);
      expect(new Set(found.values()).size).toBe(20);
    },
  );

  it("does not move a payment off its reference to make room for another", () => {
    expect(
      match(
        [
          row("r1", {
            counterpartyName: "Alpine Sports",
            reference: "INV-1",
          }),
          row("r2", { counterpartyName: "Sports", bookingDate: day(14) }),
        ],
        [
          manual("h", { counterpartyName: "Sports", reference: "INV-1" }),
          manual("x", { counterpartyName: "Alpine" }),
        ],
      ),
    ).toEqual({ r1: "h" });
  });

  it("does not move a matched payment to make room for an unrelated one", () => {
    expect(
      match(
        [
          row("shop", { counterpartyName: "Example Shop" }),
          row("kiosk", {
            counterpartyName: "Sample Kiosk",
            bookingDate: day(13),
          }),
        ],
        [
          manual("m1", { counterpartyName: "Example Shop" }),
          manual("m2", { counterpartyName: "Lunch", bookingDate: day(9) }),
        ],
      ),
    ).toEqual({ shop: "m1" });
  });
});
