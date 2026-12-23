import { and, eq, gte, lt, lte } from "drizzle-orm";
import {
  FULL_SHARE_BPS,
  minor,
  shareOf,
  type Minor,
  type ShareBasis,
} from "$lib/money";
import { accounts, first, getDB, transactions } from "$lib/server/db";
import { loadTransferExclusion } from "$lib/server/transfers/exclusion";
import { monthBounds, previousMonth } from "./dates";

export interface CurrencyMonthTotals {
  currency: string;
  income: Minor;
  /** Positive number. */
  expenses: Minor;
  /** income - expenses. */
  net: Minor;
}

export interface MonthSummary {
  month: string;
  previousMonth: string;
  /** Same currencies, in the same order, in both lists (zeros where a month has none). */
  totals: CurrencyMonthTotals[];
  previousTotals: CurrencyMonthTotals[];
}

/**
 * Income and expenses of a "YYYY-MM" month, per currency, plus the previous
 * month for comparison. Archived accounts count: their payments happened.
 *
 * Transfers between the user's own accounts are excluded: rows in a linked
 * transfer (paired or mirrored), and, for rows that are not linked, the
 * heuristic in `loadTransferExclusion` (counterparty IBAN of another own
 * account, or a pillar 3a deposit reference). Transfers whose counterparty
 * carries no IBAN and were not linked cannot be recognised and count as income
 * or expense. With basis "share" every transaction is scaled by the ownership
 * share of its account (rounded per transaction, see `shareOf`); the transfer
 * check is unchanged. Amounts are bucketed by the account's currency (as in net worth). Income is the sum of positive amounts, expenses the sum of
 * negative ones (reversals are not netted against the original).
 */
export async function monthSummary(
  userId: string,
  { month, basis = "total" }: { month: string; basis?: ShareBasis },
): Promise<MonthSummary> {
  const db = getDB();
  const prev = previousMonth(month);
  const own = await db
    .select({
      id: accounts.id,
      currency: accounts.currency,
      shareBps: accounts.shareBps,
    })
    .from(accounts)
    .where(eq(accounts.userId, userId));
  const currencyOf = new Map(own.map((a) => [a.id, a.currency]));
  const shareBpsOf = new Map(own.map((a) => [a.id, a.shareBps]));
  const exclusion = await loadTransferExclusion(userId);

  const rows = await db
    .select({
      id: transactions.id,
      accountId: transactions.accountId,
      bookingDate: transactions.bookingDate,
      amount: transactions.amount,
      currency: transactions.currency,
      reference: transactions.reference,
      counterpartyIban: transactions.counterpartyIban,
      source: transactions.source,
    })
    .from(transactions)
    .where(
      and(
        eq(transactions.userId, userId),
        gte(transactions.bookingDate, monthBounds(prev).first),
        lte(transactions.bookingDate, monthBounds(month).last),
      ),
    );

  const acc = new Map<string, { income: number; expenses: number }>();
  const bucket = (m: string, currency: string) => {
    const key = `${m}|${currency}`;
    let b = acc.get(key);
    if (!b) {
      b = { income: 0, expenses: 0 };
      acc.set(key, b);
    }
    return b;
  };
  const currencies = new Set<string>();
  for (const t of rows) {
    const currency = currencyOf.get(t.accountId);
    if (currency === undefined) continue;
    if (exclusion.isTransfer(t)) continue;
    currencies.add(currency);
    const b = bucket(t.bookingDate.slice(0, 7), currency);
    const amount =
      basis === "share"
        ? shareOf(t.amount, shareBpsOf.get(t.accountId)!)
        : t.amount;
    if (amount > 0) b.income += amount;
    else b.expenses -= amount;
  }

  const sorted = [...currencies].sort();
  const totalsFor = (m: string): CurrencyMonthTotals[] =>
    sorted.map((currency) => {
      const b = acc.get(`${m}|${currency}`) ?? { income: 0, expenses: 0 };
      return {
        currency,
        income: minor(b.income),
        expenses: minor(b.expenses),
        net: minor(b.income - b.expenses),
      };
    });
  return {
    month,
    previousMonth: prev,
    totals: totalsFor(month),
    previousTotals: totalsFor(prev),
  };
}

/** Whether a shared account, archived or not, has payments in the month or the one before. */
export async function hasSharedPayments(
  userId: string,
  month: string,
): Promise<boolean> {
  const row = await first(
    getDB()
      .select({ id: transactions.id })
      .from(transactions)
      .innerJoin(accounts, eq(accounts.id, transactions.accountId))
      .where(
        and(
          eq(transactions.userId, userId),
          eq(accounts.userId, userId),
          lt(accounts.shareBps, FULL_SHARE_BPS),
          gte(
            transactions.bookingDate,
            monthBounds(previousMonth(month)).first,
          ),
          lte(transactions.bookingDate, monthBounds(month).last),
        ),
      )
      .limit(1),
  );
  return row !== undefined;
}
