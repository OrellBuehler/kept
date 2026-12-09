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
import { currencyExponent, minor, parseAmount, type Minor } from "$lib/money";
import {
  accounts,
  categories,
  first,
  getDB,
  transactions,
} from "$lib/server/db";
import {
  DEFAULT_PAGE_SIZE,
  MAX_PAGE_SIZE,
  dateSchema,
  type TransactionFilters,
} from "./schemas";
import {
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
  "minAmount" | "maxAmount"
> {
  minAmount?: string;
  maxAmount?: string;
  accountIds?: readonly string[];
  /** This category and its subcategories. */
  categoryId?: string;
  uncategorized?: boolean;
  direction?: PaymentDirection;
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

/** Decimals an amount bound may have; more than any currency's minor unit. */
const PRECISION = 4;

/** A decimal bound in the minor units of `currency`: a min rounds up, a max rounds down. */
function boundIn(raw: string, currency: string, edge: "min" | "max"): Minor {
  const exponent = Math.min(currencyExponent(currency), PRECISION);
  const scale = 10 ** (PRECISION - exponent);
  const fine = parseAmount(raw, PRECISION);
  const remainder = fine % scale;
  const floor = (fine - remainder) / scale - (remainder < 0 ? 1 : 0);
  return minor(edge === "min" && remainder !== 0 ? floor + 1 : floor);
}

export function isAmountBound(raw: string): boolean {
  try {
    parseAmount(raw, PRECISION);
    return true;
  } catch (err) {
    if (err instanceof SyntaxError || err instanceof RangeError) return false;
    throw err;
  }
}

async function amountCondition(
  userId: string,
  f: PaymentFilters,
): Promise<SQL | undefined> {
  if (f.minAmount === undefined && f.maxAmount === undefined) return undefined;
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
      ),
    ),
  );
}

async function categoryCondition(
  userId: string,
  categoryId: string,
): Promise<SQL> {
  const ids = (
    await getDB()
      .select({ id: categories.id })
      .from(categories)
      .where(
        and(
          eq(categories.userId, userId),
          or(
            eq(categories.id, categoryId),
            eq(categories.parentId, categoryId),
          ),
        ),
      )
      .orderBy(asc(categories.id))
  ).map((r) => r.id);
  return ids.length === 0 ? NOTHING : inArray(transactions.categoryId, ids);
}

async function paymentWhere(
  userId: string,
  f: PaymentFilters,
): Promise<SQL | undefined> {
  const shared: TransactionFilters = { from: f.from, to: f.to, q: f.q };
  return and(
    eq(transactions.userId, userId),
    ...filterConditions(shared),
    await amountCondition(userId, f),
    f.accountIds !== undefined
      ? f.accountIds.length === 0
        ? NOTHING
        : inArray(transactions.accountId, [...f.accountIds])
      : undefined,
    f.categoryId !== undefined
      ? await categoryCondition(userId, f.categoryId)
      : undefined,
    f.uncategorized === true ? isNull(transactions.categoryId) : undefined,
    f.uncategorized === false ? isNotNull(transactions.categoryId) : undefined,
    f.direction === "in" ? gt(transactions.amount, minor(0)) : undefined,
    f.direction === "out" ? lt(transactions.amount, minor(0)) : undefined,
  );
}

/**
 * Every transaction of every account of the user, paged. Sorted by `sort` and
 * `order` (default: booking date, newest first); filters as in `PaymentFilters`.
 */
export async function listAllTransactions(
  userId: string,
  opts: PaymentOptions = {},
): Promise<PaymentPage> {
  const where = await paymentWhere(userId, opts.filters ?? {});
  const pageSize = Math.max(1, Math.floor(opts.pageSize ?? DEFAULT_PAGE_SIZE));
  const requested = Math.max(1, Math.floor(opts.page ?? 1));

  const db = getDB();
  const total = (await first(
    db.select({ n: count() }).from(transactions).where(where).limit(1),
  ))!.n;
  const pageCount = Math.max(1, Math.ceil(total / pageSize));
  const page = Math.min(requested, pageCount);
  const rows = await db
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
    .where(where)
    .orderBy(...paymentOrderBy(opts.sort, opts.order))
    .limit(pageSize)
    .offset((page - 1) * pageSize);
  const items = await decorate(userId, rows.map(toRow));
  return { items, total, page, pageSize, pageCount };
}

/** Money in and out of everything the filters match (not just the page), per currency, by currency code. */
export async function paymentTotals(
  userId: string,
  filters: PaymentFilters = {},
): Promise<CurrencyTotal[]> {
  const rows = await getDB()
    .select({
      currency: transactions.currency,
      count: count(),
      inflow:
        sql<number>`coalesce(sum(case when ${transactions.amount} > 0 then ${transactions.amount} else 0 end), 0)`.mapWith(
          Number,
        ),
      outflow:
        sql<number>`coalesce(sum(case when ${transactions.amount} < 0 then ${transactions.amount} else 0 end), 0)`.mapWith(
          Number,
        ),
    })
    .from(transactions)
    .where(await paymentWhere(userId, filters))
    .groupBy(transactions.currency)
    .orderBy(asc(transactions.currency));
  return rows.map((r) => ({
    currency: r.currency,
    count: r.count,
    inflow: minor(r.inflow),
    outflow: minor(r.outflow),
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
  direction: PaymentDirection;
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
 * Parses `account` (repeatable, or comma-separated), `category`, `uncategorized`, `from`, `to`,
 * `q`, `min`, `max`, `direction`, `sort`, `order`, `page`, `pageSize`, `days`.
 * A value that does not parse is ignored and reported; the rest still applies.
 * `uncategorized` is ignored while a category is chosen.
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
    direction: "all",
  };

  if (raw.category !== "") {
    if (idParam.safeParse(raw.category).success) {
      filters.categoryId = raw.category;
    } else {
      errors.category = ["Choose a category from the list."];
      raw.category = "";
    }
  }
  const flag = get("uncategorized");
  if (flag !== "") {
    const r = truthy.safeParse(flag);
    if (!r.success) errors.uncategorized = ["Use true or false."];
    else if (r.data && filters.categoryId === undefined) {
      raw.uncategorized = true;
      filters.uncategorized = true;
    }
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
