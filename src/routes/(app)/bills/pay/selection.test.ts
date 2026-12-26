import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import {
  convertedCurrencies,
  fileName,
  groupBills,
  initialSelection,
  nextWorkingDay,
  readableAddresses,
  totals,
  weekendMove,
} from "./selection";

const bill = (id: string, over = {}) => ({
  id,
  problems: [],
  maybePaid: false,
  lastFile: null,
  overdue: false,
  dueDate: "2026-12-30" as string | null,
  currency: "CHF",
  remaining: minor(1000),
  documentId: null as string | null,
  ...over,
});

const noAddress = { code: "no_address" as const, message: "Add it." };
const noIban = { code: "no_iban" as const, message: "Add it." };

const TODAY = "2026-12-24";

describe("payment file selection", () => {
  it("ticks what is overdue or due within 30 days", () => {
    const bills = [
      bill("overdue", { overdue: true, dueDate: "2026-11-01" }),
      bill("soon", { dueDate: "2027-01-23" }),
      bill("later", { dueDate: "2027-01-24" }),
      bill("undated", { dueDate: null }),
      bill("paid", { maybePaid: true }),
      bill("filed", { lastFile: { createdAt: 0, executionDate: TODAY } }),
      bill("blocked", { problems: [noIban] }),
    ];
    expect(initialSelection(bills, [], TODAY)).toEqual(["overdue", "soon"]);
    expect(initialSelection(bills, ["later"], TODAY)).toEqual(["later"]);
  });

  it("groups bills and finds addresses to read", () => {
    const bills = [
      bill("ok"),
      bill("pdf", { problems: [noAddress], documentId: "d" }),
      bill("typed", { problems: [noAddress] }),
      bill("more", { problems: [noAddress, noIban], documentId: "d" }),
    ];
    const { payable, blocked } = groupBills(bills);
    expect(payable.map((b) => b.id)).toEqual(["ok"]);
    expect(blocked.map((b) => b.id)).toEqual(["pdf", "typed", "more"]);
    expect(readableAddresses(bills)).toEqual(["pdf"]);
  });

  it("adds up each currency in minor units", () => {
    expect(
      totals([
        bill("a", { remaining: minor(10) }),
        bill("b", { currency: "EUR", remaining: minor(5) }),
        bill("c", { remaining: minor(20) }),
      ]),
    ).toEqual([
      { currency: "CHF", amount: 30 },
      { currency: "EUR", amount: 5 },
    ]);
    expect(totals([])).toEqual([]);
    expect(
      convertedCurrencies([bill("a"), bill("b", { currency: "EUR" })], "CHF"),
    ).toEqual(["EUR"]);
  });

  it("moves weekends to Monday", () => {
    expect(weekendMove("2026-12-26")).toBe("2026-12-28");
    expect(weekendMove("2026-12-27")).toBe("2026-12-28");
    expect(weekendMove("2026-12-28")).toBeNull();
    expect(weekendMove("")).toBeNull();
    expect(nextWorkingDay("2026-12-25")).toBe("2026-12-28");
    expect(nextWorkingDay("2026-12-28")).toBe("2026-12-29");
  });

  it("takes the file name from the header", () => {
    expect(fileName('attachment; filename="a.xml"', "b.xml")).toBe("a.xml");
    expect(fileName(null, "b.xml")).toBe("b.xml");
  });
});
