import { isSpendingAccount } from "$lib/ledger-types";
import type { Minor } from "$lib/money";
import { accountBalances } from "$lib/server/dashboard/accounts";
import { addDays } from "$lib/server/dashboard/dates";
import { localToday } from "$lib/server/ledger/balances";
import {
  billsToItems,
  loadBills,
  unprojectedBills,
  type UnprojectedBills,
} from "./bills";
import { isExpected, listPlannedItems, plannedToItems } from "./planned";
import {
  projectForecast,
  type Forecast,
  type ForecastAccount,
  type ProjectedItem,
} from "./projection";
import { recurringItems } from "./recurring";
import { listAccountSettings } from "./settings";
import type { Horizon } from "./schemas";

export * from "./planned";
export * from "./projection";
export * from "./schemas";
export * from "./settings";
export { billsToItems, unprojectedBills } from "./bills";
export { RECURRING_SOURCE } from "./recurring";

/** Produces the expected movements in [from, to] for one user. */
export type ItemSource = (
  userId: string,
  from: string,
  to: string,
  accounts: readonly ForecastAccount[],
) => Promise<ProjectedItem[]>;

const billSource: ItemSource = async (userId, from) =>
  billsToItems(await loadBills(userId, from), from);

const plannedSource: ItemSource = async (userId, from, _to, accounts) =>
  plannedToItems(await listPlannedItems(userId)).filter((item) =>
    isExpected(item, accounts, from),
  );

/** Every source of projected items. */
export const itemSources: readonly ItemSource[] = [
  billSource,
  plannedSource,
  recurringItems,
];

export interface ForecastView extends Forecast {
  today: string;
  unprojectedBills: UnprojectedBills;
}

export async function forecastAccounts(
  userId: string,
  today: string,
): Promise<ForecastAccount[]> {
  const settings = new Map(
    (await listAccountSettings(userId)).map((s) => [s.accountId, s]),
  );
  const spending = (await accountBalances(userId, today)).filter((a) =>
    isSpendingAccount(a.type),
  );
  return spending.map((a) => ({
    id: a.id,
    name: a.name,
    currency: a.currency,
    balance: a.noData ? null : a.cashBalance,
    threshold: settings.get(a.id)?.threshold ?? null,
    defaultPayment: settings.get(a.id)?.defaultPayment ?? false,
    dataUntil:
      [
        a.lastBookingDate,
        a.lastSnapshotDate,
        a.lastCheckedAt === null ? null : localToday(new Date(a.lastCheckedAt)),
      ]
        .filter((d) => d !== null)
        .sort()
        .at(-1) ?? null,
    transactionsUntil:
      [
        a.lastBookingDate,
        a.lastCheckedAt === null ? null : localToday(new Date(a.lastCheckedAt)),
      ]
        .filter((d) => d !== null)
        .sort()
        .at(-1) ?? null,
  }));
}

export async function forecast(
  userId: string,
  today: string,
  days: Horizon | number,
): Promise<ForecastView> {
  const to = addDays(today, days);
  const accounts = await forecastAccounts(userId, today);
  const items = (
    await Promise.all(
      itemSources.map((source) => source(userId, today, to, accounts)),
    )
  ).flat();
  return {
    ...projectForecast({
      accounts,
      items,
      from: today,
      days,
    }),
    today,
    unprojectedBills: unprojectedBills(await loadBills(userId, today)),
  };
}

export interface LowBalanceAlert {
  accountId: string;
  name: string;
  currency: string;
  date: string;
  balance: Minor;
}

/** Accounts whose projected balance goes below zero within `days`, soonest first. */
export async function negativeBalanceAlerts(
  userId: string,
  today: string,
  days = 30,
): Promise<LowBalanceAlert[]> {
  return (await forecast(userId, today, days)).accounts
    .filter((a) => a.negativeDate !== null)
    .map((a) => {
      const point = a.points.find((p) => p.date === a.negativeDate)!;
      return {
        accountId: a.accountId,
        name: a.name,
        currency: a.currency,
        date: point.date,
        balance: point.balance,
      };
    })
    .sort((a, b) => (a.date < b.date ? -1 : a.date > b.date ? 1 : 0));
}
