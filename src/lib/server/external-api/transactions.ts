import {
  and,
  eq,
  exists,
  gt,
  gte,
  inArray,
  isNotNull,
  isNull,
  lt,
  lte,
  notExists,
  or,
} from "drizzle-orm";
import { z } from "zod";
import type { Minor } from "$lib/money";
import {
  PAYMENT_SORTS,
  SORT_ORDERS,
  defaultOrder,
  type SortOrder,
} from "$lib/payments-types";
import type { Grant } from "$lib/server/auth/grant";
import {
  accounts,
  billAllocations,
  first,
  getDB,
  likeContains,
  transactions,
  transactionSplits,
} from "$lib/server/db";
import { hasSplit, splitsOf } from "$lib/server/ledger/splits";
import { paymentOrderBy } from "$lib/server/ledger/payments";
import { hides, refuseHidden, refuseSearch } from "$lib/server/redaction";
import {
  accountAllowed,
  categoryAllowed,
  transactionVisibility,
  type Visibility,
} from "$lib/server/ledger/visibility";
import {
  DEFAULT_LIMIT,
  ApiError,
  dateParam,
  decodeCursor,
  encodeCursor,
  iso,
  notFoundError,
  pagingQuery,
  type Key,
  type Page,
} from "./http";
import { transactionUrl } from "./urls";

export interface TransactionDto {
  id: string;
  accountId: string;
  bookingDate: string;
  /** Signed minor units of `currency`: outgoing is negative. */
  amount: Minor;
  currency: string;
  counterpartyName: string | null;
  description: string | null;
  categoryId: string | null;
  /** Parts filed under other categories; `categoryId` covers the rest. Empty when not split. */
  splits: { categoryId: string | null; amount: Minor }[];
  /** Bills this payment is allocated to. */
  billIds: string[];
  url: string;
  updatedAt: string;
}

/** What the MCP server shows on top of the REST shape: the owner's note (never IBANs or references). */
export interface TransactionDetailDto extends TransactionDto {
  note: string | null;
  splits: {
    categoryId: string | null;
    amount: Minor;
    note: string | null;
  }[];
}

/** A restricted credential gets the parts of categories it may see, and no other. */
async function visibleSplits(
  userId: string,
  visibility: Visibility,
  ids: readonly string[],
): Promise<Map<string, TransactionDetailDto["splits"]>> {
  return new Map(
    [...(await splitsOf(userId, ids))].map(([id, list]) => [
      id,
      list
        .filter((s) => categoryAllowed(visibility, s.categoryId))
        .map(({ categoryId, amount, note }) => ({ categoryId, amount, note })),
    ]),
  );
}

const MAX_SEARCH = 100;

const flag = z
  .enum(["true", "false"], "Use true or false.")
  .transform((v) => v === "true");

export const transactionsQuery = z.object({
  ...pagingQuery,
  from: dateParam.optional(),
  to: dateParam.optional(),
  categoryId: z.string().min(1).max(64).optional(),
  accountId: z.string().min(1).max(64).optional(),
  /** Only payments without a category (`true`) or with one (`false`). */
  uncategorized: flag.optional(),
  /** Only payments no bill is allocated to (`true`) or that are allocated to one (`false`). */
  unmatched: flag.optional(),
  q: z
    .string()
    .max(MAX_SEARCH)
    .transform((s) => s.trim())
    .optional(),
  /** Default `date`. Sorting by `account` needs the accounts:read permission (it orders by account name). */
  sort: z
    .enum(PAYMENT_SORTS, `Use one of: ${PAYMENT_SORTS.join(", ")}.`)
    .optional(),
  /** Default `desc` for `date` and `amount`, `asc` for `counterparty` and `account`. */
  order: z
    .enum(SORT_ORDERS, `Use one of: ${SORT_ORDERS.join(", ")}.`)
    .optional(),
});
export type TransactionsQuery = z.output<typeof transactionsQuery>;

const columns = {
  id: transactions.id,
  accountId: transactions.accountId,
  bookingDate: transactions.bookingDate,
  seq: transactions.seq,
  amount: transactions.amount,
  currency: transactions.currency,
  counterpartyName: transactions.counterpartyName,
  description: transactions.description,
  reference: transactions.reference,
  note: transactions.note,
  categoryId: transactions.categoryId,
  updatedAt: transactions.updatedAt,
};

type Row = {
  id: string;
  accountId: string;
  bookingDate: string;
  amount: Minor;
  currency: string;
  counterpartyName: string | null;
  description: string | null;
  reference: string | null;
  note: string | null;
  categoryId: string | null;
  updatedAt: Date;
};

interface Allocated {
  billIds: string[];
  /** Latest change to one of the allocations (allocating does not touch the transaction row). */
  changedAt: Date | null;
}

async function allocatedBills(
  userId: string,
  ids: readonly string[],
): Promise<Map<string, Allocated>> {
  const out = new Map<string, Allocated>();
  if (ids.length === 0) return out;
  const rows = await getDB()
    .select({
      transactionId: billAllocations.transactionId,
      billId: billAllocations.billId,
      updatedAt: billAllocations.updatedAt,
    })
    .from(billAllocations)
    .where(
      and(
        eq(billAllocations.userId, userId),
        inArray(billAllocations.transactionId, [...ids]),
      ),
    )
    .orderBy(billAllocations.billId);
  for (const r of rows) {
    const entry = out.get(r.transactionId);
    if (!entry) {
      out.set(r.transactionId, { billIds: [r.billId], changedAt: r.updatedAt });
      continue;
    }
    entry.billIds.push(r.billId);
    if (!entry.changedAt || r.updatedAt > entry.changedAt) {
      entry.changedAt = r.updatedAt;
    }
  }
  return out;
}

function toDetail(
  r: Row,
  allocated: Allocated | undefined,
  splits: TransactionDetailDto["splits"] | undefined,
  origin: string,
): TransactionDetailDto {
  const updated = Math.max(
    r.updatedAt.getTime(),
    allocated?.changedAt?.getTime() ?? 0,
  );
  return {
    id: r.id,
    accountId: r.accountId,
    bookingDate: r.bookingDate,
    amount: r.amount,
    currency: r.currency,
    counterpartyName: r.counterpartyName,
    description: r.description,
    note: r.note,
    categoryId: r.categoryId,
    splits: splits ?? [],
    billIds: allocated?.billIds ?? [],
    url: transactionUrl(origin, r.accountId, r.id),
    updatedAt: iso(new Date(updated)),
  };
}

/** Throws 403 when the grant sorts by account name without being allowed to read account names. */
export function assertSortAllowed(
  grant: Grant,
  query: TransactionsQuery,
): void {
  if (query.sort === "account" && !grant.scopes.includes("accounts:read")) {
    throw new ApiError(
      403,
      "Sorting by account needs the accounts:read permission.",
    );
  }
}

/**
 * Refuses what could only be answered from a hidden group: ordering by a hidden
 * column hands it over one comparison at a time. Free text is not refused but
 * narrowed (see `searchColumns`); only when no column is left it is.
 */
function assertNotOrderedByHidden(
  visibility: Visibility,
  query: TransactionsQuery,
): void {
  if (query.sort === "amount" && hides(visibility, "amounts")) {
    refuseHidden("amounts", "Sorting by amount");
  }
  if (query.sort === "counterparty" && hides(visibility, "counterparties")) {
    refuseHidden("counterparties", "Sorting by counterparty");
  }
}

/** The columns a free-text search may look at: the ones whose group is not hidden. Throws when there is none. */
function searchColumns(visibility: Visibility) {
  const columns = [
    ...(hides(visibility, "descriptions") ? [] : [transactions.description]),
    ...(hides(visibility, "counterparties")
      ? []
      : [transactions.counterpartyName]),
  ];
  if (columns.length === 0) {
    refuseSearch();
  }
  return columns;
}

const MAX_OFFSET = 1_000_000;

function sortOrderOf(query: TransactionsQuery): {
  sort: (typeof PAYMENT_SORTS)[number];
  order: SortOrder;
} {
  const sort = query.sort ?? "date";
  return { sort, order: query.order ?? defaultOrder(sort) };
}

/** The rows after a date cursor `[bookingDate, seq, id]` in the direction of the sort. */
function afterDateCursor(cursor: Key, order: SortOrder) {
  const [date, seq, id] = cursor as [string, number, string];
  const beyond = order === "asc" ? gt : lt;
  return or(
    beyond(transactions.bookingDate, date),
    and(eq(transactions.bookingDate, date), beyond(transactions.seq, seq)),
    and(
      eq(transactions.bookingDate, date),
      eq(transactions.seq, seq),
      beyond(transactions.id, id),
    ),
  );
}

/**
 * Newest booking date first (then insertion order, then id) unless `sort` and
 * `order` say otherwise. By date the cursor is a keyset; for the other sorts it
 * is an offset, so rows changing between two requests can shift a page.
 * `visibility` is the credential's restriction: only transactions inside it
 * exist as far as the credential is concerned.
 */
export async function listTransactionDetails(
  userId: string,
  visibility: Visibility,
  query: TransactionsQuery,
  origin: string,
): Promise<Page<TransactionDetailDto>> {
  assertNotOrderedByHidden(visibility, query);
  const searched = query.q ? searchColumns(visibility) : [];
  const limit = query.limit ?? DEFAULT_LIMIT;
  const { sort, order } = sortOrderOf(query);
  const byDate = sort === "date";
  const cursor = decodeCursor(query.cursor, byDate ? 3 : 1);
  if (cursor && !byDate) {
    if (
      typeof cursor[0] !== "number" ||
      !Number.isSafeInteger(cursor[0]) ||
      cursor[0] < 0 ||
      cursor[0] > MAX_OFFSET
    ) {
      throw new ApiError(400, "Invalid cursor.");
    }
  }
  if (
    cursor &&
    byDate &&
    (typeof cursor[0] !== "string" ||
      !/^\d{4}-\d{2}-\d{2}$/.test(cursor[0]) ||
      typeof cursor[1] !== "number" ||
      !Number.isSafeInteger(cursor[1]) ||
      cursor[1] < 0 ||
      typeof cursor[2] !== "string" ||
      cursor[2].length > 64)
  ) {
    throw new ApiError(400, "Invalid cursor.");
  }
  if (
    query.accountId !== undefined &&
    !accountAllowed(visibility, query.accountId)
  ) {
    return { items: [], nextCursor: null };
  }
  const db = getDB();
  const where = and(
    eq(transactions.userId, userId),
    transactionVisibility(visibility),
    query.uncategorized === true
      ? or(
          isNull(transactions.categoryId),
          visibility.categoryIds === null
            ? hasSplit(userId, isNull(transactionSplits.categoryId))
            : undefined,
        )
      : undefined,
    query.uncategorized === false
      ? or(
          isNotNull(transactions.categoryId),
          visibility.categoryIds === null
            ? hasSplit(userId, isNotNull(transactionSplits.categoryId))
            : undefined,
        )
      : undefined,
    query.unmatched === undefined
      ? undefined
      : (query.unmatched ? notExists : exists)(
          db
            .select({ id: billAllocations.id })
            .from(billAllocations)
            .where(
              and(
                eq(billAllocations.transactionId, transactions.id),
                eq(billAllocations.userId, userId),
              ),
            ),
        ),
    query.categoryId !== undefined
      ? or(
          eq(transactions.categoryId, query.categoryId),
          // Matching a part the credential may not see would give it away.
          categoryAllowed(visibility, query.categoryId)
            ? hasSplit(
                userId,
                eq(transactionSplits.categoryId, query.categoryId),
              )
            : undefined,
        )
      : undefined,
    query.accountId !== undefined
      ? eq(transactions.accountId, query.accountId)
      : undefined,
    query.from !== undefined
      ? gte(transactions.bookingDate, query.from)
      : undefined,
    query.to !== undefined
      ? lte(transactions.bookingDate, query.to)
      : undefined,
    query.updatedSince !== undefined
      ? or(
          gte(transactions.updatedAt, query.updatedSince),
          exists(
            getDB()
              .select({ id: billAllocations.id })
              .from(billAllocations)
              .where(
                and(
                  eq(billAllocations.transactionId, transactions.id),
                  eq(billAllocations.userId, userId),
                  gte(billAllocations.updatedAt, query.updatedSince),
                ),
              ),
          ),
        )
      : undefined,
    query.q
      ? or(...searched.map((column) => likeContains(column, query.q!)))
      : undefined,
    cursor && byDate ? afterDateCursor(cursor, order) : undefined,
  );
  const offset = cursor && !byDate ? (cursor[0] as number) : 0;
  const rows = await getDB()
    .select(columns)
    .from(transactions)
    .innerJoin(
      accounts,
      and(eq(accounts.id, transactions.accountId), eq(accounts.userId, userId)),
    )
    .where(where)
    .orderBy(...paymentOrderBy(sort, order))
    .limit(limit + 1)
    .offset(offset);
  const slice = rows.slice(0, limit);
  const bills = await allocatedBills(
    userId,
    slice.map((r) => r.id),
  );
  const splits = await visibleSplits(
    userId,
    visibility,
    slice.map((r) => r.id),
  );
  const last = slice[slice.length - 1];
  return {
    items: slice.map((r) =>
      toDetail(r, bills.get(r.id), splits.get(r.id), origin),
    ),
    nextCursor:
      rows.length > limit && last
        ? encodeCursor(
            byDate ? [last.bookingDate, last.seq, last.id] : [offset + limit],
          )
        : null,
  };
}

export async function getTransactionDetail(
  userId: string,
  visibility: Visibility,
  id: string,
  origin: string,
): Promise<TransactionDetailDto> {
  const row = await first(
    getDB()
      .select(columns)
      .from(transactions)
      .where(
        and(
          eq(transactions.userId, userId),
          eq(transactions.id, id),
          transactionVisibility(visibility),
        ),
      )
      .limit(1),
  );
  if (!row) throw notFoundError("Transaction");
  const bills = await allocatedBills(userId, [row.id]);
  const splits = await visibleSplits(userId, visibility, [row.id]);
  return toDetail(row, bills.get(row.id), splits.get(row.id), origin);
}

/** The REST shape: without the owner's note. */
function publicShape({
  note: _note,
  splits,
  ...dto
}: TransactionDetailDto): TransactionDto {
  return {
    ...dto,
    splits: splits.map(({ categoryId, amount }) => ({ categoryId, amount })),
  };
}

export async function listTransactionDtos(
  userId: string,
  visibility: Visibility,
  query: TransactionsQuery,
  origin: string,
): Promise<Page<TransactionDto>> {
  const page = await listTransactionDetails(userId, visibility, query, origin);
  return { items: page.items.map(publicShape), nextCursor: page.nextCursor };
}

export async function getTransactionDto(
  userId: string,
  visibility: Visibility,
  id: string,
  origin: string,
): Promise<TransactionDto> {
  return publicShape(
    await getTransactionDetail(userId, visibility, id, origin),
  );
}
