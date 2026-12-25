import { and, asc, eq, exists, inArray, type SQL } from "drizzle-orm";
import { minor, shareOf, type Minor } from "$lib/money";
import {
  categories,
  getDB,
  transactions,
  transactionSplits,
} from "$lib/server/db";

export interface SplitView {
  id: string;
  categoryId: string | null;
  categoryName: string | null;
  /** Same sign as the payment. */
  amount: Minor;
  note: string | null;
}

/** An amount of one payment under one category: a part, or (`splitId` null) the rest. */
export interface CategoryPart {
  categoryId: string | null;
  amount: Minor;
  splitId: string | null;
}

/**
 * The parts of the user's payments, by payment id and in the order they were
 * entered. `where` is a condition on `transactions`; without it, every part.
 */
export async function loadSplits(
  userId: string,
  where?: SQL,
): Promise<Map<string, SplitView[]>> {
  const rows = await getDB()
    .select({
      transactionId: transactionSplits.transactionId,
      id: transactionSplits.id,
      categoryId: transactionSplits.categoryId,
      categoryName: categories.name,
      amount: transactionSplits.amount,
      note: transactionSplits.note,
    })
    .from(transactionSplits)
    .innerJoin(
      transactions,
      and(
        eq(transactions.id, transactionSplits.transactionId),
        eq(transactions.userId, userId),
      ),
    )
    .leftJoin(
      categories,
      and(
        eq(categories.id, transactionSplits.categoryId),
        eq(categories.userId, userId),
      ),
    )
    .where(and(eq(transactionSplits.userId, userId), where))
    .orderBy(asc(transactionSplits.seq), asc(transactionSplits.id));
  const out = new Map<string, SplitView[]>();
  for (const { transactionId, ...split } of rows) {
    const list = out.get(transactionId);
    if (list) list.push(split);
    else out.set(transactionId, [split]);
  }
  return out;
}

/** `loadSplits` for a set of payments. */
export async function splitsOf(
  userId: string,
  transactionIds: readonly string[],
): Promise<Map<string, SplitView[]>> {
  const out = new Map<string, SplitView[]>();
  for (let i = 0; i < transactionIds.length; i += 500) {
    const chunk = transactionIds.slice(i, i + 500);
    for (const [id, list] of await loadSplits(
      userId,
      inArray(transactions.id, chunk),
    )) {
      out.set(id, list);
    }
  }
  return out;
}

/** Whether the payment of the surrounding query has a part matching `condition`. */
export function hasSplit(userId: string, condition: SQL): SQL {
  return exists(
    getDB()
      .select({ id: transactionSplits.id })
      .from(transactionSplits)
      .where(
        and(
          eq(transactionSplits.transactionId, transactions.id),
          eq(transactionSplits.userId, userId),
          condition,
        ),
      ),
  );
}

/**
 * A payment by category: the rest under its own category first, then the parts.
 * Everything that adds up amounts by category goes through this.
 */
export function categoryParts(
  payment: { amount: number; categoryId: string | null },
  splits: readonly Pick<SplitView, "id" | "categoryId" | "amount">[] = [],
): CategoryPart[] {
  const rest = splits.reduce((sum, s) => sum - s.amount, payment.amount);
  return [
    { categoryId: payment.categoryId, amount: minor(rest), splitId: null },
    ...splits.map((s) => ({
      categoryId: s.categoryId,
      amount: s.amount,
      splitId: s.id,
    })),
  ];
}

/**
 * The parts scaled to an ownership share. Each is rounded on its own; the last
 * takes the difference, so that they add up to the share of the whole payment.
 */
export function shareParts(
  parts: readonly CategoryPart[],
  total: Minor,
  shareBps: number,
): CategoryPart[] {
  let left: number = shareOf(total, shareBps);
  return parts.map((part, i) => {
    const amount =
      i === parts.length - 1 ? minor(left) : shareOf(part.amount, shareBps);
    left -= amount;
    return { ...part, amount };
  });
}
