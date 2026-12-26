/**
 * Files attached to payments. A receipt points at a document; the file is
 * shared with whatever else holds the same content (see `bills/document-refs`).
 */
import { and, asc, count, eq, inArray } from "drizzle-orm";
import { MAX_RECEIPTS_PER_PAYMENT, type ReceiptView } from "$lib/receipt-types";
import { recordChange } from "$lib/server/audit/record";
import { deleteDocumentIfUnused } from "$lib/server/bills/bills";
import { DOCUMENT_SWEEP_AGE_MS } from "$lib/server/bills/document-refs";
import { readDocument, storeDocument } from "$lib/server/bills/documents";
import { HELD_DOCUMENT_TTL_MS } from "$lib/server/bills/held-documents";
import {
  documents,
  first,
  getDB,
  transaction,
  transactionDocuments,
  transactions,
  type DB,
} from "$lib/server/db";
import {
  changedMeanwhile,
  LedgerError,
  notFound,
} from "$lib/server/ledger/errors";
import { ledgerLock } from "$lib/server/ledger/lock";

export interface ReceiptFile {
  bytes: Uint8Array;
  fileName: string;
}

type Reader = Pick<DB, "select">;

const CHUNK = 400;

export const tooManyReceipts = () =>
  new LedgerError(
    "invalid",
    `A payment can have at most ${MAX_RECEIPTS_PER_PAYMENT} files.`,
    "file",
  );

async function paymentSource(tx: Reader, userId: string, id: string) {
  const row = await first(
    tx
      .select({ source: transactions.source })
      .from(transactions)
      .where(and(eq(transactions.userId, userId), eq(transactions.id, id)))
      .limit(1),
  );
  if (!row) throw notFound("Payment");
  return row.source;
}

/** A mirror is rebuilt from the payment it copies, so a file on it would get lost. */
async function assertAttachable(tx: Reader, userId: string, id: string) {
  if ((await paymentSource(tx, userId, id)) === "mirror") {
    throw new LedgerError(
      "conflict",
      "Kept added this payment from a transfer. Attach the receipt to the payment on the other account.",
    );
  }
}

/**
 * Keeps the document from being swept, for its next day at least: a sweep that
 * found it unused just before it was attached then finds it held.
 */
export async function holdDocumentInTx(
  tx: Pick<DB, "update">,
  userId: string,
  documentId: string,
  ms: number = DOCUMENT_SWEEP_AGE_MS,
): Promise<boolean> {
  const held = await tx
    .update(documents)
    .set({ heldUntil: new Date(Date.now() + ms) })
    .where(and(eq(documents.userId, userId), eq(documents.id, documentId)))
    .returning({ id: documents.id });
  return held.length > 0;
}

const columns = {
  id: transactionDocuments.id,
  transactionId: transactionDocuments.transactionId,
  documentId: transactionDocuments.documentId,
  fileName: documents.fileName,
  mimeType: documents.mimeType,
  size: documents.size,
  createdAt: transactionDocuments.createdAt,
};

const select = (tx: Reader, userId: string) =>
  tx
    .select(columns)
    .from(transactionDocuments)
    .innerJoin(
      documents,
      and(
        eq(documents.id, transactionDocuments.documentId),
        eq(documents.userId, userId),
      ),
    );

type Row = Awaited<ReturnType<typeof select>>[number];

const toView = (row: Row): ReceiptView => ({
  id: row.id,
  fileName: row.fileName,
  mimeType: row.mimeType,
  size: row.size,
  createdAt: row.createdAt.getTime(),
});

/** The receipt of one of the user's payments, or "not found". */
export async function getReceiptInTx(
  tx: Reader,
  userId: string,
  transactionId: string,
  receiptId: string,
): Promise<Row> {
  const row = await first(
    select(tx, userId)
      .where(
        and(
          eq(transactionDocuments.userId, userId),
          eq(transactionDocuments.transactionId, transactionId),
          eq(transactionDocuments.id, receiptId),
        ),
      )
      .limit(1),
  );
  if (!row) throw notFound("Receipt");
  return row;
}

export async function countReceiptsInTx(
  tx: Reader,
  userId: string,
  transactionId: string,
): Promise<number> {
  return (await first(
    tx
      .select({ n: count() })
      .from(transactionDocuments)
      .where(
        and(
          eq(transactionDocuments.userId, userId),
          eq(transactionDocuments.transactionId, transactionId),
        ),
      )
      .limit(1),
  ))!.n;
}

/** The receipts of the given payments, oldest first; payments without one are absent. */
export async function receiptsByPayment(
  userId: string,
  transactionIds: readonly string[],
): Promise<Record<string, ReceiptView[]>> {
  const result: Record<string, ReceiptView[]> = {};
  const ids = [...new Set(transactionIds)];
  for (let i = 0; i < ids.length; i += CHUNK) {
    const rows = await select(getDB(), userId)
      .where(
        and(
          eq(transactionDocuments.userId, userId),
          inArray(transactionDocuments.transactionId, ids.slice(i, i + CHUNK)),
        ),
      )
      .orderBy(asc(transactionDocuments.seq), asc(transactionDocuments.id));
    for (const row of rows) {
      (result[row.transactionId] ??= []).push(toView(row));
    }
  }
  return result;
}

export async function listReceipts(
  userId: string,
  transactionId: string,
): Promise<ReceiptView[]> {
  await paymentSource(getDB(), userId, transactionId);
  return (
    (await receiptsByPayment(userId, [transactionId]))[transactionId] ?? []
  );
}

/** How many receipts each of the given payments has; payments without one are absent. */
export async function receiptCounts(
  userId: string,
  transactionIds: readonly string[],
): Promise<Record<string, number>> {
  const result: Record<string, number> = {};
  for (let i = 0; i < transactionIds.length; i += CHUNK) {
    const rows = await getDB()
      .select({ id: transactionDocuments.transactionId, n: count() })
      .from(transactionDocuments)
      .where(
        and(
          eq(transactionDocuments.userId, userId),
          inArray(
            transactionDocuments.transactionId,
            transactionIds.slice(i, i + CHUNK),
          ),
        ),
      )
      .groupBy(transactionDocuments.transactionId);
    for (const row of rows) result[row.id] = row.n;
  }
  return result;
}

/**
 * Attaches a file to a payment. The same content attached to the same payment
 * again changes nothing and returns the receipt that is there.
 */
export async function addReceipt(
  userId: string,
  transactionId: string,
  file: ReceiptFile,
): Promise<ReceiptView> {
  await assertAttachable(getDB(), userId, transactionId);
  const document = await storeDocument(
    userId,
    file.bytes,
    file.fileName,
    "",
    "upload",
    "receipt",
  );
  try {
    return await transaction(
      async (tx) => {
        await assertAttachable(tx, userId, transactionId);
        if (!(await holdDocumentInTx(tx, userId, document.id))) {
          throw changedMeanwhile();
        }
        const attached = await first(
          select(tx, userId)
            .where(
              and(
                eq(transactionDocuments.userId, userId),
                eq(transactionDocuments.transactionId, transactionId),
                eq(transactionDocuments.documentId, document.id),
              ),
            )
            .limit(1),
        );
        if (attached) return toView(attached);
        if (
          (await countReceiptsInTx(tx, userId, transactionId)) >=
          MAX_RECEIPTS_PER_PAYMENT
        ) {
          throw tooManyReceipts();
        }
        const row = (await first(
          tx
            .insert(transactionDocuments)
            .values({ userId, transactionId, documentId: document.id })
            .returning({
              id: transactionDocuments.id,
              createdAt: transactionDocuments.createdAt,
            }),
        ))!;
        await recordChange({
          userId,
          action: "receipt.create",
          entityId: row.id,
          summary: document.fileName,
          after: {
            transactionId,
            documentId: document.id,
            fileName: document.fileName,
            createdAt: row.createdAt.getTime(),
          },
        });
        return toView({
          ...row,
          transactionId,
          documentId: document.id,
          fileName: document.fileName,
          mimeType: document.mimeType,
          size: document.size,
        });
      },
      { lock: ledgerLock(userId) },
    );
  } catch (err) {
    await deleteDocumentIfUnused(userId, document.id);
    throw err;
  }
}

/**
 * Detaches a file. The document is held, so that undoing this in the change log
 * gets it back; the sweep in `held-documents.ts` removes it later.
 */
export async function removeReceipt(
  userId: string,
  transactionId: string,
  receiptId: string,
): Promise<void> {
  await transaction(
    async (tx) => {
      const current = await getReceiptInTx(
        tx,
        userId,
        transactionId,
        receiptId,
      );
      await holdDocumentInTx(
        tx,
        userId,
        current.documentId,
        HELD_DOCUMENT_TTL_MS,
      );
      await tx
        .delete(transactionDocuments)
        .where(
          and(
            eq(transactionDocuments.userId, userId),
            eq(transactionDocuments.id, receiptId),
          ),
        );
      await recordChange({
        userId,
        action: "receipt.delete",
        entityId: receiptId,
        summary: current.fileName,
        before: {
          transactionId,
          documentId: current.documentId,
          fileName: current.fileName,
          createdAt: current.createdAt.getTime(),
        },
      });
    },
    { lock: ledgerLock(userId) },
  );
}

export async function readReceipt(
  userId: string,
  transactionId: string,
  receiptId: string,
) {
  const receipt = await getReceiptInTx(
    getDB(),
    userId,
    transactionId,
    receiptId,
  );
  const { bytes } = await readDocument(userId, receipt.documentId);
  return { receipt: toView(receipt), bytes };
}
