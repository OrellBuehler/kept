import { describe, expect, it } from "vitest";
import type { AccountType } from "$lib/ledger-types";
import { minor } from "$lib/money";
import { accountBalances } from "$lib/server/dashboard/accounts";
import { liquidity } from "$lib/server/dashboard/liquidity";
import { netWorthSeries } from "$lib/server/dashboard/net-worth";
import { forecastAccounts } from "$lib/server/forecast";
import { getAccount, listAccounts } from "$lib/server/ledger/accounts";
import { createSnapshot, listSnapshots } from "$lib/server/ledger/snapshots";
import { gatherFacts } from "$lib/server/notifications/run";
import { DEFAULT_SETTINGS } from "$lib/server/notifications/types";
import { createTestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import { createTestEvent, outcome } from "$lib/testing/event";
import { seedAccount, seedImport } from "$lib/testing/ledger";
import { getDB, imports } from "$lib/server/db";
import { actions as listActions } from "../../../routes/(app)/accounts/+page.server";
import { actions as accountActions } from "../../../routes/(app)/accounts/[id]/+page.server";

describe("property, mortgage and loan accounts", () => {
  useTestDB();

  const TODAY = "2026-06-30";
  const LONG_AGO = new Date("2025-01-15T12:00:00Z");

  async function seed() {
    const { id: userId } = await createTestUser();
    const current = await seedAccount(userId, {
      name: "Everyday",
      openingBalance: minor(500_000),
      openingDate: "2025-01-01",
    });
    const house = await seedAccount(userId, {
      name: "House",
      type: "property",
      openingBalance: minor(80_000_000),
      openingDate: "2025-01-01",
    });
    const mortgage = await seedAccount(userId, {
      name: "Mortgage",
      type: "mortgage",
      openingBalance: minor(-60_000_000),
      openingDate: "2025-01-01",
    });
    const loan = await seedAccount(userId, {
      name: "Car loan",
      type: "loan",
      openingBalance: minor(-1_000_000),
      openingDate: "2025-01-01",
    });
    for (const a of [current, house, mortgage, loan]) {
      await seedImport(userId, a.id);
    }
    await getDB().update(imports).set({ createdAt: LONG_AGO });
    return { userId, current };
  }

  it("count in net worth and its history", async () => {
    const { userId } = await seed();
    const [chf] = await netWorthSeries(userId, {
      from: "2026-01-01",
      to: TODAY,
      step: "month",
      today: TODAY,
    });
    expect(chf.points.at(-1)!.amount).toBe(19_500_000);
    expect(chf.points[0].amount).toBe(19_500_000);
  });

  it("are not available money, not even as something left out", async () => {
    const { userId } = await seed();
    const [chf] = await liquidity(userId, TODAY);
    expect(chf.now.balance).toBe(500_000);
    expect(chf.ladder).toEqual([]);
    expect(chf.excluded).toEqual([]);
  });

  it("are not in the forecast", async () => {
    const { userId, current } = await seed();
    const accounts = await forecastAccounts(userId, TODAY);
    expect(accounts.map((a) => a.id)).toEqual([current.id]);
  });

  it("never ask for a newer statement", async () => {
    const { userId, current } = await seed();
    const balances = await accountBalances(userId, TODAY);
    expect(balances.filter((a) => a.stale).map((a) => a.id)).toEqual([
      current.id,
    ]);
    const facts = await gatherFacts(
      userId,
      { ...DEFAULT_SETTINGS, staleImportEnabled: true },
      new Date(`${TODAY}T12:00:00Z`),
    );
    expect(facts.accounts.map((a) => a.id)).toEqual([current.id]);
  });
});

describe("amount owed, typed into the web form or sent by an app", () => {
  useTestDB();

  type User = Awaited<ReturnType<typeof createTestUser>>;

  async function create(user: User, type: AccountType, openingBalance: string) {
    const r = await outcome(() =>
      listActions.createAccount!(
        createTestEvent({
          user,
          form: {
            name: `${type} ${openingBalance}`,
            type,
            currency: "CHF",
            openingBalance,
          },
        }) as never,
      ),
    );
    expect(r).toMatchObject({ type: "return", value: { success: true } });
    const { id } = (r as { value: { id: string } }).value;
    return await getAccount(user.id, id);
  }

  const act = (
    name: "updateAccount" | "addSnapshot",
    user: User,
    accountId: string,
    form: Record<string, string>,
  ) =>
    outcome(() =>
      accountActions[name]!(
        createTestEvent({ user, params: { id: accountId }, form }) as never,
      ),
    );

  async function save(
    user: User,
    accountId: string,
    type: AccountType,
    openingBalance: string,
    currency = "CHF",
  ) {
    return await act("updateAccount", user, accountId, {
      name: "Renamed",
      type,
      currency,
      openingBalance,
    });
  }

  const stored = async (user: User, id: string) =>
    (await getAccount(user.id, id)).openingBalance;

  it.each(["mortgage", "loan"] as const)(
    "a %s opening balance counts as owed with or without the minus",
    async (type) => {
      const user = await createTestUser();
      expect((await create(user, type, "5000")).openingBalance).toBe(-500_000);
      expect((await create(user, type, "-5000")).openingBalance).toBe(-500_000);
      expect((await create(user, type, "0")).openingBalance).toBe(0);
      expect(
        (await listAccounts(user.id)).map((a) => a.balance).sort(),
      ).toEqual([-500_000, -500_000, 0]);
    },
  );

  it.each(["mortgage", "loan"] as const)(
    "a recorded %s balance counts as owed with or without the minus",
    async (type) => {
      const user = await createTestUser();
      const account = await create(user, type, "");
      for (const [date, amount] of [
        ["2026-01-31", "5000"],
        ["2026-02-28", "-4000"],
        ["2026-03-31", "0"],
      ]) {
        const r = await act("addSnapshot", user, account.id, { date, amount });
        expect(r).toMatchObject({ type: "return", value: { success: true } });
      }
      expect(
        (await listSnapshots(user.id, account.id)).map((s) => s.amount),
      ).toEqual([0, -400_000, -500_000]);
    },
  );

  it.each(["credit_card", "property", "current"] as const)(
    "a %s balance keeps the sign as typed",
    async (type) => {
      const user = await createTestUser();
      const owing = await create(user, type, "-120.50");
      const credit = await create(user, type, "120.50");
      expect(owing.openingBalance).toBe(-12_050);
      expect(credit.openingBalance).toBe(12_050);
      await save(user, owing.id, type, "80");
      expect(await stored(user, owing.id)).toBe(8_000);
      for (const [date, amount] of [
        ["2026-01-31", "300"],
        ["2026-02-28", "-200"],
      ]) {
        await act("addSnapshot", user, credit.id, { date, amount });
      }
      expect(
        (await listSnapshots(user.id, credit.id)).map((s) => s.amount),
      ).toEqual([-20_000, 30_000]);
    },
  );

  it("editing a loan takes the amount without the minus", async () => {
    const user = await createTestUser();
    const loan = await create(user, "loan", "5000");
    // The web form shows 5000, an app released earlier shows -5000.
    for (const posted of ["5000", "-5000"]) {
      await save(user, loan.id, "loan", posted);
      expect(await stored(user, loan.id)).toBe(-500_000);
    }
    await save(user, loan.id, "loan", "4000");
    expect(await stored(user, loan.id)).toBe(-400_000);
    await save(user, loan.id, "loan", "");
    expect(await stored(user, loan.id)).toBe(0);
  });

  it("changing the type flips no stored balance", async () => {
    const user = await createTestUser();
    const positive = await create(user, "other", "5000");
    await createSnapshot(user.id, positive.id, {
      date: "2026-01-31",
      amount: minor(700_000),
      note: null,
    });
    await save(user, positive.id, "loan", "5000");
    await save(user, positive.id, "loan", "5000");
    expect(await stored(user, positive.id)).toBe(500_000);
    expect((await listSnapshots(user.id, positive.id))[0].amount).toBe(700_000);
    await save(user, positive.id, "loan", "-5000");
    expect(await stored(user, positive.id)).toBe(-500_000);
    await save(user, positive.id, "other", "-5000");
    expect(await stored(user, positive.id)).toBe(-500_000);

    const changed = await create(user, "other", "5000");
    await save(user, changed.id, "mortgage", "6000");
    expect(await stored(user, changed.id)).toBe(-600_000);
  });

  it("does not let the missing minus change a loan's currency", async () => {
    const user = await createTestUser();
    const loan = await create(user, "loan", "5000");
    const r = await save(user, loan.id, "loan", "5000", "EUR");
    expect(r).toMatchObject({
      type: "fail",
      data: { errors: { currency: [expect.stringContaining("currency")] } },
    });
    expect((await getAccount(user.id, loan.id)).currency).toBe("CHF");
  });
});
