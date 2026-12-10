import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import { createTestUser } from "$lib/testing/auth";
import { seedBill } from "$lib/testing/bills";
import { useTestDB } from "$lib/testing/db";
import { seedAccount } from "$lib/testing/ledger";
import {
  createPlannedItem,
  saveAccountSettings,
  type PlannedItemInput,
} from "./index";
import { upcomingPayments } from "./upcoming";

const TODAY = "2026-06-10";

const plan = (
  userId: string,
  over: Partial<PlannedItemInput> & Pick<PlannedItemInput, "date" | "label">,
) =>
  createPlannedItem(userId, {
    direction: "expense",
    amount: "10.00",
    accountId: null,
    currency: "CHF",
    ...over,
  });

async function world() {
  const u = await createTestUser();
  const other = await createTestUser();
  const current = await seedAccount(u.id, { name: "Daily" });
  const card = await seedAccount(u.id, { name: "Card", type: "credit_card" });
  const euro = await seedAccount(u.id, { name: "Euro", currency: "EUR" });
  return { u, other, current, card, euro };
}

describe("upcomingPayments", () => {
  useTestDB();

  it("lists planned items and open bills from today, soonest first, ties in a fixed order", async () => {
    const w = await world();
    await plan(w.u.id, {
      date: "2026-06-20",
      label: "Beta",
      accountId: w.current.id,
    });
    await plan(w.u.id, {
      date: "2026-06-20",
      label: "Alpha",
      accountId: w.current.id,
    });
    await plan(w.u.id, {
      date: "2026-06-12",
      label: "Salary",
      direction: "income",
      amount: "2000.00",
      accountId: w.card.id,
    });
    const bill = await seedBill(w.u.id, {
      creditorName: "Example Utilities",
      amount: minor(8550),
      dueDate: "2026-06-15",
      expectedAccountId: w.current.id,
    });
    const items = await upcomingPayments(w.u.id, { today: TODAY });
    expect(items.map((i) => [i.date, i.label])).toEqual([
      ["2026-06-12", "Salary"],
      ["2026-06-15", "Example Utilities"],
      ["2026-06-20", "Alpha"],
      ["2026-06-20", "Beta"],
    ]);
    expect(items[0]).toEqual({
      date: "2026-06-12",
      amount: 200000,
      currency: "CHF",
      accountId: w.card.id,
      accountName: "Card",
      source: "planned",
      label: "Salary",
      ref: expect.any(String),
    });
    expect(items[1]).toMatchObject({
      amount: -8550,
      accountName: "Daily",
      source: "bill",
      ref: bill.id,
    });
    expect(await upcomingPayments(w.u.id, { today: TODAY })).toEqual(items);
  });

  it("counts an overdue bill as today, skips undated bills, and honours the horizon", async () => {
    const w = await world();
    await seedBill(w.u.id, { creditorName: "Late", dueDate: "2026-05-01" });
    await seedBill(w.u.id, { creditorName: "Undated", dueDate: null });
    await plan(w.u.id, { date: "2026-09-08", label: "Edge" });
    await plan(w.u.id, { date: "2026-09-09", label: "Beyond" });
    const items = await upcomingPayments(w.u.id, { today: TODAY });
    expect(items.map((i) => [i.date, i.label])).toEqual([
      ["2026-06-10", "Late"],
      ["2026-09-08", "Edge"],
    ]);
    const short = await upcomingPayments(w.u.id, { today: TODAY, days: 7 });
    expect(short.map((i) => i.label)).toEqual(["Late"]);
  });

  it("puts an item without account on the default payment account of its currency", async () => {
    const w = await world();
    await saveAccountSettings(w.u.id, {
      accountId: w.current.id,
      threshold: "",
      defaultPayment: "on",
    });
    await plan(w.u.id, { date: "2026-06-12", label: "Franc" });
    await plan(w.u.id, {
      date: "2026-06-13",
      label: "Dollar",
      currency: "USD",
    });
    const items = await upcomingPayments(w.u.id, { today: TODAY });
    expect(items.map((i) => [i.label, i.accountName])).toEqual([
      ["Franc", "Daily"],
      ["Dollar", null],
    ]);
  });

  it("narrows to accounts and leaves out items no account can be named for", async () => {
    const w = await world();
    await plan(w.u.id, {
      date: "2026-06-12",
      label: "On card",
      accountId: w.card.id,
    });
    await plan(w.u.id, {
      date: "2026-06-13",
      label: "On daily",
      accountId: w.current.id,
    });
    await plan(w.u.id, { date: "2026-06-14", label: "Nowhere" });
    const labels = async (accountIds: string[]) =>
      (await upcomingPayments(w.u.id, { today: TODAY, accountIds })).map(
        (i) => i.label,
      );
    expect(await labels([w.card.id])).toEqual(["On card"]);
    expect(await labels([w.card.id, w.current.id])).toEqual([
      "On card",
      "On daily",
    ]);
    expect(await labels([w.euro.id])).toEqual([]);
    expect(await labels([])).toEqual([]);
  });

  it("never lists another user's items, nor names their accounts", async () => {
    const w = await world();
    const theirs = await seedAccount(w.other.id, { name: "Foreign" });
    await plan(w.other.id, {
      date: "2026-06-12",
      label: "Foreign plan",
      accountId: theirs.id,
    });
    await seedBill(w.other.id, {
      creditorName: "Foreign Supplier",
      dueDate: "2026-06-12",
    });
    expect(await upcomingPayments(w.u.id, { today: TODAY })).toEqual([]);
    const mine = await upcomingPayments(w.other.id, { today: TODAY });
    expect(mine.map((i) => i.label).sort()).toEqual([
      "Foreign Supplier",
      "Foreign plan",
    ]);
  });

  it("follows a credential's visibility and sources", async () => {
    const w = await world();
    await plan(w.u.id, {
      date: "2026-06-12",
      label: "On card",
      accountId: w.card.id,
    });
    await plan(w.u.id, { date: "2026-06-13", label: "Nowhere" });
    await seedBill(w.u.id, {
      creditorName: "Bill on daily",
      dueDate: "2026-06-14",
      expectedAccountId: w.current.id,
    });
    const labels = async (opts: Parameters<typeof upcomingPayments>[1]) =>
      (await upcomingPayments(w.u.id, opts)).map((i) => i.label);
    const everything = { categoryIds: null, accountIds: null };
    expect(await labels({ today: TODAY, visibility: everything })).toEqual([
      "On card",
      "Nowhere",
      "Bill on daily",
    ]);
    expect(
      await labels({
        today: TODAY,
        visibility: { categoryIds: null, accountIds: [w.card.id] },
      }),
    ).toEqual(["On card"]);
    expect(
      await labels({
        today: TODAY,
        visibility: { categoryIds: null, accountIds: [] },
      }),
    ).toEqual([]);
    expect(
      await labels({
        today: TODAY,
        visibility: { categoryIds: ["c"], accountIds: null },
      }),
    ).toEqual([]);
    expect(await labels({ today: TODAY, sources: ["planned"] })).toEqual([
      "On card",
      "Nowhere",
    ]);
    expect(await labels({ today: TODAY, sources: ["bill"] })).toEqual([
      "Bill on daily",
    ]);
  });
});
