import { and, eq, inArray, or, sql } from "drizzle-orm";
import { MAX_SPLIT_PARTS } from "$lib/ledger-types";
import { minor, type Minor } from "$lib/money";
import { recordChange } from "$lib/server/audit/record";
import { transactionSummary } from "$lib/server/audit/snapshots";
import {
  categories,
  first,
  transaction,
  transactions,
  transactionSplits,
  transfers,
  type DB,
} from "$lib/server/db";
import { loadTransferExclusion } from "$lib/server/transfers/exclusion";
import { LedgerError } from "./errors";
import { ledgerLock } from "./lock";
import { splitsOf } from "./splits";
import { getTransactionRowInTx, lockTransactionRowInTx } from "./transactions";

export interface SplitInput {
  categoryId: string;
  /** Without sign: the part gets the payment's. */
  amount: Minor;
  note: string | null;
}

/** What the change log keeps of a part. */
export interface SplitState {
  /** Stays the same when an undo writes the part again: undoing a deleted category finds it by this. */
  id: string;
  categoryId: string | null;
  amount: Minor;
  note: string | null;
}

/** Whether parts of these signed amounts still leave something of `amount` for its own category. */
export function partsFit(
  amount: number,
  parts: readonly { amount: number }[],
): boolean {
  if (parts.length === 0) return true;
  const sum = parts.reduce((s, p) => s + p.amount, 0);
  return (
    parts.every((p) => Math.sign(p.amount) === Math.sign(amount)) &&
    Math.abs(sum) < Math.abs(amount)
  );
}

export async function splitStatesInTx(
  userId: string,
  transactionId: string,
): Promise<SplitState[]> {
  const list = (await splitsOf(userId, [transactionId])).get(transactionId);
  return (list ?? []).map(({ id, categoryId, amount, note }) => ({
    id,
    categoryId,
    amount,
    note,
  }));
}

/**
 * Takes the write lock of categories a payment's parts are about to use, so that
 * on PostgreSQL deleting one waits and then sees the parts (its lock is another
 * one than the ledger's). Before the payment's own row lock: the delete locks in
 * this order too.
 */
export async function lockCategoryRowsInTx(
  tx: Pick<DB, "update">,
  userId: string,
  ids: readonly string[],
): Promise<void> {
  if (ids.length === 0) return;
  await tx
    .update(categories)
    .set({ updatedAt: sql`${categories.updatedAt}` })
    .where(
      and(eq(categories.userId, userId), inArray(categories.id, [...ids])),
    );
}

/** Writes `parts` as the payment's parts, in this order, in place of what it had. */
export async function writeSplitsInTx(
  tx: Pick<DB, "delete" | "insert" | "update">,
  userId: string,
  transactionId: string,
  parts: readonly SplitState[],
): Promise<void> {
  await tx
    .delete(transactionSplits)
    .where(
      and(
        eq(transactionSplits.userId, userId),
        eq(transactionSplits.transactionId, transactionId),
      ),
    );
  for (const part of parts) {
    await tx
      .insert(transactionSplits)
      .values({ userId, transactionId, ...part });
  }
  // The parts are part of the payment: a sync that asks what changed must see it.
  await tx
    .update(transactions)
    .set({ updatedAt: new Date() })
    .where(
      and(eq(transactions.userId, userId), eq(transactions.id, transactionId)),
    );
}

async function isTransfer(
  tx: DB,
  userId: string,
  row: Awaited<ReturnType<typeof getTransactionRowInTx>>,
): Promise<boolean> {
  if (row.source === "mirror") return true;
  const link = await first(
    tx
      .select({ id: transfers.id })
      .from(transfers)
      .where(
        and(
          eq(transfers.userId, userId),
          inArray(transfers.status, ["linked", "needs_amount"]),
          or(
            eq(transfers.outTransactionId, row.id),
            eq(transfers.inTransactionId, row.id),
          ),
        ),
      )
      .limit(1),
  );
  return (
    link !== undefined || (await loadTransferExclusion(userId)).isTransfer(row)
  );
}

/**
 * Replaces all parts of a payment; an empty list means it is no longer split.
 * The payment's own category keeps the rest.
 */
export async function setSplits(
  userId: string,
  transactionId: string,
  input: readonly SplitInput[],
): Promise<void> {
  await transaction(
    async (tx) => {
      await lockCategoryRowsInTx(
        tx,
        userId,
        input.map((p) => p.categoryId),
      );
      await lockTransactionRowInTx(tx, userId, transactionId);
      const row = await getTransactionRowInTx(tx, userId, transactionId);
      const sign = Math.sign(row.amount);
      const previous = await splitStatesInTx(userId, transactionId);
      const parts: SplitState[] = input.map((p) => ({
        id:
          previous.find((b) => b.categoryId === p.categoryId)?.id ??
          crypto.randomUUID(),
        categoryId: p.categoryId,
        amount: minor(sign * Math.abs(p.amount)),
        note: p.note,
      }));
      if (parts.length > 0) {
        if (await isTransfer(tx, userId, row)) {
          throw new LedgerError(
            "conflict",
            "A transfer between your own accounts cannot be split.",
          );
        }
        await assertParts(tx, userId, row, parts);
      }
      if (JSON.stringify(previous) === JSON.stringify(parts)) return;
      await writeSplitsInTx(tx, userId, transactionId, parts);
      const context = { ofAmount: row.amount, currency: row.currency };
      await recordChange({
        userId,
        action: "transaction.split",
        entityId: transactionId,
        summary: transactionSummary(row),
        before: { parts: previous, ...context },
        after: { parts, ...context },
      });
    },
    { lock: ledgerLock(userId) },
  );
}

async function assertParts(
  tx: DB,
  userId: string,
  row: { amount: Minor; categoryId: string | null },
  parts: readonly SplitState[],
): Promise<void> {
  if (parts.length > MAX_SPLIT_PARTS) {
    throw new LedgerError(
      "invalid",
      `A payment can have at most ${MAX_SPLIT_PARTS} parts.`,
      "form",
    );
  }
  if (parts.some((p) => p.amount === 0)) {
    throw new LedgerError(
      "invalid",
      "Enter an amount above zero.",
      "partAmount",
    );
  }
  if (!partsFit(row.amount, parts)) {
    throw new LedgerError(
      "invalid",
      "The parts must add up to less than the payment.",
      "partAmount",
    );
  }
  const used = new Set<string | null>([row.categoryId]);
  for (const part of parts) {
    if (used.has(part.categoryId)) {
      throw new LedgerError(
        "invalid",
        "Choose another category.",
        "partCategoryId",
      );
    }
    used.add(part.categoryId);
  }
  const ids = parts.flatMap((p) => p.categoryId ?? []);
  const own = await tx
    .select({ id: categories.id })
    .from(categories)
    .where(and(eq(categories.userId, userId), inArray(categories.id, ids)));
  if (own.length !== ids.length) {
    throw new LedgerError("invalid", "Choose a category.", "partCategoryId");
  }
}
