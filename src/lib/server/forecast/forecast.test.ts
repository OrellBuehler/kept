import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import { allocateFromInput } from "$lib/server/bills/allocations";
import { addDays } from "$lib/server/dashboard/dates";
import { markAccountChecked } from "$lib/server/ledger/accounts";
import { LedgerError } from "$lib/server/ledger/errors";
import { createSnapshot } from "$lib/server/ledger/snapshots";
import { createTestUser } from "$lib/testing/auth";
import { seedBill } from "$lib/testing/bills";
import { useTestDB } from "$lib/testing/db";
import {
  seedProviderPrice,
  seedSecurity,
  seedTrade,
} from "$lib/testing/investments";
import { seedAccount, seedImportedTransaction } from "$lib/testing/ledger";
import {
  createPlannedItem,
  deletePlannedItem,
  forecast,
  listPlannedItems,
  negativeBalanceAlerts,
  plannedItemInputSchema,
  saveAccountSettings,
  updatePlannedItem,
  type PlannedItemInput,
} from "./index";
import { upcomingPayments } from "./upcoming";

useTestDB();

const TODAY = "2026-10-01";

const planned = (over: Record<string, string> = {}): PlannedItemInput =>
  plannedItemInputSchema.parse({
    label: "Salary",
    date: "2026-10-25",
    direction: "income",
    amount: "3000.00",
    accountId: "",
    currency: "CHF",
    ...over,
  });

describe("planned items", () => {
  it("creates, edits and deletes, scoped to the user", async () => {
    const u = await createTestUser();
    const other = await createTestUser();
    const acc = await seedAccount(u.id);
    const created = await createPlannedItem(
      u.id,
      planned({ accountId: acc.id, direction: "expense", amount: "120.50" }),
    );
    expect(created.amount).toBe(-12_050);
    expect(created.currency).toBe("CHF");

    const updated = await updatePlannedItem(
      u.id,
      created.id,
      planned({ accountId: acc.id, amount: "10" }),
    );
    expect(updated.amount).toBe(1_000);

    expect(await listPlannedItems(other.id)).toEqual([]);
    await expect(
      updatePlannedItem(other.id, created.id, planned()),
    ).rejects.toThrow(LedgerError);
    await expect(deletePlannedItem(other.id, created.id)).rejects.toThrow(
      LedgerError,
    );

    await deletePlannedItem(u.id, created.id);
    expect(await listPlannedItems(u.id)).toEqual([]);
  });

  it("takes the currency from the account and rejects foreign accounts", async () => {
    const u = await createTestUser();
    const other = await createTestUser();
    const eur = await seedAccount(u.id, { currency: "EUR" });
    const foreign = await seedAccount(other.id);
    expect(
      (
        await createPlannedItem(
          u.id,
          planned({ accountId: eur.id, currency: "CHF" }),
        )
      ).currency,
    ).toBe("EUR");
    await expect(
      createPlannedItem(u.id, planned({ accountId: foreign.id })),
    ).rejects.toThrow(LedgerError);
  });

  it("rejects zero, malformed amounts and a missing currency", async () => {
    const u = await createTestUser();
    await expect(
      createPlannedItem(u.id, planned({ amount: "0" })),
    ).rejects.toThrow(LedgerError);
    await expect(
      createPlannedItem(u.id, planned({ amount: "abc" })),
    ).rejects.toThrow(LedgerError);
    await expect(
      createPlannedItem(u.id, planned({ currency: "" })),
    ).rejects.toThrow(LedgerError);
    expect(
      plannedItemInputSchema.safeParse({
        label: "x",
        date: "2026-02-30",
        direction: "income",
        amount: "1",
      }).success,
    ).toBe(false);
  });
});

describe("account settings", () => {
  it("keeps one default payment account per currency", async () => {
    const u = await createTestUser();
    const a = await seedAccount(u.id, { name: "A" });
    const b = await seedAccount(u.id, { name: "B" });
    await saveAccountSettings(u.id, {
      accountId: a.id,
      threshold: "100",
      defaultPayment: "on",
    });
    await saveAccountSettings(u.id, { accountId: b.id, defaultPayment: "on" });
    const f = await forecast(u.id, TODAY, 30);
    expect(f.accounts).toHaveLength(2);
    await seedBill(u.id, { dueDate: addDays(TODAY, 3) });
    const g = await forecast(u.id, TODAY, 30);
    expect(g.accounts.find((x) => x.accountId === b.id)!.endBalance).toBe(
      -10_000,
    );
    expect(g.accounts.find((x) => x.accountId === a.id)!.threshold).toBe(
      10_000,
    );
  });

  it("does not touch another user's account", async () => {
    const u = await createTestUser();
    const other = await createTestUser();
    const foreign = await seedAccount(other.id);
    await expect(
      saveAccountSettings(u.id, {
        accountId: foreign.id,
        threshold: "1",
      }),
    ).rejects.toThrow(LedgerError);
  });
});

describe("forecast", () => {
  it("combines balance, open bills (net of partial payments) and planned items", async () => {
    const u = await createTestUser();
    const acc = await seedAccount(u.id, { openingBalance: minor(50_000) });
    const bill = await seedBill(u.id, {
      amount: minor(30_000),
      dueDate: "2026-10-10",
      expectedAccountId: acc.id,
    });
    const tx = await seedImportedTransaction(u.id, acc.id, {
      bookingDate: "2026-09-20",
      amount: minor(-10_000),
    });
    await allocateFromInput(u.id, bill.id, tx.id, "100.00", "user");
    await seedBill(u.id, {
      amount: minor(5_000),
      dueDate: "2026-09-15",
      expectedAccountId: acc.id,
    });
    await createPlannedItem(
      u.id,
      planned({ accountId: acc.id, date: "2026-10-25", amount: "1000" }),
    );

    const f = await forecast(u.id, TODAY, 30);
    const p = f.accounts[0]!;
    expect(p.startBalance).toBe(40_000);
    // overdue 50.00 on day 0, open 200.00 on the 10th, salary +1000.00 on the 25th
    expect(p.points[0]!.balance).toBe(35_000);
    expect(p.endBalance).toBe(35_000 - 20_000 + 100_000);
    expect(f.items.map((i) => i.source)).toEqual(["bill", "bill", "planned"]);
  });

  it("starts from the cash balance, not cash plus holdings", async () => {
    const u = await createTestUser();
    const acc = await seedAccount(u.id, {
      type: "investment",
      openingBalance: minor(50_000),
    });
    const sec = await seedSecurity(u.id);
    await seedTrade(u.id, acc.id, sec.id, {
      date: "2026-09-01",
      qty: "10",
      price: "100",
      amount: 100_000,
    });
    await seedProviderPrice(u.id, sec.id, "2026-09-30", "120");
    const f = await forecast(u.id, TODAY, 30);
    expect(f.accounts[0]!.startBalance).toBe(50_000);
  });

  it("only reports negative balances as alerts", async () => {
    const u = await createTestUser();
    const low = await seedAccount(u.id, {
      name: "Low",
      openingBalance: minor(2_000),
    });
    await seedImportedTransaction(u.id, low.id, {
      bookingDate: "2026-09-20",
      amount: minor(-1_000),
    });
    const fine = await seedAccount(u.id, {
      name: "Fine",
      openingBalance: minor(1_000_000),
    });
    await seedImportedTransaction(u.id, fine.id, { bookingDate: "2026-09-20" });
    await seedBill(u.id, {
      amount: minor(5_000),
      dueDate: "2026-10-08",
      expectedAccountId: low.id,
    });
    const alerts = await negativeBalanceAlerts(u.id, TODAY);
    expect(alerts).toEqual([
      {
        accountId: low.id,
        name: "Low",
        currency: "CHF",
        date: "2026-10-08",
        balance: -4_000,
      },
    ]);
    expect(await negativeBalanceAlerts(u.id, TODAY, 5)).toEqual([]);
  });

  it("never includes another user's data", async () => {
    const u = await createTestUser();
    const other = await createTestUser();
    await seedAccount(u.id);
    const foreign = await seedAccount(other.id);
    await seedBill(other.id, {
      dueDate: "2026-10-05",
      expectedAccountId: foreign.id,
    });
    await createPlannedItem(other.id, planned({ accountId: foreign.id }));
    const f = await forecast(u.id, TODAY, 90);
    expect(f.items).toEqual([]);
    expect(f.accounts).toHaveLength(1);
  });
});

describe("past planned items", () => {
  const salary = (userId: string, accountId: string, date = "2026-09-25") =>
    createPlannedItem(userId, planned({ accountId, date }));

  const expected = async (userId: string) =>
    (await forecast(userId, TODAY, 30)).items.map((i) => [i.label, i.date]);

  async function seed() {
    const u = await createTestUser();
    const acc = await seedAccount(u.id);
    await seedImportedTransaction(u.id, acc.id, { bookingDate: "2026-09-20" });
    return { u, acc };
  }

  it("counts one as today while the account's data does not reach its date", async () => {
    const { u, acc } = await seed();
    await salary(u.id, acc.id);
    expect(await expected(u.id)).toEqual([["Salary", TODAY]]);
    expect((await upcomingPayments(u.id, { today: TODAY }))[0]).toMatchObject({
      label: "Salary",
      date: TODAY,
    });
  });

  it("counts one on an account without any data", async () => {
    const u = await createTestUser();
    const acc = await seedAccount(u.id);
    await salary(u.id, acc.id);
    expect(await expected(u.id)).toEqual([["Salary", TODAY]]);
  });

  it.each(["2026-09-25", "2026-09-28"])(
    "drops one once a transaction of %s is booked",
    async (bookingDate) => {
      const { u, acc } = await seed();
      await salary(u.id, acc.id);
      await seedImportedTransaction(u.id, acc.id, { bookingDate });
      expect(await expected(u.id)).toEqual([]);
      expect(await upcomingPayments(u.id, { today: TODAY })).toEqual([]);
    },
  );

  it("drops one once a balance is recorded on or after its date", async () => {
    const { u, acc } = await seed();
    await salary(u.id, acc.id);
    await createSnapshot(u.id, acc.id, {
      date: "2026-09-25",
      amount: minor(100_000),
      note: null,
    });
    expect(await expected(u.id)).toEqual([]);
  });

  it("drops one once the account was confirmed to have nothing new", async () => {
    const { u, acc } = await seed();
    await salary(u.id, acc.id);
    await markAccountChecked(u.id, acc.id, new Date("2026-09-24T12:00:00"));
    expect(await expected(u.id)).toEqual([["Salary", TODAY]]);
    await markAccountChecked(u.id, acc.id, new Date("2026-09-25T12:00:00"));
    expect(await expected(u.id)).toEqual([]);
  });

  it("judges an item without account by the default payment account", async () => {
    const { u, acc } = await seed();
    await saveAccountSettings(u.id, {
      accountId: acc.id,
      defaultPayment: "on",
    });
    await salary(u.id, "");
    expect(await expected(u.id)).toEqual([["Salary", TODAY]]);
    await seedImportedTransaction(u.id, acc.id, { bookingDate: "2026-09-26" });
    expect(await expected(u.id)).toEqual([]);
  });

  it("drops one that falls on no account once its date has passed", async () => {
    const { u } = await seed();
    await salary(u.id, "", "2026-09-30");
    await createPlannedItem(u.id, planned({ label: "Today", date: TODAY }));
    await createPlannedItem(u.id, planned({ label: "Later" }));
    expect(await expected(u.id)).toEqual([
      ["Today", TODAY],
      ["Later", "2026-10-25"],
    ]);
    expect((await forecast(u.id, TODAY, 30)).unassigned).toMatchObject([
      { currency: "CHF", count: 2 },
    ]);
  });

  it("leaves overdue bills alone", async () => {
    const { u, acc } = await seed();
    await seedBill(u.id, {
      creditorName: "Overdue",
      dueDate: "2026-09-10",
      expectedAccountId: acc.id,
    });
    expect(await expected(u.id)).toEqual([["Overdue", TODAY]]);
  });

  it("raises no alert for a past expense the account's data already covers", async () => {
    const u = await createTestUser();
    const acc = await seedAccount(u.id, { openingBalance: minor(10_000) });
    await seedImportedTransaction(u.id, acc.id, { bookingDate: "2026-09-20" });
    await createPlannedItem(
      u.id,
      planned({ accountId: acc.id, date: "2026-09-25", direction: "expense" }),
    );
    expect(await negativeBalanceAlerts(u.id, TODAY)).toHaveLength(1);
    await seedImportedTransaction(u.id, acc.id, { bookingDate: "2026-09-25" });
    expect(await negativeBalanceAlerts(u.id, TODAY)).toEqual([]);
  });

  it("is not affected by another user's data", async () => {
    const { u, acc } = await seed();
    await salary(u.id, acc.id);
    const other = await createTestUser();
    const foreign = await seedAccount(other.id);
    await seedImportedTransaction(other.id, foreign.id, {
      bookingDate: "2026-09-30",
    });
    expect(await expected(u.id)).toEqual([["Salary", TODAY]]);
  });
});
