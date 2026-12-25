import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import { createTestUser } from "$lib/testing/auth";
import { seedBill } from "$lib/testing/bills";
import { useTestDB } from "$lib/testing/db";
import {
  EXAMPLE_IBAN,
  EXAMPLE_IBAN_OTHER,
} from "$lib/testing/fixtures/bill-identifiers";
import {
  seedAccount,
  seedImportedTransaction,
  seedInstitution,
} from "$lib/testing/ledger";
import { SEARCH_LIMITS, searchEverything } from "./search";

useTestDB();

const grouped = (iban: string) => iban.replace(/(.{4})/g, "$1 ").trim();

async function world() {
  const user = (await createTestUser()).id;
  const institution = await seedInstitution(user, "Sample Provider");
  const account = await seedAccount(user, {
    name: "Daily",
    iban: EXAMPLE_IBAN,
    institutionId: institution.id,
  });
  const tx = (over: Parameters<typeof seedImportedTransaction>[2]) =>
    seedImportedTransaction(user, account.id, over);
  return { user, account, tx };
}

const ids = (group: { items: { id: string }[] }) =>
  group.items.map((i) => i.id);

describe("searchEverything", () => {
  it("finds accounts by name, institution and IBAN typed with spaces", async () => {
    const { user, account } = await world();
    for (const q of [
      "dai",
      "sample prov",
      grouped(EXAMPLE_IBAN),
      EXAMPLE_IBAN.toLowerCase(),
    ]) {
      const r = await searchEverything(user, q);
      expect(ids(r.accounts), q).toEqual([account.id]);
      expect(r.accounts.total).toBe(1);
    }
    const short = await searchEverything(user, EXAMPLE_IBAN.slice(0, 3));
    expect(short.accounts.total).toBe(0);
  });

  it("finds bills by the fields the bills list searches", async () => {
    const { user } = await world();
    const bill = await seedBill(user, {
      creditorName: "Example Plumbing",
      creditorIban: EXAMPLE_IBAN_OTHER,
    });
    for (const q of ["plumb", grouped(EXAMPLE_IBAN_OTHER)]) {
      const r = await searchEverything(user, q);
      expect(ids(r.bills), q).toEqual([bill.id]);
      expect(r.bills.inList).toBe(true);
    }
  });

  it("finds payments by text, newest first", async () => {
    const { user, tx } = await world();
    const old = await tx({
      bookingDate: "2026-01-02",
      counterpartyName: "Corner Shop",
    });
    const recent = await tx({
      bookingDate: "2026-02-03",
      description: "corner bakery",
    });
    await tx({ counterpartyName: "Unrelated" });
    const r = await searchEverything(user, "CORNER");
    expect(ids(r.payments)).toEqual([recent.id, old.id]);
    expect(r.payments.total).toBe(2);
    expect(r.payments.all).toEqual({ q: "CORNER" });
  });

  it("finds payments and bills by amount, whatever the sign", async () => {
    const { user, tx } = await world();
    const out = await tx({
      bookingDate: "2026-02-02",
      amount: minor(-120050),
    });
    const back = await tx({
      bookingDate: "2026-02-01",
      amount: minor(120050),
    });
    await tx({ amount: minor(-12005) });
    const bill = await seedBill(user, { amount: minor(120050) });
    for (const q of ["1'200.50", "1200,50", "-1200.5"]) {
      const r = await searchEverything(user, q);
      expect(ids(r.payments), q).toEqual([out.id, back.id]);
      expect(ids(r.bills), q).toEqual([bill.id]);
    }
    const r = await searchEverything(user, "1'200.50");
    expect(r.payments.all).toEqual({ atLeast: "1200.50", atMost: "1200.50" });
    expect(r.bills.inList).toBe(true);
    expect((await searchEverything(user, "-1200.5")).bills.inList).toBe(false);
  });

  it("reads an amount in each row's own currency", async () => {
    const { user, tx } = await world();
    const yen = await tx({ amount: minor(-285), currency: "JPY" });
    const franc = await tx({ amount: minor(-28500) });
    await tx({ amount: minor(-28500), currency: "JPY" });
    const yenBill = await seedBill(user, {
      amount: minor(285),
      currency: "JPY",
    });
    await seedBill(user, { amount: minor(28500), currency: "JPY" });
    const r = await searchEverything(user, "285");
    expect(ids(r.payments).sort()).toEqual([yen.id, franc.id].sort());
    expect(ids(r.bills)).toEqual([yenBill.id]);
    expect(r.bills.inList).toBe(false);
  });

  it("offers no amount list that would add payments the search left out", async () => {
    const { user, tx } = await world();
    const yen = await seedAccount(user, { name: "Yen", currency: "JPY" });
    await tx({ amount: minor(-1200) });
    await seedImportedTransaction(user, yen.id, {
      amount: minor(-12),
      currency: "JPY",
    });
    const r = await searchEverything(user, "12.00");
    expect(r.payments).toMatchObject({ total: 1, all: null });
    expect((await searchEverything(user, "12")).payments).toMatchObject({
      total: 2,
      all: { atLeast: "12", atMost: "12" },
    });
  });

  it("offers no list of all payments when neither search finds the same set", async () => {
    const { user, tx } = await world();
    await tx({ amount: minor(-28500) });
    await tx({ description: "order 285" });
    const r = await searchEverything(user, "285");
    expect(r.payments.total).toBe(2);
    expect(r.payments.all).toBeNull();
    const text = await searchEverything(user, "order 285");
    expect(text.payments.all).toEqual({ q: "order 285" });
  });

  it("takes LIKE wildcards literally", async () => {
    const { user, tx } = await world();
    const percent = await tx({ description: "50% off" });
    const underscore = await tx({ description: "file_a" });
    await tx({ description: "500 off fileXa" });
    const other = await seedAccount(user, { name: "a_b 100%" });
    await seedAccount(user, { name: "aXb 1000" });
    const bill = await seedBill(user, { creditorName: "c%d" });
    await seedBill(user, { creditorName: "cXd" });
    expect(ids((await searchEverything(user, "0%")).payments)).toEqual([
      percent.id,
    ]);
    expect(ids((await searchEverything(user, "e_a")).payments)).toEqual([
      underscore.id,
    ]);
    expect(ids((await searchEverything(user, "a_b")).accounts)).toEqual([
      other.id,
    ]);
    expect(ids((await searchEverything(user, "c%d")).bills)).toEqual([bill.id]);
  });

  it("shows the first few of each group with the total", async () => {
    const { user, tx } = await world();
    for (let i = 0; i < SEARCH_LIMITS.payments + 2; i++) {
      await tx({ description: "batch" });
    }
    for (let i = 0; i < SEARCH_LIMITS.bills + 2; i++) {
      await seedBill(user, { creditorName: "batch" });
    }
    for (let i = 0; i < SEARCH_LIMITS.accounts + 2; i++) {
      await seedAccount(user, { name: `batch ${i}` });
    }
    const r = await searchEverything(user, "batch");
    expect([r.accounts.items.length, r.accounts.total]).toEqual([5, 7]);
    expect([r.bills.items.length, r.bills.total]).toEqual([8, 10]);
    expect([r.payments.items.length, r.payments.total]).toEqual([12, 14]);
  });

  it("asks for two characters and caps the query", async () => {
    const { user, tx } = await world();
    await tx({ description: "a" });
    for (const [q, tooShort] of [
      ["", false],
      ["   ", false],
      [" a ", true],
    ] as const) {
      const r = await searchEverything(user, q);
      expect(r.tooShort, q).toBe(tooShort);
      expect(r.accounts.total + r.bills.total + r.payments.total).toBe(0);
    }
    const long = await searchEverything(user, "x".repeat(500));
    expect(long.q).toHaveLength(200);
  });

  it("shows nothing of another user", async () => {
    const { tx } = await world();
    const { user, account } = await world();
    await tx({ description: "secret thing", amount: minor(-4200) });
    const stranger = (await createTestUser()).id;
    await seedBill(user, { creditorName: "secret thing" });
    for (const q of ["secret", "42.00", "daily", grouped(EXAMPLE_IBAN)]) {
      const r = await searchEverything(stranger, q);
      expect(r.accounts.total + r.bills.total + r.payments.total, q).toBe(0);
    }
    expect(ids((await searchEverything(user, "daily")).accounts)).toEqual([
      account.id,
    ]);
    expect((await searchEverything(user, "secret")).payments.total).toBe(0);
  });
});
