import { and, desc, eq, ne, or, sql } from "drizzle-orm";
import { minor, type Minor } from "$lib/money";
import {
  accounts,
  billAllocations,
  first,
  getDB,
  likeContains,
  transactions,
} from "$lib/server/db";
import { parseMoneyInput } from "$lib/server/ledger/schemas";
import {
  transactionVisibility,
  type Visibility,
} from "$lib/server/ledger/visibility";
import { hiddenOf, refuseSearch } from "$lib/server/redaction";
import { getBill } from "./bills";
import { transactionDisplayColumns, type TransactionDisplay } from "./display";
import { computeBillStatus, type Allocation } from "./matching";
import { toMatchBill } from "./bills";

export const CANDIDATE_PAGE_SIZE = 20;

export interface CandidateTransaction extends TransactionDisplay {
  /** Unallocated part of the transaction, with the transaction's own sign. */
  unallocated: Minor;
  /** Amount to pre-fill, signed in the bill's direction (negative = refund). */
  suggestedAmount: Minor;
}

export interface CandidatePage {
  items: CandidateTransaction[];
  total: number;
  page: number;
  pageSize: number;
  pageCount: number;
}

/**
 * Transactions that could be allocated to the bill: same currency, something
 * left unallocated, not already allocated to this bill, and the right direction
 * (outgoing for invoices, incoming for credit notes). Incoming payments for an
 * invoice (and outgoing for a credit note) are offered only while the bill is
 * overpaid, as refunds of the surplus. Searchable by counterparty, description, reference or amount.
 */
export async function candidateTransactions(
  userId: string,
  billId: string,
  opts: {
    q?: string;
    page?: number;
    pageSize?: number;
    /** A restricted credential only sees payments inside its accounts and categories. */
    visibility?: Visibility;
    /**
     * Search only what the MCP tool returns of a payment (counterparty,
     * description, amount), not its reference, which no tool shows.
     */
    returnedFieldsOnly?: boolean;
  } = {},
): Promise<CandidatePage> {
  const bill = await getBill(userId, billId);
  const db = getDB();
  const billAllocs: Allocation[] = await db
    .select({
      billId: billAllocations.billId,
      transactionId: billAllocations.transactionId,
      amount: billAllocations.amount,
    })
    .from(billAllocations)
    .where(
      and(
        eq(billAllocations.userId, userId),
        eq(billAllocations.billId, billId),
      ),
    );
  const { status, settled, remaining } = computeBillStatus(
    toMatchBill(bill),
    billAllocs,
  );

  const pageSize = Math.max(
    1,
    Math.floor(opts.pageSize ?? CANDIDATE_PAGE_SIZE),
  );
  const requested = Math.max(1, Math.floor(opts.page ?? 1));
  const q = opts.q?.trim().slice(0, 200) ?? "";
  const hidden = hiddenOf(opts.visibility);

  const primary =
    bill.kind === "invoice"
      ? sql`${transactions.amount} < 0`
      : sql`${transactions.amount} > 0`;
  const opposite =
    bill.kind === "invoice"
      ? sql`${transactions.amount} > 0`
      : sql`${transactions.amount} < 0`;
  const direction = status === "overpaid" ? or(primary, opposite) : primary;

  const used =
    sql<number>`coalesce((select sum(abs(${billAllocations.amount})) from ${billAllocations} where ${billAllocations.transactionId} = ${transactions.id}), 0)`.mapWith(
      Number,
    );
  const notOnBill = sql`not exists (select 1 from ${billAllocations} where ${billAllocations.transactionId} = ${transactions.id} and ${billAllocations.billId} = ${billId})`;

  let search;
  if (q !== "") {
    const amount = parseMoneyInput(q, bill.currency);
    if (
      hidden.includes("counterparties") &&
      hidden.includes("descriptions") &&
      hidden.includes("amounts") &&
      (opts.returnedFieldsOnly || hidden.includes("account_numbers"))
    ) {
      refuseSearch();
    }
    search = or(
      hidden.includes("counterparties")
        ? undefined
        : likeContains(transactions.counterpartyName, q),
      hidden.includes("descriptions")
        ? undefined
        : likeContains(transactions.description, q),
      opts.returnedFieldsOnly || hidden.includes("account_numbers")
        ? undefined
        : likeContains(transactions.reference, q),
      amount.ok && !hidden.includes("amounts")
        ? sql`abs(${transactions.amount}) = ${Math.abs(amount.value)}`
        : undefined,
    );
  }

  const where = and(
    eq(transactions.userId, userId),
    ne(transactions.source, "mirror"),
    sql`upper(${transactions.currency}) = ${bill.currency.toUpperCase()}`,
    direction,
    sql`${used} < abs(${transactions.amount})`,
    notOnBill,
    search,
    transactionVisibility(opts.visibility),
  );

  const total = (await first(
    db
      .select({ n: sql<number>`count(*)`.mapWith(Number) })
      .from(transactions)
      .where(where)
      .limit(1),
  ))!.n;
  const pageCount = Math.max(1, Math.ceil(total / pageSize));
  const page = Math.min(requested, pageCount);
  const rows = await db
    .select({ ...transactionDisplayColumns, used })
    .from(transactions)
    .innerJoin(accounts, eq(accounts.id, transactions.accountId))
    .where(where)
    .orderBy(desc(transactions.bookingDate), desc(transactions.id))
    .limit(pageSize)
    .offset((page - 1) * pageSize);

  const items = rows.map(({ used: usedAbs, ...tx }): CandidateTransaction => {
    const free = Math.abs(tx.amount) - usedAbs;
    const unallocated = minor(tx.amount < 0 ? -free : free);
    const sameDirection =
      bill.kind === "invoice" ? tx.amount < 0 : tx.amount > 0;
    const suggestedAmount = sameDirection
      ? minor(remaining === null ? free : Math.min(remaining, free))
      : minor(-Math.min(free, settled - (bill.amount ?? 0)));
    return {
      ...tx,
      unallocated,
      suggestedAmount:
        sameDirection && suggestedAmount === 0 ? minor(free) : suggestedAmount,
    };
  });
  return { items, total, page, pageSize, pageCount };
}
