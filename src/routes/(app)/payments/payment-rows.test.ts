import { describe, expect, it } from "vitest";
import { formatIban, maskIban } from "$lib/iban";
import { minor } from "$lib/money";
import type { TransactionView } from "$lib/server/ledger/transactions";
import {
  EXAMPLE_IBAN,
  EXAMPLE_QRR,
} from "$lib/testing/fixtures/bill-identifiers";
import { toPaymentRow } from "./payment-rows";

const tx = {
  id: "t1",
  bookingDate: "2026-05-04",
  amount: minor(-1000),
  counterpartyName: "Example Payee",
  counterpartyIban: EXAMPLE_IBAN,
  description: null,
  note: null,
  reference: EXAMPLE_QRR,
  categoryId: null,
  transfer: null,
} as unknown as TransactionView;

const extra = (search: string, displayIban: (i: string) => string | null) =>
  toPaymentRow(tx, { categories: [], currency: "CHF", search, displayIban })
    .extra;

describe("the matched line of a payment row", () => {
  it("shows a reference typed in groups", () => {
    const grouped = EXAMPLE_QRR.replace(/(.{5})(?=.)/g, "$1 ");
    expect(extra(grouped, formatIban)).toBe(EXAMPLE_QRR);
  });

  it("shows an IBAN hit only in the form the user chose", () => {
    const typed = formatIban(EXAMPLE_IBAN);
    expect(extra(typed, formatIban)).toBe(typed);
    expect(extra(typed, maskIban)).toBe(maskIban(EXAMPLE_IBAN));
    expect(extra(typed, () => null)).toBeNull();
  });

  it("stays empty when the title already matches or nothing does", () => {
    expect(extra("payee", formatIban)).toBeNull();
    expect(extra("   ", formatIban)).toBeNull();
    expect(extra("no such text", formatIban)).toBeNull();
  });
});

describe("the receipt mark of a payment row", () => {
  const row = (receipts?: number) =>
    toPaymentRow(tx, {
      categories: [],
      currency: "CHF",
      receipts,
      displayIban: formatIban,
    });

  it("is set when files are attached", () => {
    expect(row(2).receipt).toBe(true);
    expect(row(0).receipt).toBe(false);
    expect(row().receipt).toBe(false);
  });
});

describe("the category of a split payment", () => {
  const row = (splits: unknown[]) =>
    toPaymentRow({ ...tx, splits } as TransactionView, {
      categories: [],
      currency: "CHF",
      accountName: "Everyday",
      displayIban: formatIban,
    });

  it("counts the parts after the main category", () => {
    const split = row([{}, {}]);
    expect(split.meta).toEqual(["Uncategorized", "Everyday"]);
    expect(split.more).toEqual({ at: 0, count: 2 });
  });

  it("says nothing extra when not split", () => {
    expect(row([]).more).toBeUndefined();
  });
});
