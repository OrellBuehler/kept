import {
  and,
  asc,
  desc,
  eq,
  ne,
  or,
  sql,
  type SQL,
  type SQLWrapper,
} from "drizzle-orm";
import { normalizeIban } from "$lib/iban";
import { minor, type Minor } from "$lib/money";
import { normalizeReference } from "$lib/references";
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

/** Shorter names only match a whole name, not a part of one. */
const MIN_PARTIAL_NAME = 4;

export interface CandidateTransaction extends TransactionDisplay {
  /** Unallocated part of the transaction, with the transaction's own sign. */
  unallocated: Minor;
  /** Amount to pre-fill, signed in the bill's direction (negative = refund). */
  suggestedAmount: Minor;
  /** What is left of the payment equals what remains to pay on the bill. */
  sameAmount: boolean;
  /** The reference, the IBAN or the name is the bill's creditor's. */
  sameCreditor: boolean;
}

export interface CandidatePage {
  items: CandidateTransaction[];
  total: number;
  page: number;
  pageSize: number;
  pageCount: number;
}

/** Whitespace and case removed, as `normalizeReference` and `normalizeIban` do. */
function compact(column: SQLWrapper): SQL {
  let out = sql`${column}`;
  for (const space of [" ", "\t", "\n", "\r", "\u00a0"]) {
    out = sql`replace(${out}, ${space}, '')`;
  }
  return sql`upper(${out})`;
}

function nameMatches(creditorName: string): SQL {
  // SQLite only folds the case of ASCII letters, so a name in capitals ("MÜLLER") is tried as such.
  const spellings = new Set([
    creditorName,
    creditorName.toLowerCase(),
    creditorName.toUpperCase(),
  ]);
  return or(...[...spellings].map(spellingMatches))!;
}

function spellingMatches(creditorName: string): SQL {
  const name = sql`lower(trim(${transactions.counterpartyName}))`;
  const creditor = sql`lower(${creditorName})`;
  const whole = sql`${name} = ${creditor}`;
  const inCreditor = sql`(length(${name}) >= ${sql.raw(String(MIN_PARTIAL_NAME))} and replace(${creditor}, ${name}, '') <> ${creditor})`;
  return or(
    whole,
    inCreditor,
    creditorName.length >= MIN_PARTIAL_NAME
      ? likeContains(transactions.counterpartyName, creditorName)
      : undefined,
  )!;
}

/**
 * Transactions that could be allocated to the bill: same currency, something
 * left unallocated, not already allocated to this bill, and the right direction
 * (outgoing for invoices, incoming for credit notes). Incoming payments for an
 * invoice (and outgoing for a credit note) are offered only while the bill is
 * overpaid, as refunds of the surplus. Searchable by counterparty, description, reference or amount.
 *
 * The likely payments come first: the bill's reference, then the same amount
 * and creditor, the same amount, the same creditor, the rest; newest first
 * within each. A field hidden from the credential neither ranks nor flags.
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

  const billReference =
    bill.reference !== null &&
    (bill.referenceType === "QRR" || bill.referenceType === "SCOR")
      ? normalizeReference(bill.reference)
      : "";
  const billIban = normalizeIban(bill.creditorIban ?? "");
  const creditorName = bill.creditorName?.trim() ?? "";
  const reference =
    billReference !== "" && !hidden.includes("account_numbers")
      ? sql`${compact(transactions.reference)} = ${billReference}`
      : undefined;
  const amountMatch =
    remaining !== null && !hidden.includes("amounts")
      ? sql`abs(${transactions.amount}) - ${used} = ${remaining}`
      : undefined;
  // An IBAN says who was paid as much as a name does.
  const creditor = hidden.includes("counterparties")
    ? undefined
    : or(
        billIban !== "" && !hidden.includes("account_numbers")
          ? sql`${compact(transactions.counterpartyIban)} = ${billIban}`
          : undefined,
        creditorName !== "" ? nameMatches(creditorName) : undefined,
      );
  const sameCreditor = hidden.includes("counterparties")
    ? undefined
    : or(reference, creditor);
  const flag = (condition: SQL | undefined) =>
    (condition
      ? sql<number>`case when ${condition} then 1 else 0 end`
      : sql<number>`0`
    ).mapWith(Number);
  const tiers = [
    reference,
    amountMatch && creditor ? and(amountMatch, creditor) : undefined,
    amountMatch,
    creditor,
  ].flatMap((condition, tier) =>
    condition ? [sql`when ${condition} then ${sql.raw(String(tier))}`] : [],
  );
  const rank =
    tiers.length > 0
      ? [asc(sql`case ${sql.join(tiers, sql` `)} else 4 end`)]
      : [];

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
    .select({
      ...transactionDisplayColumns,
      used,
      sameAmount: flag(amountMatch),
      sameCreditor: flag(sameCreditor),
    })
    .from(transactions)
    .innerJoin(accounts, eq(accounts.id, transactions.accountId))
    .where(where)
    .orderBy(...rank, desc(transactions.bookingDate), desc(transactions.id))
    .limit(pageSize)
    .offset((page - 1) * pageSize);

  const items = rows.map((row): CandidateTransaction => {
    const { used: usedAbs, sameAmount, sameCreditor, ...tx } = row;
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
      sameAmount: sameAmount === 1,
      sameCreditor: sameCreditor === 1,
    };
  });
  return { items, total, page, pageSize, pageCount };
}
