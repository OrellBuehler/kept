import { eq } from "drizzle-orm";
import { describe, expect, it, vi } from "vitest";
import { minor } from "$lib/money";
import { revertChange } from "$lib/server/audit";
import { getDB, savingsGoals } from "$lib/server/db";
import {
  deleteAccount,
  setAccountArchived,
  updateAccount,
} from "$lib/server/ledger/accounts";
import { accountInputSchema } from "$lib/server/ledger/schemas";
import { createTestUser } from "$lib/testing/auth";
import {
  asWeb,
  describeChanges,
  entriesOf,
  type ChangeCase,
} from "$lib/testing/change-log";
import { useTestDB } from "$lib/testing/db";
import { seedSecurity, seedTrade } from "$lib/testing/investments";
import { seedAccount } from "$lib/testing/ledger";
import {
  accountHasGoals,
  createGoal,
  deleteGoal,
  goalsOverview,
  listGoals,
  updateGoal,
} from "./goals";
import type { GoalFormInput } from "./schemas";

const logFails = vi.hoisted(() => ({ on: false }));
vi.mock("$lib/server/audit/record", async (original) => {
  const real = await original<typeof import("$lib/server/audit/record")>();
  const check = () => {
    if (logFails.on) throw new Error("log failed");
  };
  return {
    ...real,
    recordChange: async (...args: Parameters<typeof real.recordChange>) => {
      check();
      return await real.recordChange(...args);
    },
    recordUpdate: async (...args: Parameters<typeof real.recordUpdate>) => {
      check();
      return await real.recordUpdate(...args);
    },
  };
});

useTestDB();

const TODAY = "2026-03-15";

const input = (
  accountId: string,
  over: Partial<GoalFormInput> = {},
): GoalFormInput => ({
  name: "Holiday",
  accountId,
  target: "100.00",
  targetDate: null,
  ...over,
});

async function setup(balance = 15_000) {
  const user = await createTestUser();
  const account = await seedAccount(user.id, {
    name: "Savings",
    type: "savings",
    openingBalance: minor(balance),
  });
  return { user, account };
}

const accountForm = (over: Record<string, string>) =>
  accountInputSchema.parse({
    name: "Savings",
    type: "savings",
    currency: "CHF",
    openingBalance: "0",
    ...over,
  });

const rows = () =>
  getDB().select().from(savingsGoals).orderBy(savingsGoals.seq);

describeChanges(
  [
    {
      action: "savings_goal.create",
      async arrange(userId) {
        const account = await seedAccount(userId);
        return {
          act: () => createGoal(userId, input(account.id), TODAY),
          expected: (r: { id: string }) => ({
            entityId: r.id,
            summary: "Holiday",
            before: null,
            after: {
              accountId: account.id,
              name: "Holiday",
              currency: "CHF",
              target: 10_000,
              targetDate: null,
            },
          }),
        };
      },
    },
    {
      action: "savings_goal.update",
      async arrange(userId) {
        const account = await seedAccount(userId);
        const { id } = await createGoal(userId, input(account.id), TODAY);
        return {
          act: () =>
            updateGoal(userId, id, input(account.id, { target: "250" }), TODAY),
          expected: () => ({
            entityId: id,
            before: { target: 10_000, currency: "CHF" },
            after: { target: 25_000, currency: "CHF" },
          }),
        };
      },
    },
    {
      action: "savings_goal.delete",
      async arrange(userId) {
        const account = await seedAccount(userId);
        const { id } = await createGoal(userId, input(account.id), TODAY);
        return {
          act: () => deleteGoal(userId, id),
          expected: () => ({ entityId: id, summary: "Holiday", after: null }),
        };
      },
    },
  ] as ChangeCase[],
  { dump: rows, failLog: (on) => (logFails.on = on) },
);

describe("savings goals", () => {
  it("shares the account's balance by date and lists reached ones last", async () => {
    const { user, account } = await setup(15_000);
    const add = (name: string, targetDate: string | null) =>
      createGoal(user.id, input(account.id, { name, targetDate }), TODAY);
    await add("Someday", null);
    await add("Later", "2026-09-15");
    await add("First", "2026-04-15");

    const { goals, accounts } = await goalsOverview(user.id, TODAY);
    expect(goals.map((g) => [g.name, g.saved, g.status])).toEqual([
      ["Later", 5_000, "open"],
      ["Someday", 0, "open"],
      ["First", 10_000, "reached"],
    ]);
    expect(goals[0]).toMatchObject({
      accountName: "Savings",
      accountArchived: false,
      currency: "CHF",
      target: 10_000,
      remaining: 5_000,
      percent: 50,
      monthsLeft: 6,
      monthly: 834,
    });
    expect(accounts).toEqual([
      {
        id: account.id,
        name: "Savings",
        currency: "CHF",
        value: 15_000,
        free: 0,
        joint: false,
      },
    ]);
  });

  it("counts holdings of an investment account", async () => {
    const user = await createTestUser();
    const account = await seedAccount(user.id, { type: "investment" });
    const security = await seedSecurity(user.id);
    await seedTrade(user.id, account.id, security.id, {
      date: "2026-03-01",
      qty: "2",
      price: "30",
      amount: 6_000,
    });
    await createGoal(user.id, input(account.id), TODAY);
    const { goals, accounts } = await goalsOverview(user.id, TODAY);
    expect(accounts[0]!.value).toBe(6_000);
    expect(goals[0]).toMatchObject({ saved: 6_000, percent: 60 });
  });

  it("keeps a goal of an account archived later, which can still be edited", async () => {
    const { user, account } = await setup();
    const { id } = await createGoal(user.id, input(account.id), TODAY);
    await setAccountArchived(user.id, account.id, true);
    await updateGoal(
      user.id,
      id,
      input(account.id, { name: "Renamed" }),
      TODAY,
    );
    const view = await goalsOverview(user.id, TODAY);
    expect(view.goals[0]).toMatchObject({
      name: "Renamed",
      accountArchived: true,
      saved: 10_000,
    });
    expect(view.accounts).toEqual([]);
    await expect(
      createGoal(user.id, input(account.id), TODAY),
    ).rejects.toMatchObject({ field: "accountId" });
  });

  it("refuses debts, property, bad amounts and past dates", async () => {
    const { user, account } = await setup();
    for (const type of [
      "credit_card",
      "loan",
      "mortgage",
      "property",
    ] as const) {
      const debt = await seedAccount(user.id, { type });
      await expect(
        createGoal(user.id, input(debt.id), TODAY),
      ).rejects.toMatchObject({ field: "accountId" });
    }
    for (const target of ["0", "-5", "abc", "1.234"]) {
      await expect(
        createGoal(user.id, input(account.id, { target }), TODAY),
      ).rejects.toMatchObject({ field: "target" });
    }
    await expect(
      createGoal(
        user.id,
        input(account.id, { targetDate: "2026-03-14" }),
        TODAY,
      ),
    ).rejects.toMatchObject({ field: "targetDate" });
    expect(await rows()).toEqual([]);
  });

  it("refuses a past date on update only when the date changed", async () => {
    const { user, account } = await setup(0);
    const dated = input(account.id, { targetDate: "2026-04-01" });
    const { id } = await createGoal(user.id, dated, TODAY);
    await updateGoal(user.id, id, { ...dated, name: "Still" }, "2026-05-01");
    expect((await listGoals(user.id, "2026-05-01"))[0]!.status).toBe("overdue");
    await expect(
      updateGoal(
        user.id,
        id,
        { ...dated, targetDate: "2026-04-02" },
        "2026-05-01",
      ),
    ).rejects.toMatchObject({ field: "targetDate" });
  });

  it("allows at most 50 goals", async () => {
    const { user, account } = await setup();
    for (let i = 0; i < 50; i++) {
      await createGoal(user.id, input(account.id), TODAY);
    }
    await expect(
      createGoal(user.id, input(account.id), TODAY),
    ).rejects.toMatchObject({ code: "conflict" });
  });

  it("is invisible to another user", async () => {
    const { user, account } = await setup();
    const { id } = await createGoal(user.id, input(account.id), TODAY);
    const other = await createTestUser();
    const theirs = await seedAccount(other.id);

    expect(await goalsOverview(other.id, TODAY)).toMatchObject({
      goals: [],
      accounts: [{ id: theirs.id, free: 0 }],
    });
    await expect(
      createGoal(other.id, input(account.id), TODAY),
    ).rejects.toMatchObject({ field: "accountId" });
    await expect(
      updateGoal(other.id, id, input(theirs.id), TODAY),
    ).rejects.toMatchObject({ code: "not_found" });
    await expect(deleteGoal(other.id, id)).rejects.toMatchObject({
      code: "not_found",
    });
    expect(await rows()).toHaveLength(1);
  });

  it("stops the account from changing currency or becoming a debt", async () => {
    const { user, account } = await setup(0);
    const { id } = await createGoal(user.id, input(account.id), TODAY);
    await expect(
      updateAccount(user.id, account.id, accountForm({ currency: "EUR" })),
    ).rejects.toMatchObject({ field: "currency" });
    await expect(
      updateAccount(user.id, account.id, accountForm({ type: "loan" })),
    ).rejects.toMatchObject({ field: "type" });
    await updateAccount(user.id, account.id, accountForm({ type: "current" }));
    await deleteGoal(user.id, id);
    await updateAccount(user.id, account.id, accountForm({ currency: "EUR" }));
  });

  it("tells whether an account has goals, only to its owner", async () => {
    const { user, account } = await setup();
    const other = await createTestUser();
    expect(await accountHasGoals(user.id, account.id)).toBe(false);
    await createGoal(user.id, input(account.id), TODAY);
    expect(await accountHasGoals(user.id, account.id)).toBe(true);
    expect(await accountHasGoals(other.id, account.id)).toBe(false);
  });

  it("goes with its account", async () => {
    const { user, account } = await setup();
    const { id } = await createGoal(user.id, input(account.id), TODAY);
    await deleteAccount(user.id, account.id);
    expect(await rows()).toEqual([]);

    const deleted = (await entriesOf(user.id)).find((e) => e.entityId === id)!;
    expect(deleted).toMatchObject({
      action: "savings_goal.delete",
      summary: "Holiday",
    });
    await expect(revertChange(user.id, deleted.id)).rejects.toMatchObject({
      reason: "conflict",
    });
  });

  it("marks accounts owned with someone else", async () => {
    const { user } = await setup();
    await seedAccount(user.id, { name: "Joint", shareBps: 5_000 });
    const { accounts } = await goalsOverview(user.id, TODAY);
    expect(accounts.map((a) => [a.name, a.joint]).sort()).toEqual([
      ["Joint", true],
      ["Savings", false],
    ]);
  });

  it("moves to an account in another currency, and back on undo", async () => {
    const { user, account } = await setup();
    const euro = await seedAccount(user.id, { name: "Euro", currency: "EUR" });
    const card = await seedAccount(user.id, {
      name: "Card",
      type: "credit_card",
    });
    const { id } = await createGoal(user.id, input(account.id), TODAY);
    await expect(
      updateGoal(user.id, id, input(card.id), TODAY),
    ).rejects.toMatchObject({ field: "accountId" });

    await asWeb(user, () => updateGoal(user.id, id, input(euro.id), TODAY));
    expect((await listGoals(user.id, TODAY))[0]).toMatchObject({
      accountId: euro.id,
      currency: "EUR",
    });
    const [moved] = await entriesOf(user.id);
    await revertChange(user.id, moved!.id);
    expect((await listGoals(user.id, TODAY))[0]).toMatchObject({
      accountId: account.id,
      currency: "CHF",
    });
  });

  it("does not restore a goal over the limit", async () => {
    const { user, account } = await setup();
    const { id } = await createGoal(user.id, input(account.id), TODAY);
    await asWeb(user, () => deleteGoal(user.id, id));
    const [deleted] = await entriesOf(user.id);
    for (let i = 0; i < 50; i++) {
      await createGoal(user.id, input(account.id), TODAY);
    }
    await expect(revertChange(user.id, deleted!.id)).rejects.toMatchObject({
      reason: "conflict",
    });
  });

  it("undoes create, update and delete", async () => {
    const { user, account } = await setup();
    const latest = async () => (await entriesOf(user.id))[0]!;
    const undo = async () => revertChange(user.id, (await latest()).id);

    const { id } = await asWeb(user, () =>
      createGoal(user.id, input(account.id), TODAY),
    );
    const [original] = await rows();

    await asWeb(user, () =>
      updateGoal(
        user.id,
        id,
        input(account.id, { name: "Car", targetDate: "2027-01-01" }),
        TODAY,
      ),
    );
    await undo();
    expect((await rows())[0]).toMatchObject({
      name: "Holiday",
      targetDate: null,
    });

    await asWeb(user, () => deleteGoal(user.id, id));
    await undo();
    expect(await rows()).toEqual([
      { ...original, updatedAt: expect.any(Date) },
    ]);
  });

  it("does not undo over later changes or a changed currency", async () => {
    const { user, account } = await setup(0);
    const { id } = await asWeb(user, () =>
      createGoal(user.id, input(account.id), TODAY),
    );
    const [created] = await entriesOf(user.id);
    await updateGoal(user.id, id, input(account.id, { name: "Car" }), TODAY);
    await expect(revertChange(user.id, created!.id)).rejects.toMatchObject({
      reason: "conflict",
    });

    await deleteGoal(user.id, id);
    const [deleted] = await entriesOf(user.id);
    await updateAccount(user.id, account.id, accountForm({ currency: "EUR" }));
    await expect(revertChange(user.id, deleted!.id)).rejects.toMatchObject({
      reason: "conflict",
    });
    expect(
      await getDB()
        .select()
        .from(savingsGoals)
        .where(eq(savingsGoals.userId, user.id)),
    ).toEqual([]);
  });
});
