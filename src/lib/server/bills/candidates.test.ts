import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import type { HiddenField } from "$lib/api-tokens";
import { LedgerError } from "$lib/server/ledger/errors";
import { createTestUser } from "$lib/testing/auth";
import { seedBill } from "$lib/testing/bills";
import { useTestDB } from "$lib/testing/db";
import {
  EXAMPLE_IBAN,
  EXAMPLE_IBAN_THIRD,
  EXAMPLE_SCOR,
  EXAMPLE_SCOR_FORMATTED,
} from "$lib/testing/fixtures/bill-identifiers";
import { seedAccount, seedImportedTransaction } from "$lib/testing/ledger";
import { allocate } from "./allocations";
import { candidateTransactions } from "./candidates";

async function setup() {
  const u = await createTestUser();
  const account = await seedAccount(u.id);
  const pay = (
    cents: number,
    day: number,
    over: Parameters<typeof seedImportedTransaction>[2] = {},
  ) =>
    seedImportedTransaction(u.id, account.id, {
      amount: minor(-cents),
      bookingDate: `2026-09-${String(day).padStart(2, "0")}`,
      ...over,
    });
  return { u, account, pay };
}

const bill = (userId: string, over: Parameters<typeof seedBill>[1] = {}) =>
  seedBill(userId, {
    creditorName: "Example Dental",
    creditorIban: EXAMPLE_IBAN,
    amount: minor(28500),
    reference: EXAMPLE_SCOR,
    referenceType: "SCOR",
    ...over,
  });

const restricted = (...hiddenFields: HiddenField[]) => ({
  visibility: { categoryIds: null, accountIds: null, hiddenFields },
});

const flags = (
  items: Awaited<ReturnType<typeof candidateTransactions>>["items"],
) => items.map((i) => [i.id, i.sameAmount, i.sameCreditor]);

async function tiers() {
  const s = await setup();
  const b = await bill(s.u.id);
  const reference = await s.pay(100, 1, { reference: EXAMPLE_SCOR_FORMATTED });
  const both = await s.pay(28500, 2, {
    counterpartyName: "EXAMPLE DENTAL AG",
  });
  const amount = await s.pay(28500, 3, { counterpartyName: "Sample Grocer" });
  const creditor = await s.pay(200, 4, { counterpartyIban: EXAMPLE_IBAN });
  const rest = await s.pay(300, 5, {
    counterpartyName: "Sample Grocer",
    counterpartyIban: EXAMPLE_IBAN_THIRD,
  });
  return { ...s, b, reference, both, amount, creditor, rest };
}

describe("candidateTransactions ranking", () => {
  useTestDB();

  it("lists reference, amount and creditor, amount, creditor, then the rest", async () => {
    const t = await tiers();
    const { items } = await candidateTransactions(t.u.id, t.b.id);
    expect(flags(items)).toEqual([
      [t.reference.id, false, true],
      [t.both.id, true, true],
      [t.amount.id, true, false],
      [t.creditor.id, false, true],
      [t.rest.id, false, false],
    ]);
  });

  it("orders a tier by booking date, newest first, then id", async () => {
    const { u, pay } = await setup();
    const b = await bill(u.id);
    const old = await pay(28500, 1);
    const same = [await pay(28500, 8), await pay(28500, 8)];
    const newer = await pay(100, 20);
    const { items } = await candidateTransactions(u.id, b.id);
    expect(items.map((i) => i.id)).toEqual([
      ...same
        .map((t) => t.id)
        .sort()
        .reverse(),
      old.id,
      newer.id,
    ]);
  });

  it("keeps the order across pages without repeats", async () => {
    const t = await tiers();
    for (let day = 6; day <= 12; day++) await t.pay(400, day);
    const all = await candidateTransactions(t.u.id, t.b.id);
    const paged: string[] = [];
    for (let page = 1; page <= 6; page++) {
      const r = await candidateTransactions(t.u.id, t.b.id, {
        page,
        pageSize: 2,
      });
      expect(r).toMatchObject({ page, total: 12, pageCount: 6 });
      paged.push(...r.items.map((i) => i.id));
    }
    expect(paged).toEqual(all.items.map((i) => i.id));
    expect(new Set(paged).size).toBe(12);
  });

  it("compares what is left of a payment with what remains on a partly paid bill", async () => {
    const { u, pay } = await setup();
    const b = await bill(u.id, { creditorIban: null });
    const paid = await pay(8500, 1);
    await allocate(u.id, b.id, paid.id, minor(8500), "user");
    const other = await seedBill(u.id);
    const shared = await pay(25000, 2);
    await allocate(u.id, other.id, shared.id, minor(5000), "user");
    const full = await pay(28500, 3);
    expect(flags((await candidateTransactions(u.id, b.id)).items)).toEqual([
      [shared.id, true, false],
      [full.id, false, false],
    ]);
  });

  it("has no amount match for an open-amount bill", async () => {
    const { u, pay } = await setup();
    const b = await bill(u.id, { amount: null });
    const creditor = await pay(28500, 1, {
      counterpartyName: "Example Dental",
    });
    const newer = await pay(28500, 2);
    expect(flags((await candidateTransactions(u.id, b.id)).items)).toEqual([
      [creditor.id, false, true],
      [newer.id, false, false],
    ]);
  });

  it("ranks incoming payments for a credit note", async () => {
    const { u, pay } = await setup();
    const b = await bill(u.id, { kind: "credit_note", amount: minor(2000) });
    await pay(2000, 9);
    const match = await pay(-2000, 1, { counterpartyName: "example dental" });
    const newer = await pay(-300, 2);
    expect(flags((await candidateTransactions(u.id, b.id)).items)).toEqual([
      [match.id, true, true],
      [newer.id, false, false],
    ]);
  });

  it("matches names either way round, but not on a few characters or wildcards", async () => {
    const { u, pay } = await setup();
    const match = async (creditorName: string, counterpartyName: string) => {
      const b = await seedBill(u.id, { creditorName });
      const tx = await pay(1, 1, { counterpartyName });
      const { items } = await candidateTransactions(u.id, b.id, {
        pageSize: 100,
      });
      return items.find((i) => i.id === tx.id)!.sameCreditor;
    };
    expect(await match("Example Dental Practice", "dental practice")).toBe(
      true,
    );
    expect(await match("Dental", "Example Dental AG")).toBe(true);
    expect(await match("Abc", "ABC")).toBe(true);
    expect(await match("Abc", "Abcdef Stores")).toBe(false);
    expect(await match("Example Dental", "Den")).toBe(false);
    expect(await match("Example Dental", "")).toBe(false);
    expect(await match("Ex_mple", "Example")).toBe(false);
    expect(await match("100% Fit", "1000 Fit")).toBe(false);
    expect(await match("Sample Shop", "Sam%Shop")).toBe(false);
    expect(await match("Müller Beispiel", "MÜLLER BEISPIEL")).toBe(true);
    expect(await match("MÜLLER BEISPIEL", "Müller Beispiel AG")).toBe(true);
    expect(await match("Beispiel Käserei", "KÄSEREI")).toBe(true);
  });

  it("needs a structured reference type for a reference match", async () => {
    const { u, pay } = await setup();
    const b = await seedBill(u.id);
    await pay(100, 1, { reference: EXAMPLE_SCOR });
    expect((await candidateTransactions(u.id, b.id)).items[0]).toMatchObject({
      sameCreditor: false,
    });
  });

  it("ranks within a search", async () => {
    const t = await tiers();
    const { items, total } = await candidateTransactions(t.u.id, t.b.id, {
      q: "grocer",
    });
    expect(total).toBe(2);
    expect(items.map((i) => i.id)).toEqual([t.amount.id, t.rest.id]);
  });

  it("does not use hidden amounts", async () => {
    const t = await tiers();
    const { items } = await candidateTransactions(
      t.u.id,
      t.b.id,
      restricted("amounts"),
    );
    expect(flags(items)).toEqual([
      [t.reference.id, false, true],
      [t.creditor.id, false, true],
      [t.both.id, false, true],
      [t.rest.id, false, false],
      [t.amount.id, false, false],
    ]);
  });

  it("does not use hidden counterparties", async () => {
    const t = await tiers();
    const { items } = await candidateTransactions(
      t.u.id,
      t.b.id,
      restricted("counterparties"),
    );
    expect(flags(items)).toEqual([
      [t.reference.id, false, false],
      [t.amount.id, true, false],
      [t.both.id, true, false],
      [t.rest.id, false, false],
      [t.creditor.id, false, false],
    ]);
  });

  it("does not use hidden references and IBANs", async () => {
    const t = await tiers();
    const { items } = await candidateTransactions(
      t.u.id,
      t.b.id,
      restricted("account_numbers"),
    );
    expect(flags(items)).toEqual([
      [t.both.id, true, true],
      [t.amount.id, true, false],
      [t.rest.id, false, false],
      [t.creditor.id, false, false],
      [t.reference.id, false, false],
    ]);
  });

  it("is newest first when everything it could rank by is hidden", async () => {
    const t = await tiers();
    const { items } = await candidateTransactions(
      t.u.id,
      t.b.id,
      restricted("amounts", "counterparties", "account_numbers"),
    );
    expect(flags(items)).toEqual(
      [t.rest, t.creditor, t.amount, t.both, t.reference].map((x) => [
        x.id,
        false,
        false,
      ]),
    );
  });

  it("never ranks in another user's payments", async () => {
    const t = await tiers();
    const other = await setup();
    await other.pay(28500, 15, {
      reference: EXAMPLE_SCOR,
      counterpartyName: "Example Dental",
    });
    const { items, total } = await candidateTransactions(t.u.id, t.b.id);
    expect(total).toBe(5);
    expect(items[0]!.id).toBe(t.reference.id);
    await expect(candidateTransactions(other.u.id, t.b.id)).rejects.toThrow(
      LedgerError,
    );
  });
});
