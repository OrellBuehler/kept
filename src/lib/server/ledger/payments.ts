import {
  and,
  asc,
  count,
  desc,
  eq,
  gt,
  gte,
  inArray,
  isNotNull,
  isNull,
  lt,
  lte,
  or,
  sql,
  type SQL,
} from "drizzle-orm";
import { z } from "zod";
import {
  DEFAULT_PAYMENT_SORT,
  DEFAULT_UPCOMING_DAYS,
  MAX_UPCOMING_DAYS,
  PAYMENT_DIRECTIONS,
  PAYMENT_SORTS,
  SORT_ORDERS,
  defaultOrder,
  type PaymentDirection,
  type PaymentSort,
  type SortOrder,
} from "$lib/payments-types";
import type { AccountType } from "$lib/ledger-types";
import { minor, type Minor } from "$lib/money";
import {
  accounts,
  categories,
  first,
  getDB,
  transactions,
  transactionSplits,
} from "$lib/server/db";
import { loadTransferExclusion } from "$lib/server/transfers/exclusion";
import {
  DEFAULT_PAGE_SIZE,
  MAX_PAGE_SIZE,
  boundIn,
  currencySchema,
  dateSchema,
  isAmountBound,
  plainAmountBound,
  type TransactionFilters,
} from "./schemas";
import {
  categoryParts,
  hasSplit,
  loadSplits,
  type CategoryPart,
} from "./splits";
import {
  absoluteAmountConditions,
  decorate,
  filterConditions,
  toRow,
  transactionColumns,
  type TransactionPage,
  type TransactionView,
} from "./transactions";

/** A payment as the all-accounts list shows it: the transaction plus the names a row needs. */
export interface PaymentView extends TransactionView {
  accountName: string;
  accountType: AccountType;
  categoryName: string | null;
}

export interface PaymentPage extends Omit<TransactionPage, "items"> {
  items: PaymentView[];
}

/**
 * Filters of the all-accounts list. The date, text and amount filters of
 * `TransactionFilters` apply, except that the amount bounds are decimal text
 * ("12.50", signed: outgoing is negative) read in each payment's own currency,
 * because the accounts have different ones.
 */
export interface PaymentFilters extends Omit<
  TransactionFilters,
  "minAmount" | "maxAmount" | "atLeast" | "atMost"
> {
  minAmount?: string;
  maxAmount?: string;
  /** Unsigned decimal text, compared with the absolute amount. */
  atLeast?: string;
  atMost?: string;
  accountIds?: readonly string[];
  /** This category and its subcategories. */
  categoryId?: string;
  /** With `categoryId`: the category alone, without its subcategories. */
  direct?: boolean;
  uncategorized?: boolean;
  direction?: PaymentDirection;
  currency?: string;
  /** False leaves out transfers between own accounts, as budgets and dashboard do. */
  transfers?: boolean;
}

export interface PaymentOptions {
  filters?: PaymentFilters;
  sort?: PaymentSort;
  order?: SortOrder;
  page?: number;
  pageSize?: number;
}

/** Money in and out of the filtered payments in one currency; currencies are never added up. */
export interface CurrencyTotal {
  currency: string;
  count: number;
  /** Sum of the payments above zero. */
  inflow: Minor;
  /** Sum of the payments below zero (zero or negative). */
  outflow: Minor;
  /** The part of the above that moves money between the user's own accounts. */
  transfers: { count: number; inflow: Minor; outflow: Minor };
}

const NOTHING = eq(transactions.id, "");

/**
 * The ORDER BY of a payment list: always total (booking date, insertion order
 * and id break every tie, newest first unless the sort is by date). Names sort
 * case-insensitively; a payment without counterparty sorts last in both orders.
 * The query must join `accounts` for the `account` sort.
 */
export function paymentOrderBy(
  sort: PaymentSort = DEFAULT_PAYMENT_SORT,
  order: SortOrder = defaultOrder(sort),
): SQL[] {
  const dir = order === "asc" ? asc : desc;
  const newestFirst = [
    desc(transactions.bookingDate),
    desc(transactions.seq),
    desc(transactions.id),
  ];
  switch (sort) {
    case "date":
      return [
        dir(transactions.bookingDate),
        dir(transactions.seq),
        dir(transactions.id),
      ];
    case "amount":
      return [dir(transactions.amount), ...newestFirst];
    case "counterparty":
      return [
        asc(sql`${transactions.counterpartyName} is null`),
        dir(sql`lower(${transactions.counterpartyName})`),
        ...newestFirst,
      ];
    case "account":
      return [
        dir(sql`lower(${accounts.name})`),
        asc(accounts.id),
        ...newestFirst,
      ];
  }
}

type Edge = Parameters<typeof boundIn>[2];

/** The amount bounds of the filters, read in the currency of each account. */
export async function paymentAmountCondition(
  userId: string,
  f: PaymentFilters,
): Promise<SQL | undefined> {
  const bounds = [f.minAmount, f.maxAmount, f.atLeast, f.atMost];
  if (bounds.every((b) => b === undefined)) return undefined;
  const bound = (raw: string | undefined, currency: string, edge: Edge) =>
    raw === undefined ? undefined : boundIn(raw, currency, edge);
  const currencies = (
    await getDB()
      .selectDistinct({ currency: accounts.currency })
      .from(accounts)
      .where(eq(accounts.userId, userId))
      .orderBy(asc(accounts.currency))
  ).map((r) => r.currency);
  if (currencies.length === 0) return NOTHING;
  return or(
    ...currencies.map((currency) =>
      and(
        eq(transactions.currency, currency),
        f.minAmount !== undefined
          ? gte(transactions.amount, boundIn(f.minAmount, currency, "min"))
          : undefined,
        f.maxAmount !== undefined
          ? lte(transactions.amount, boundIn(f.maxAmount, currency, "max"))
          : undefined,
        ...absoluteAmountConditions(
          bound(f.atLeast, currency, "min"),
          bound(f.atMost, currency, "max"),
        ),
      ),
    ),
  );
}

/** The chosen category, with its subcategories unless `direct`. */
async function categoryIdsOf(
  userId: string,
  categoryId: string,
  direct: boolean,
): Promise<string[]> {
  return (
    await getDB()
      .select({ id: categories.id })
      .from(categories)
      .where(
        and(
          eq(categories.userId, userId),
          or(
            eq(categories.id, categoryId),
            direct ? undefined : eq(categories.parentId, categoryId),
          ),
        ),
      )
      .orderBy(asc(categories.id))
  ).map((r) => r.id);
}

/** Payments whose own category or one of whose parts is in the chosen one. */
async function categoryCondition(
  userId: string,
  categoryId: string,
  direct: boolean,
): Promise<SQL | undefined> {
  const ids = await categoryIdsOf(userId, categoryId, direct);
  return ids.length === 0
    ? NOTHING
    : or(
        inArray(transactions.categoryId, ids),
        hasSplit(userId, inArray(transactionSplits.categoryId, ids)),
      );
}

/** Which parts of a matching payment the category filters are about; null without one. */
async function partFilter(
  userId: string,
  f: PaymentFilters,
): Promise<((part: CategoryPart) => boolean) | null> {
  if (f.categoryId === undefined && f.uncategorized === undefined) return null;
  const ids =
    f.categoryId === undefined
      ? null
      : new Set(await categoryIdsOf(userId, f.categoryId, f.direct === true));
  return (part) =>
    (ids === null || (part.categoryId !== null && ids.has(part.categoryId))) &&
    (f.uncategorized === undefined ||
      f.uncategorized === (part.categoryId === null));
}

async function paymentWhere(
  userId: string,
  f: PaymentFilters,
): Promise<SQL | undefined> {
  const shared: TransactionFilters = { from: f.from, to: f.to, q: f.q };
  return and(
    eq(transactions.userId, userId),
    ...filterConditions(shared),
    await paymentAmountCondition(userId, f),
    f.accountIds !== undefined
      ? f.accountIds.length === 0
        ? NOTHING
        : inArray(transactions.accountId, [...f.accountIds])
      : undefined,
    f.categoryId !== undefined
      ? await categoryCondition(userId, f.categoryId, f.direct === true)
      : undefined,
    f.currency !== undefined
      ? eq(transactions.currency, f.currency)
      : undefined,
    f.uncategorized === true
      ? or(
          isNull(transactions.categoryId),
          hasSplit(userId, isNull(transactionSplits.categoryId)),
        )
      : undefined,
    f.uncategorized === false
      ? or(
          isNotNull(transactions.categoryId),
          hasSplit(userId, isNotNull(transactionSplits.categoryId)),
        )
      : undefined,
    f.direction === "in" ? gt(transactions.amount, minor(0)) : undefined,
    f.direction === "out" ? lt(transactions.amount, minor(0)) : undefined,
  );
}

const ownAccount = (userId: string) =>
  and(eq(accounts.id, transactions.accountId), eq(accounts.userId, userId));

/** Uncategorized means "needs a category", which a transfer between own accounts does not. */
const leavesOutTransfers = (f: PaymentFilters) =>
  f.uncategorized === true || f.transfers === false;

/** The matching payments, with just the columns that deciding on transfers and adding up take. */
async function matchingRows(
  userId: string,
  where: SQL | undefined,
  orderBy: SQL[],
) {
  return await getDB()
    .select({
      id: transactions.id,
      accountId: transactions.accountId,
      amount: transactions.amount,
      currency: transactions.currency,
      reference: transactions.reference,
      counterpartyIban: transactions.counterpartyIban,
      source: transactions.source,
      categoryId: transactions.categoryId,
    })
    .from(transactions)
    .innerJoin(accounts, ownAccount(userId))
    .where(where)
    .orderBy(...orderBy);
}

/**
 * The matching payments without the transfers between own accounts, in order.
 * Which rows are transfers is decided in code (`loadTransferExclusion`), so
 * every matching row is read.
 */
async function withoutTransfers(
  userId: string,
  where: SQL | undefined,
  orderBy: SQL[],
) {
  const exclusion = await loadTransferExclusion(userId);
  const rows = await matchingRows(userId, where, orderBy);
  return rows.filter((r) => !exclusion.isTransfer(r));
}

/**
 * Every transaction of every account of the user, paged. Sorted by `sort` and
 * `order` (default: booking date, newest first); filters as in `PaymentFilters`.
 * With `uncategorized` or `transfers: false`, transfers between own accounts
 * are left out.
 */
export async function listAllTransactions(
  userId: string,
  opts: PaymentOptions = {},
): Promise<PaymentPage> {
  const filters = opts.filters ?? {};
  const where = await paymentWhere(userId, filters);
  const orderBy = paymentOrderBy(opts.sort, opts.order);
  const pageSize = Math.max(1, Math.floor(opts.pageSize ?? DEFAULT_PAGE_SIZE));
  const requested = Math.max(1, Math.floor(opts.page ?? 1));

  const db = getDB();
  const listed = leavesOutTransfers(filters)
    ? await withoutTransfers(userId, where, orderBy)
    : null;
  const total = listed
    ? listed.length
    : (await first(
        db.select({ n: count() }).from(transactions).where(where).limit(1),
      ))!.n;
  const pageCount = Math.max(1, Math.ceil(total / pageSize));
  const page = Math.min(requested, pageCount);
  const start = (page - 1) * pageSize;
  const rows = await db
    .select({
      ...transactionColumns,
      accountName: accounts.name,
      accountType: accounts.type,
      categoryName: categories.name,
    })
    .from(transactions)
    .innerJoin(accounts, ownAccount(userId))
    .leftJoin(
      categories,
      and(
        eq(categories.id, transactions.categoryId),
        eq(categories.userId, userId),
      ),
    )
    .where(
      listed
        ? and(
            eq(transactions.userId, userId),
            inArray(
              transactions.id,
              listed.slice(start, start + pageSize).map((r) => r.id),
            ),
          )
        : where,
    )
    .orderBy(...orderBy)
    .limit(pageSize)
    .offset(listed ? 0 : start);
  const items = await decorate(userId, rows.map(toRow));
  return { items, total, page, pageSize, pageCount };
}

/**
 * Money in and out of everything the filters match (not just the page), per
 * currency, by currency code. With a category filter, a split payment counts
 * with the matching parts only.
 */
export async function paymentTotals(
  userId: string,
  filters: PaymentFilters = {},
): Promise<CurrencyTotal[]> {
  const where = await paymentWhere(userId, filters);
  const matches = await partFilter(userId, filters);
  const splits = matches ? await loadSplits(userId, where) : new Map();
  const matchedOnly = <
    R extends { id: string; amount: Minor; categoryId: string | null },
  >(
    rows: R[],
  ) =>
    rows.map((r): R => {
      const parts = splits.get(r.id);
      if (!matches || !parts) return r;
      const matched = categoryParts(r, parts).filter(matches);
      return {
        ...r,
        amount: minor(matched.reduce((sum, p) => sum + p.amount, 0)),
      };
    });
  if (leavesOutTransfers(filters)) {
    return addUp(
      matchedOnly(await withoutTransfers(userId, where, [])),
      () => false,
    );
  }
  const exclusion = await loadTransferExclusion(userId);
  return addUp(matchedOnly(await matchingRows(userId, where, [])), (r) =>
    exclusion.isTransfer(r),
  );
}

function addUp<R extends { currency: string; amount: Minor }>(
  rows: R[],
  isTransfer: (row: R) => boolean,
): CurrencyTotal[] {
  const empty = () => ({ count: 0, inflow: 0, outflow: 0 });
  const sums = new Map<
    string,
    { all: ReturnType<typeof empty>; own: ReturnType<typeof empty> }
  >();
  for (const r of rows) {
    const s = sums.get(r.currency) ?? { all: empty(), own: empty() };
    for (const part of isTransfer(r) ? [s.all, s.own] : [s.all]) {
      part.count += 1;
      if (r.amount > 0) part.inflow += r.amount;
      else part.outflow += r.amount;
    }
    sums.set(r.currency, s);
  }
  const total = (p: ReturnType<typeof empty>) => ({
    count: p.count,
    inflow: minor(p.inflow),
    outflow: minor(p.outflow),
  });
  return [...sums]
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([currency, s]) => ({
      currency,
      ...total(s.all),
      transfers: total(s.own),
    }));
}

export interface PaymentAccount {
  id: string;
  name: string;
  type: AccountType;
  currency: string;
  archived: boolean;
}

/** Every account of the user (archived ones too: their payments are still listed), for the account filter. */
export async function listPaymentAccounts(
  userId: string,
): Promise<PaymentAccount[]> {
  return await getDB()
    .select({
      id: accounts.id,
      name: accounts.name,
      type: accounts.type,
      currency: accounts.currency,
      archived: accounts.archived,
    })
    .from(accounts)
    .where(eq(accounts.userId, userId))
    .orderBy(asc(accounts.sortOrder), asc(accounts.name), asc(accounts.id));
}

// --- URL parameters ---------------------------------------------------------

/** What the filter form shows again: the text as typed, enums as the value in effect. */
export interface PaymentsFormValues {
  account: string[];
  category: string;
  uncategorized: boolean;
  from: string;
  to: string;
  q: string;
  min: string;
  max: string;
  atLeast: string;
  atMost: string;
  direction: PaymentDirection;
  currency: string;
  direct: boolean;
  transfers: boolean;
}

export interface ParsedPaymentsQuery {
  filters: PaymentFilters;
  raw: PaymentsFormValues;
  sort: PaymentSort;
  order: SortOrder;
  page: number;
  pageSize: number;
  /** Horizon of the upcoming payments, in days. */
  days: number;
  /** Invalid values are ignored and reported here, keyed by param name. */
  errors: Record<string, string[]>;
}

const MAX_ACCOUNT_FILTER = 100;
const idParam = z.string().min(1).max(64);
const truthy = z.stringbool();

/**
 * Parses `account` (repeatable, or comma-separated), `category`, `direct`, `uncategorized`,
 * `from`, `to`, `q`, `min`, `max`, `atLeast`, `atMost`, `direction`, `currency`, `transfers`,
 * `sort`, `order`, `page`, `pageSize`, `days`.
 * A value that does not parse is ignored and reported; the rest still applies.
 * `uncategorized` is ignored while a category is chosen, `direct` while none is.
 */
export function parsePaymentsQuery(
  params: URLSearchParams,
  defaultPageSize: number = DEFAULT_PAGE_SIZE,
): ParsedPaymentsQuery {
  const get = (k: string) => params.get(k)?.trim() ?? "";
  const errors: Record<string, string[]> = {};
  const filters: PaymentFilters = {};

  const account = [
    ...new Set(
      params
        .getAll("account")
        .flatMap((v) => v.split(","))
        .map((v) => v.trim())
        .filter((v) => v !== ""),
    ),
  ].slice(0, MAX_ACCOUNT_FILTER);
  const accountIds = account.filter((v) => idParam.safeParse(v).success);
  if (accountIds.length !== account.length) {
    errors.account = ["Choose an account from the list."];
  }
  if (accountIds.length > 0) filters.accountIds = accountIds;

  const raw: PaymentsFormValues = {
    account: accountIds,
    category: get("category"),
    uncategorized: false,
    from: get("from"),
    to: get("to"),
    q: get("q"),
    min: get("min"),
    max: get("max"),
    atLeast: get("atLeast"),
    atMost: get("atMost"),
    direction: "all",
    currency: "",
    direct: false,
    transfers: true,
  };

  if (raw.category !== "") {
    if (idParam.safeParse(raw.category).success) {
      filters.categoryId = raw.category;
    } else {
      errors.category = ["Choose a category from the list."];
      raw.category = "";
    }
  }
  const flag = (name: "uncategorized" | "direct" | "transfers") => {
    const value = get(name);
    if (value === "") return undefined;
    const r = truthy.safeParse(value);
    if (!r.success) errors[name] = ["Use true or false."];
    return r.data;
  };
  if (flag("uncategorized") && filters.categoryId === undefined) {
    raw.uncategorized = true;
    filters.uncategorized = true;
  }
  if (flag("direct") && filters.categoryId !== undefined) {
    raw.direct = true;
    filters.direct = true;
  }
  if (flag("transfers") === false) {
    raw.transfers = false;
    filters.transfers = false;
  }
  if (get("currency") !== "") {
    const r = currencySchema.safeParse(get("currency"));
    if (r.success) raw.currency = filters.currency = r.data;
    else errors.currency = [r.error.issues[0]!.message];
  }

  for (const key of ["from", "to"] as const) {
    if (raw[key] === "") continue;
    const r = dateSchema.safeParse(raw[key]);
    if (r.success) filters[key] = r.data;
    else errors[key] = [r.error.issues[0]!.message];
  }
  if (raw.q !== "") filters.q = raw.q.slice(0, 200);
  for (const [param, key] of [
    ["min", "minAmount"],
    ["max", "maxAmount"],
  ] as const) {
    if (raw[param] === "") continue;
    if (isAmountBound(raw[param])) filters[key] = raw[param];
    else errors[param] = ["Enter a valid amount, e.g. 12.50."];
  }
  for (const key of ["atLeast", "atMost"] as const) {
    if (raw[key] === "") continue;
    const bound = plainAmountBound(raw[key]);
    if (bound !== null) filters[key] = bound;
    else errors[key] = ["Enter a valid amount, e.g. 12.50."];
  }

  const direction = get("direction");
  if (direction !== "") {
    const r = z.enum(PAYMENT_DIRECTIONS).safeParse(direction);
    if (r.success) {
      raw.direction = r.data;
      if (r.data !== "all") filters.direction = r.data;
    } else {
      errors.direction = [`Use one of: ${PAYMENT_DIRECTIONS.join(", ")}.`];
    }
  }

  let sort: PaymentSort = DEFAULT_PAYMENT_SORT;
  if (get("sort") !== "") {
    const r = z.enum(PAYMENT_SORTS).safeParse(get("sort"));
    if (r.success) sort = r.data;
    else errors.sort = [`Use one of: ${PAYMENT_SORTS.join(", ")}.`];
  }
  let order = defaultOrder(sort);
  if (get("order") !== "") {
    const r = z.enum(SORT_ORDERS).safeParse(get("order"));
    if (r.success) order = r.data;
    else errors.order = [`Use one of: ${SORT_ORDERS.join(", ")}.`];
  }

  const int = (k: string, fallback: number) => {
    const v = get(k);
    return /^\d{1,6}$/.test(v) ? Number(v) : fallback;
  };
  let days = DEFAULT_UPCOMING_DAYS;
  if (get("days") !== "") {
    const n = int("days", 0);
    if (n >= 1 && n <= MAX_UPCOMING_DAYS) days = n;
    else errors.days = [`Use 1 to ${MAX_UPCOMING_DAYS} days.`];
  }

  return {
    filters,
    raw,
    sort,
    order,
    page: Math.max(1, int("page", 1)),
    pageSize: Math.min(
      MAX_PAGE_SIZE,
      Math.max(1, int("pageSize", defaultPageSize)),
    ),
    days,
    errors,
  };
}
