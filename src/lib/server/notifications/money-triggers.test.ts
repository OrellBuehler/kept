import { describe, expect, it, vi } from "vitest";
import { minor } from "$lib/money";
import { reminderQuerySchema, reminders } from "$lib/server/app-api/reminders";
import { createPlannedItem, saveAccountSettings } from "$lib/server/forecast";
import { archiveAccount } from "$lib/server/ledger/accounts";
import { createSnapshot } from "$lib/server/ledger/snapshots";
import {
  addManualContribution,
  closePortfolio,
  setYearSetting,
} from "$lib/server/pillar3a";
import { createTestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import { seedAccount } from "$lib/testing/ledger";
import { seedPillar3aAccount, seedPortfolio } from "$lib/testing/pillar3a";
import type { FetchFn } from "./channels/http";
import { gatherFacts, runNotifications } from "./run";
import { saveChannel, saveSettings } from "./store";
import { DEFAULT_SETTINGS, type TriggerSettings } from "./types";
import { evaluateTriggers } from "./evaluate";

useTestDB();

const on = (over: Partial<TriggerSettings>): TriggerSettings => ({
  ...DEFAULT_SETTINGS,
  ...over,
});

async function events(userId: string, settings: TriggerSettings, now: Date) {
  return evaluateTriggers(settings, await gatherFacts(userId, settings, now));
}

const okFetch = () =>
  vi.fn<FetchFn>(async () => new Response(null, { status: 200 }));

const message = (fetchFn: ReturnType<typeof okFetch>, call = 0) =>
  JSON.parse(String(fetchFn.mock.calls[call]![1]!.body)) as {
    title: string;
    message: string;
  };

async function channel(userId: string, settings: Partial<TriggerSettings>) {
  await saveSettings(userId, on(settings));
  await saveChannel(userId, "ntfy", {
    serverUrl: "https://ntfy.example.org",
    topic: "kept",
  });
}

describe("account runs low", () => {
  const NOW = new Date(2026, 9, 3, 9, 0, 0);
  const settings = on({ lowBalanceEnabled: true });

  /** An account whose balance is known; one without any data is not warned about. */
  async function account(
    userId: string,
    name: string,
    balance: number,
    over: Parameters<typeof seedAccount>[1] = {},
  ) {
    const created = await seedAccount(userId, { name, ...over });
    await createSnapshot(userId, created.id, {
      date: "2026-10-01",
      amount: minor(balance),
      note: null,
    });
    return created;
  }

  const spend = (userId: string, accountId: string, date: string) =>
    createPlannedItem(userId, {
      label: "Rent",
      date,
      direction: "expense",
      amount: "100.00",
      accountId,
      currency: null,
    });

  it("fires for an account the forecast takes below zero within 30 days", async () => {
    const user = await createTestUser();
    const low = await account(user.id, "Daily", 5000);
    await spend(user.id, low.id, "2026-10-20");
    const later = await account(user.id, "Later", 5000);
    await spend(user.id, later.id, "2026-11-20");
    await account(user.id, "Fine", 5000);

    expect(await events(user.id, settings, NOW)).toEqual([
      {
        key: `low-balance:${low.id}:2026-10`,
        title: "Account runs low",
        body: "Daily drops below zero on 2026-10-20 (-CHF\u00a050.00).",
      },
    ]);
    expect(await events(user.id, DEFAULT_SETTINGS, NOW)).toEqual([]);
  });

  it("uses the limit set for the account", async () => {
    const user = await createTestUser();
    const acc = await account(user.id, "Daily", 50000);
    await saveAccountSettings(user.id, {
      accountId: acc.id,
      threshold: "600",
    });
    const [event] = await events(user.id, settings, NOW);
    expect(event!.body).toBe(
      "Daily is below your limit today (CHF\u00a0500.00).",
    );
  });

  it("leaves a credit card alone unless a limit was set for it", async () => {
    const user = await createTestUser();
    const card = await account(user.id, "Card", -5000, {
      type: "credit_card",
    });
    expect(await events(user.id, settings, NOW)).toEqual([]);
    await saveAccountSettings(user.id, {
      accountId: card.id,
      threshold: "-20",
    });
    expect(await events(user.id, settings, NOW)).toHaveLength(1);
  });

  it("says nothing about an archived account or one without a balance", async () => {
    const user = await createTestUser();
    const gone = await account(user.id, "Gone", -5000);
    await archiveAccount(user.id, gone.id);
    const unknown = await seedAccount(user.id, { name: "Unknown" });
    await spend(user.id, unknown.id, "2026-10-20");
    expect(await events(user.id, settings, NOW)).toEqual([]);
  });

  it("is sent once per account and month, however the date moves", async () => {
    const user = await createTestUser();
    await channel(user.id, { lowBalanceEnabled: true });
    await account(user.id, "Daily", -5000);
    const fetchFn = okFetch();
    for (const day of [3, 4, 30]) {
      await runNotifications(
        { fetch: fetchFn, smtp: null },
        new Date(2026, 9, day, 9),
      );
    }
    expect(fetchFn).toHaveBeenCalledTimes(1);
    expect(message(fetchFn).title).toBe("Account runs low");

    await runNotifications(
      { fetch: fetchFn, smtp: null },
      new Date(2026, 10, 1, 9),
    );
    expect(fetchFn).toHaveBeenCalledTimes(2);
  });
});

describe("pillar 3a", () => {
  const DECEMBER = new Date(2026, 11, 1, 9, 0, 0);
  const settings = on({ pillar3aEnabled: true });

  async function saver() {
    const user = await createTestUser();
    const account = await seedPillar3aAccount(user.id);
    const portfolio = await seedPortfolio(user.id, account.id);
    const pay = (amount: number) =>
      addManualContribution(
        user.id,
        {
          portfolioId: portfolio.id,
          date: "2026-03-01",
          amount: minor(amount),
          kind: "ordinary",
          gapYears: [],
          note: null,
        },
        "2026-06-01",
      );
    return { user, account, portfolio, pay };
  }

  it("names what is left, from 1 December", async () => {
    const { user, pay } = await saver();
    await pay(500000);
    expect(await events(user.id, settings, DECEMBER)).toEqual([
      {
        key: "pillar3a:2026",
        title: "Pillar 3a",
        body: "CHF\u00a02,258.00 can still be paid into pillar 3a for 2026. It must arrive by 31 December.",
      },
    ]);
    expect(await events(user.id, settings, new Date(2026, 10, 30, 23))).toEqual(
      [],
    );
    expect(await events(user.id, DEFAULT_SETTINGS, DECEMBER)).toEqual([]);
  });

  it("says nothing once the year is paid in full", async () => {
    const { user, pay } = await saver();
    await pay(725800);
    expect(await events(user.id, settings, DECEMBER)).toEqual([]);
  });

  it("says nothing when the limit is unknown", async () => {
    const { user } = await saver();
    await setYearSetting(user.id, {
      year: 2026,
      deduction: "large",
      earnedIncome: null,
    });
    expect(await events(user.id, settings, DECEMBER)).toEqual([]);
    // A year the limits table does not know.
    expect(await events(user.id, settings, new Date(2031, 11, 5))).toEqual([]);
  });

  it("says nothing without an open 3a portfolio", async () => {
    const without = await createTestUser();
    await seedAccount(without.id);
    await seedPillar3aAccount(without.id);
    expect(await events(without.id, settings, DECEMBER)).toEqual([]);

    const closed = await saver();
    await closePortfolio(closed.user.id, closed.portfolio.id, {
      closedOn: "2026-06-30",
      closeReason: "transfer",
    });
    expect(await events(closed.user.id, settings, DECEMBER)).toEqual([]);

    const archived = await saver();
    await archiveAccount(archived.user.id, archived.account.id);
    expect(await events(archived.user.id, settings, DECEMBER)).toEqual([]);
  });

  it("is sent once a year", async () => {
    const { user } = await saver();
    await channel(user.id, { pillar3aEnabled: true });
    const fetchFn = okFetch();
    for (const day of [1, 2, 31]) {
      await runNotifications(
        { fetch: fetchFn, smtp: null },
        new Date(2026, 11, day, 9),
      );
    }
    expect(fetchFn).toHaveBeenCalledTimes(1);
  });
});

describe("app reminders", () => {
  it("offers both kinds when the device asks for them", async () => {
    const user = await createTestUser();
    const daily = await seedAccount(user.id, { name: "Daily" });
    await createSnapshot(user.id, daily.id, {
      date: "2026-12-01",
      amount: minor(-100),
      note: null,
    });
    const account = await seedPillar3aAccount(user.id);
    await seedPortfolio(user.id, account.id);
    const now = new Date(2026, 11, 3, 9);

    const query = reminderQuerySchema.parse({
      lowBalance: "true",
      pillar3a: "true",
    });
    expect((await reminders(user.id, query, now)).events).toMatchObject([
      { kind: "low-balance" },
      { kind: "pillar3a", key: "pillar3a:2026" },
    ]);
    expect((await reminders(user.id, {}, now)).events).toEqual([]);
  });
});
