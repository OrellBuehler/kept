import { and, eq } from "drizzle-orm";
import { MAX_RECEIPTS_PER_PAYMENT } from "$lib/receipt-types";
import { first, transactionDocuments, transactions } from "$lib/server/db";
import { ledgerLock } from "$lib/server/ledger/lock";
import {
  countReceiptsInTx,
  holdDocumentInTx,
} from "$lib/server/receipts/receipts";
import {
  conflict,
  snapshotOf,
  type Inverse,
  type RevertContext,
  type RevertHandler,
} from "./handler";
import { opOf, type Snapshot } from "./types";

interface Saved extends Snapshot {
  transactionId: string;
  documentId: string;
  fileName: string;
  createdAt: number;
}

const own = (userId: string, id: string) =>
  and(eq(transactionDocuments.userId, userId), eq(transactionDocuments.id, id));

async function revertAdd({
  tx,
  userId,
  entry,
}: RevertContext): Promise<Inverse> {
  const saved = snapshotOf(entry.after, "state") as Saved;
  const removed = await tx
    .delete(transactionDocuments)
    .where(own(userId, entry.entityId))
    .returning({ documentId: transactionDocuments.documentId });
  if (removed.length === 0) throw conflict("The receipt no longer exists.");
  await holdDocumentInTx(tx, userId, removed[0]!.documentId);
  return {
    action: "receipt.delete",
    entityId: entry.entityId,
    summary: saved.fileName,
    before: saved,
  };
}

async function revertRemove({
  tx,
  userId,
  entry,
}: RevertContext): Promise<Inverse> {
  const saved = snapshotOf(entry.before, "state") as Saved;
  const payment = await first(
    tx
      .select({ id: transactions.id })
      .from(transactions)
      .where(
        and(
          eq(transactions.userId, userId),
          eq(transactions.id, saved.transactionId),
        ),
      )
      .limit(1),
  );
  if (!payment) throw conflict("The payment no longer exists.");
  if (!(await holdDocumentInTx(tx, userId, saved.documentId))) {
    throw conflict(
      "The file has been deleted for good, so this cannot be undone.",
    );
  }
  const attached = await first(
    tx
      .select({ id: transactionDocuments.id })
      .from(transactionDocuments)
      .where(
        and(
          eq(transactionDocuments.userId, userId),
          eq(transactionDocuments.transactionId, saved.transactionId),
          eq(transactionDocuments.documentId, saved.documentId),
        ),
      )
      .limit(1),
  );
  if (attached) throw conflict("This file is attached again already.");
  if (
    (await countReceiptsInTx(tx, userId, saved.transactionId)) >=
    MAX_RECEIPTS_PER_PAYMENT
  ) {
    throw conflict(
      `A payment can have at most ${MAX_RECEIPTS_PER_PAYMENT} files.`,
    );
  }
  await tx.insert(transactionDocuments).values({
    id: entry.entityId,
    userId,
    transactionId: saved.transactionId,
    documentId: saved.documentId,
    createdAt: new Date(saved.createdAt),
  });
  return {
    action: "receipt.create",
    entityId: entry.entityId,
    summary: saved.fileName,
    after: saved,
  };
}

export const receiptHandler: RevertHandler = {
  lock: (userId) => ledgerLock(userId),
  blocker: () => null,
  async revert(ctx) {
    return opOf(ctx.entry.action) === "create"
      ? await revertAdd(ctx)
      : await revertRemove(ctx);
  },
};
