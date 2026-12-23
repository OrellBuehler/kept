import { and, eq, max } from "drizzle-orm";
import { billViews } from "$lib/server/bills/status";
import { todayLocal } from "$lib/server/bills/dates";
import { budgetReport } from "$lib/server/categories/budgets";
import { isSpendingAccount } from "$lib/ledger-types";
import { accounts, getDB, imports } from "$lib/server/db";
import { forecast } from "$lib/server/forecast";
import { pillar3aOverview } from "$lib/server/pillar3a";
import { deliver, type DispatchDeps } from "./dispatch";
import {
  digest,
  evaluateTriggers,
  type AccountFact,
  type BudgetFact,
  type Facts,
  type LowBalanceFact,
  type Pillar3aFact,
} from "./evaluate";
import {
  listEnabledChannelKinds,
  markSent,
  sentKeys,
  usersWithTriggers,
} from "./store";
import type { TriggerSettings } from "./types";
import { describeError } from "$lib/server/errors";

async function accountFacts(userId: string): Promise<AccountFact[]> {
  const lastImports = new Map(
    (
      await getDB()
        .select({ accountId: imports.accountId, last: max(imports.createdAt) })
        .from(imports)
        .where(eq(imports.userId, userId))
        .groupBy(imports.accountId)
    ).map((r) => [r.accountId, r.last]),
  );
  return (
    await getDB()
      .select({
        id: accounts.id,
        name: accounts.name,
        type: accounts.type,
        checkedAt: accounts.checkedAt,
      })
      .from(accounts)
      .where(and(eq(accounts.userId, userId), eq(accounts.archived, false)))
  ).flatMap((a) => {
    // An account that was never imported has no import to be late with.
    const imported = lastImports.get(a.id);
    if (!imported || !isSpendingAccount(a.type)) return [];
    // "Nothing new to import", confirmed by the user, counts like an import.
    const last =
      a.checkedAt !== null && a.checkedAt > imported ? a.checkedAt : imported;
    return [{ id: a.id, name: a.name, lastImportDate: todayLocal(last) }];
  });
}

const LOW_BALANCE_DAYS = 30;

/** The forecast's own low-balance warnings. */
async function lowBalanceFacts(
  userId: string,
  today: string,
): Promise<LowBalanceFact[]> {
  const cards = new Set(
    (
      await getDB()
        .select({ id: accounts.id })
        .from(accounts)
        .where(
          and(eq(accounts.userId, userId), eq(accounts.type, "credit_card")),
        )
    ).map((a) => a.id),
  );
  const view = await forecast(userId, today, LOW_BALANCE_DAYS);
  return view.accounts.flatMap((a) => {
    // A credit card is below zero by design: only a limit set for it counts.
    if (!a.warning || (a.threshold === null && cards.has(a.accountId))) {
      return [];
    }
    return [
      {
        accountId: a.accountId,
        name: a.name,
        currency: a.currency,
        date: a.warning.date,
        balance: a.warning.balance,
        negative: a.warning.negative,
        already: a.warning.date === today && a.startBalance < a.warning.limit,
      },
    ];
  });
}

async function pillar3aFact(
  userId: string,
  today: string,
): Promise<Pillar3aFact | null> {
  if (today.slice(5, 7) !== "12") return null;
  const overview = await pillar3aOverview(userId, today);
  // Payments are kept per portfolio: without an open one, what is left is unknown.
  if (!overview.portfolios.some((p) => !p.archived && p.closedOn === null)) {
    return null;
  }
  const year = Number(today.slice(0, 4));
  const entry = overview.years.find((y) => y.year === year);
  if (!entry || entry.limitUnconfirmed || entry.gap <= 0) return null;
  return { year, left: entry.gap };
}

export async function gatherFacts(
  userId: string,
  settings: TriggerSettings,
  now: Date,
): Promise<Facts> {
  const today = todayLocal(now);
  const month = today.slice(0, 7);
  const needBills = settings.billDueEnabled || settings.billOverdueEnabled;
  const budgets: BudgetFact[] = settings.budgetEnabled
    ? (await budgetReport(userId, month, "share")).currencies.flatMap((c) =>
        c.rows.map((r) => ({ ...r, currency: c.currency })),
      )
    : [];
  return {
    today,
    month,
    bills: needBills ? await billViews(userId, { today }) : [],
    budgets,
    accounts: settings.staleImportEnabled ? await accountFacts(userId) : [],
    lowBalances: settings.lowBalanceEnabled
      ? await lowBalanceFacts(userId, today)
      : [],
    pillar3a: settings.pillar3aEnabled
      ? await pillar3aFact(userId, today)
      : null,
  };
}

/**
 * One pass for every user: evaluates their triggers, drops events already
 * notified and sends the rest as one message. An event is only marked as sent
 * once a channel accepted it, so a failing channel is retried on the next pass.
 */
export async function runNotifications(
  deps: DispatchDeps,
  now: Date = new Date(),
): Promise<void> {
  for (const { userId, settings } of await usersWithTriggers()) {
    try {
      if ((await listEnabledChannelKinds(userId)).length === 0) continue;
      const done = await sentKeys(userId);
      const events = evaluateTriggers(
        settings,
        await gatherFacts(userId, settings, now),
      ).filter((e) => !done.has(e.key));
      const message = digest(events);
      if (!message) continue;
      if ((await deliver(userId, message, deps)) > 0) {
        await markSent(
          userId,
          events.map((e) => e.key),
        );
      }
    } catch (err) {
      console.error("notification run failed", describeError(err));
    }
  }
}
