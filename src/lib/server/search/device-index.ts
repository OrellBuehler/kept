import { and, count, eq, gte, isNotNull, max } from "drizzle-orm";
import { billViews } from "$lib/server/bills/status";
import { addMonths } from "$lib/server/dashboard/dates";
import { getDB, transactions } from "$lib/server/db";

export const SEARCH_PAYEE_MONTHS = 24;
export const SEARCH_PAYEE_LIMIT = 1000;
export const SEARCH_BILL_LIMIT = 500;

export interface SearchPayee {
  name: string;
  count: number;
  lastDate: string;
}

export interface SearchBill {
  id: string;
  creditorName: string | null;
  invoiceNumber: string | null;
  dueDate: string | null;
  settled: boolean;
}

export interface SearchIndex {
  payees: SearchPayee[];
  bills: SearchBill[];
}

const compare = (a: string, b: string) => (a < b ? -1 : a > b ? 1 : 0);

async function payees(userId: string, since: string): Promise<SearchPayee[]> {
  const rows = await getDB()
    .select({
      name: transactions.counterpartyName,
      count: count(),
      lastDate: max(transactions.bookingDate),
    })
    .from(transactions)
    .where(
      and(
        eq(transactions.userId, userId),
        isNotNull(transactions.counterpartyName),
        gte(transactions.bookingDate, since),
      ),
    )
    .groupBy(transactions.counterpartyName);

  // Merged here: SQLite's lower() folds ASCII only.
  const merged = new Map<string, SearchPayee>();
  const spellings = rows
    .map((r) => ({
      name: r.name!.trim(),
      count: r.count,
      lastDate: r.lastDate!,
    }))
    .filter((r) => r.name !== "")
    // The latest spelling names the payee.
    .sort((a, b) => compare(b.lastDate, a.lastDate) || compare(a.name, b.name));
  for (const row of spellings) {
    const key = row.name.toLowerCase();
    const found = merged.get(key);
    if (found) found.count += row.count;
    else merged.set(key, row);
  }
  return [...merged.entries()]
    .sort(([a, x], [b, y]) => compare(y.lastDate, x.lastDate) || compare(a, b))
    .slice(0, SEARCH_PAYEE_LIMIT)
    .map(([, payee]) => payee);
}

async function billEntries(
  userId: string,
  today: string,
): Promise<SearchBill[]> {
  return (await billViews(userId, { today }))
    .filter((b) => b.status !== "cancelled")
    .slice(0, SEARCH_BILL_LIMIT)
    .map((b) => ({
      id: b.id,
      creditorName: b.creditorName,
      invoiceNumber: b.invoiceNumber,
      dueDate: b.dueDate,
      settled: b.status !== "open" && b.status !== "partially_paid",
    }));
}

/**
 * The names a phone puts into its own search index. Names, numbers and dates
 * only: no amounts, IBANs, references or descriptions.
 */
export async function searchIndex(
  userId: string,
  { today }: { today: string },
): Promise<SearchIndex> {
  const [payeeList, billList] = await Promise.all([
    payees(userId, addMonths(today, -SEARCH_PAYEE_MONTHS)),
    billEntries(userId, today),
  ]);
  return { payees: payeeList, bills: billList };
}
