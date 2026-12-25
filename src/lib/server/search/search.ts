import { and, asc, count, eq, inArray, or, type SQL } from "drizzle-orm";
import { z } from "zod";
import type { AccountType } from "$lib/ledger-types";
import { minor } from "$lib/money";
import { todayLocal } from "$lib/server/bills/dates";
import { filterBills } from "$lib/server/bills/list";
import { billViews, type BillWithStatus } from "$lib/server/bills/status";
import {
  accounts,
  categories,
  first,
  getDB,
  institutions,
  likeContains,
  transactions,
} from "$lib/server/db";
import {
  paymentAmountCondition,
  paymentOrderBy,
  type PaymentView,
} from "$lib/server/ledger/payments";
import { isAmountBound, parseMoneyInput } from "$lib/server/ledger/schemas";
import {
  MIN_IDENTIFIER_SEARCH,
  decorate,
  textCondition,
  toRow,
  transactionColumns,
} from "$lib/server/ledger/transactions";

export const SEARCH_LIMITS = { accounts: 5, bills: 8, payments: 12 };

const MIN_QUERY_LENGTH = 2;
const MAX_QUERY_LENGTH = 200;

export const searchQuerySchema = z
  .string()
  .catch("")
  .transform((s) => s.trim().slice(0, MAX_QUERY_LENGTH).trim());

export interface AccountMatch {
  id: string;
  name: string;
  type: AccountType;
  currency: string;
  iban: string | null;
  archived: boolean;
  institution: {
    id: string;
    name: string;
    color: string | null;
    logoVersion: string | null;
  } | null;
}

/** How the payments page can show the same set; null when it cannot. */
export type AllPayments =
  { q: string } | { atLeast: string; atMost: string } | null;

export interface SearchResults {
  q: string;
  tooShort: boolean;
  accounts: { items: AccountMatch[]; total: number };
  bills: {
    items: BillWithStatus[];
    total: number;
    /** Whether the bills list finds the same set for `q`. */
    inList: boolean;
  };
  payments: { items: PaymentView[]; total: number; all: AllPayments };
}

async function searchAccounts(
  userId: string,
  q: string,
): Promise<SearchResults["accounts"]> {
  const compact = q.replace(/\s+/g, "");
  const identifiers =
    compact.length >= MIN_IDENTIFIER_SEARCH ? [...new Set([q, compact])] : [];
  const rows = await getDB()
    .select({
      id: accounts.id,
      name: accounts.name,
      type: accounts.type,
      currency: accounts.currency,
      iban: accounts.iban,
      archived: accounts.archived,
      institutionId: institutions.id,
      institutionName: institutions.name,
      institutionColor: institutions.color,
      institutionLogoVersion: institutions.logoVersion,
    })
    .from(accounts)
    .leftJoin(
      institutions,
      and(
        eq(institutions.id, accounts.institutionId),
        eq(institutions.userId, userId),
      ),
    )
    .where(
      and(
        eq(accounts.userId, userId),
        or(
          likeContains(accounts.name, q),
          likeContains(institutions.name, q),
          ...identifiers.map((term) => likeContains(accounts.iban, term)),
        ),
      ),
    )
    .orderBy(
      asc(accounts.archived),
      asc(accounts.sortOrder),
      asc(accounts.name),
      asc(accounts.id),
    );
  return {
    items: rows.slice(0, SEARCH_LIMITS.accounts).map((r) => ({
      id: r.id,
      name: r.name,
      type: r.type,
      currency: r.currency,
      iban: r.iban,
      archived: r.archived,
      institution: r.institutionId
        ? {
            id: r.institutionId,
            name: r.institutionName!,
            color: r.institutionColor,
            logoVersion: r.institutionLogoVersion,
          }
        : null,
    })),
    total: rows.length,
  };
}

/** `q` as an amount in the minor units of `currency`, without its sign. */
function amountIn(q: string, currency: string) {
  const parsed = parseMoneyInput(q, currency);
  return parsed.ok ? minor(Math.abs(parsed.value)) : null;
}

async function searchBills(
  userId: string,
  q: string,
): Promise<SearchResults["bills"]> {
  const views = await billViews(userId, { today: todayLocal() });
  const query = { q, status: "all" as const };
  const listed = filterBills(views, query);
  // The list reads every amount with two decimals; here each bill's currency counts.
  const byText = new Set(
    filterBills(views, query, { hidden: ["amounts"] }).map((v) => v.id),
  );
  const matches = filterBills(views, { q: "", status: "all" }).filter(
    (v) =>
      byText.has(v.id) ||
      (v.amount !== null && Math.abs(v.amount) === amountIn(q, v.currency)),
  );
  const ids = new Set(matches.map((v) => v.id));
  return {
    items: matches.slice(0, SEARCH_LIMITS.bills),
    total: matches.length,
    inList: listed.length === ids.size && listed.every((v) => ids.has(v.id)),
  };
}

async function amountCondition(
  userId: string,
  q: string,
): Promise<SQL | undefined> {
  const currencies = await getDB()
    .selectDistinct({ currency: transactions.currency })
    .from(transactions)
    .where(eq(transactions.userId, userId))
    .orderBy(asc(transactions.currency));
  return or(
    ...currencies.flatMap(({ currency }) => {
      const amount = amountIn(q, currency);
      return amount === null
        ? []
        : [
            and(
              eq(transactions.currency, currency),
              inArray(transactions.amount, [amount, minor(-amount)]),
            ),
          ];
    }),
  );
}

async function countPayments(userId: string, condition: SQL | undefined) {
  return (await first(
    getDB()
      .select({ n: count() })
      .from(transactions)
      .where(and(eq(transactions.userId, userId), condition))
      .limit(1),
  ))!.n;
}

async function allPayments(
  userId: string,
  q: string,
  total: number,
  text: SQL | undefined,
  amount: SQL | undefined,
): Promise<AllPayments> {
  if (!amount) return { q };
  const bound = q
    .replace(/[\s'’]/g, "")
    .replace(",", ".")
    .replace(/^[+-]/, "");
  if (isAmountBound(bound)) {
    // The list compares amounts in its own way, so what it would show is counted.
    const filters = { atLeast: bound, atMost: bound };
    const listed = await paymentAmountCondition(userId, filters);
    if (
      (await countPayments(userId, amount)) === total &&
      (await countPayments(userId, listed)) === total
    ) {
      return filters;
    }
  }
  return (await countPayments(userId, text)) === total ? { q } : null;
}

async function searchPayments(
  userId: string,
  q: string,
): Promise<SearchResults["payments"]> {
  const text = textCondition(q);
  const amount = await amountCondition(userId, q);
  const condition = or(text, amount);
  const total = await countPayments(userId, condition);
  const rows = await getDB()
    .select({
      ...transactionColumns,
      accountName: accounts.name,
      accountType: accounts.type,
      categoryName: categories.name,
    })
    .from(transactions)
    .innerJoin(
      accounts,
      and(eq(accounts.id, transactions.accountId), eq(accounts.userId, userId)),
    )
    .leftJoin(
      categories,
      and(
        eq(categories.id, transactions.categoryId),
        eq(categories.userId, userId),
      ),
    )
    .where(and(eq(transactions.userId, userId), condition))
    .orderBy(...paymentOrderBy("date", "desc"))
    .limit(SEARCH_LIMITS.payments);
  return {
    items: await decorate(userId, rows.map(toRow)),
    total,
    all: await allPayments(userId, q, total, text, amount),
  };
}

/** Accounts, bills and payments of the user matching `input`, the first few of each. */
export async function searchEverything(
  userId: string,
  input: string,
): Promise<SearchResults> {
  const q = searchQuerySchema.parse(input);
  if (q.length < MIN_QUERY_LENGTH) {
    return {
      q,
      tooShort: q !== "",
      accounts: { items: [], total: 0 },
      bills: { items: [], total: 0, inList: true },
      payments: { items: [], total: 0, all: null },
    };
  }
  return {
    q,
    tooShort: false,
    accounts: await searchAccounts(userId, q),
    bills: await searchBills(userId, q),
    payments: await searchPayments(userId, q),
  };
}
