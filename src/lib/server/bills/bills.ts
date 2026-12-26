import { and, asc, count, desc, eq, isNull, lt } from "drizzle-orm";
import { z } from "zod";
import type { BillKind, BillReferenceType } from "$lib/bill-types";
import type { Minor } from "$lib/money";
import {
  accounts,
  billAllocations,
  bills,
  documents,
  first,
  getDB,
  isUniqueViolation,
  matchDismissals,
  paymentFileItems,
  type DB,
  afterCommit,
  transaction,
} from "$lib/server/db";
import { recordChange, recordUpdate } from "$lib/server/audit/record";
import {
  allocationSnapshot,
  billFields,
  billSnapshot,
  dismissalSnapshot,
} from "$lib/server/audit/snapshots";
import { emitBillChanged } from "$lib/server/events";
import { LedgerError, notFound } from "$lib/server/ledger/errors";
import { DOCUMENT_SWEEP_AGE_MS, documentUnreferenced } from "./document-refs";
import { deleteDocumentWhere, PDF_MIME } from "./documents";
import { HELD_DOCUMENT_TTL_MS, holdsDocumentOnDelete } from "./held-documents";
import type { MatchBill } from "./matching";
import {
  CREDITOR_ADDRESS_FIELDS,
  NOTES_MAX_LENGTH,
  type BillInput,
  type CreditorAddress,
} from "./schemas";

export interface BillExtractionMeta {
  source: "qr" | "text" | "none";
  warnings: string[];
}

export interface BillView {
  id: string;
  kind: BillKind;
  creditorName: string | null;
  creditorIban: string | null;
  creditorStreet: string | null;
  creditorHouseNumber: string | null;
  creditorPostalCode: string | null;
  creditorTown: string | null;
  creditorCountry: string | null;
  amount: Minor | null;
  currency: string;
  issueDate: string | null;
  dueDate: string | null;
  reference: string | null;
  referenceType: BillReferenceType | null;
  message: string | null;
  invoiceNumber: string | null;
  cancelled: boolean;
  documentId: string | null;
  expectedAccountId: string | null;
  notes: string | null;
  taxYear: number | null;
  externalSource: string | null;
  externalRef: string | null;
  externalUrl: string | null;
  extraction: BillExtractionMeta | null;
  createdAt: number;
  updatedAt: number;
}

export interface BillExternal {
  externalSource: string;
  externalRef: string;
  externalUrl?: string | null;
}

const extractionSchema = z.object({
  source: z.enum(["qr", "text", "none"]),
  warnings: z.array(z.string()),
});

type Row = typeof bills.$inferSelect;

function parseExtraction(raw: string | null): BillExtractionMeta | null {
  if (raw === null) return null;
  let json: unknown;
  try {
    json = JSON.parse(raw);
  } catch {
    console.warn("bill extraction metadata is not valid JSON");
    return null;
  }
  const parsed = extractionSchema.safeParse(json);
  return parsed.success ? parsed.data : null;
}

function toView(row: Row): BillView {
  return {
    id: row.id,
    kind: row.kind,
    creditorName: row.creditorName,
    creditorIban: row.creditorIban,
    creditorStreet: row.creditorStreet,
    creditorHouseNumber: row.creditorHouseNumber,
    creditorPostalCode: row.creditorPostalCode,
    creditorTown: row.creditorTown,
    creditorCountry: row.creditorCountry,
    amount: row.amount,
    currency: row.currency,
    issueDate: row.issueDate,
    dueDate: row.dueDate,
    reference: row.reference,
    referenceType: row.referenceType,
    message: row.message,
    invoiceNumber: row.invoiceNumber,
    cancelled: row.cancelled,
    documentId: row.documentId,
    expectedAccountId: row.expectedAccountId,
    notes: row.notes,
    taxYear: row.taxYear,
    externalSource: row.externalSource,
    externalRef: row.externalRef,
    externalUrl: row.externalUrl,
    extraction: parseExtraction(row.extraction),
    createdAt: row.createdAt.getTime(),
    updatedAt: row.updatedAt.getTime(),
  };
}

export function toMatchBill(bill: BillView): MatchBill {
  return {
    id: bill.id,
    kind: bill.kind,
    currency: bill.currency,
    amount: bill.amount,
    issueDate: bill.issueDate,
    dueDate: bill.dueDate,
    reference: bill.reference,
    referenceType: bill.referenceType,
    creditorIban: bill.creditorIban,
    creditorName: bill.creditorName,
    cancelled: bill.cancelled,
  };
}

/**
 * The one lock every transaction takes that changes what an allocation check
 * reads (a bill's amount, kind, currency or cancellation, or the allocations
 * themselves). One key per user; never take a different lock in the same
 * transaction.
 */
export const billsLock = (userId: string) => ({
  lock: `bills:${userId}`,
});

/** The label of a bill in the change log: who it is from, never an amount. */
export function billSummary(
  bill: Pick<BillView, "creditorName" | "invoiceNumber">,
): string | null {
  return bill.creditorName ?? bill.invoiceNumber ?? null;
}

function ownedBillQuery(tx: Pick<DB, "select">, userId: string, id: string) {
  return tx
    .select()
    .from(bills)
    .where(and(eq(bills.userId, userId), eq(bills.id, id)));
}

export async function getBill(userId: string, id: string): Promise<BillView> {
  const row = await first(ownedBillQuery(getDB(), userId, id).limit(1));
  if (!row) throw notFound("Bill");
  return toView(row);
}

/** `getBill` on a transaction you already hold. */
export async function getBillInTx(
  tx: Pick<DB, "select">,
  userId: string,
  id: string,
): Promise<BillView> {
  const row = await first(ownedBillQuery(tx, userId, id).limit(1));
  if (!row) throw notFound("Bill");
  return toView(row);
}

/** All of the user's bills, newest first. */
export async function listBills(userId: string): Promise<BillView[]> {
  const rows = await getDB()
    .select()
    .from(bills)
    .where(eq(bills.userId, userId))
    .orderBy(desc(bills.createdAt), asc(bills.id));
  return rows.map(toView);
}

/** `listBills` on a transaction you already hold. */
export async function listBillsInTx(
  tx: Pick<DB, "select">,
  userId: string,
): Promise<BillView[]> {
  return (
    await tx
      .select()
      .from(bills)
      .where(eq(bills.userId, userId))
      .orderBy(desc(bills.createdAt), asc(bills.id))
  ).map(toView);
}

async function assertOwnedAccountInTx(
  tx: Pick<DB, "select">,
  userId: string,
  accountId: string | null,
) {
  if (accountId === null) return;
  const found = await first(
    tx
      .select({ id: accounts.id })
      .from(accounts)
      .where(and(eq(accounts.userId, userId), eq(accounts.id, accountId)))
      .limit(1),
  );
  if (!found) {
    throw new LedgerError(
      "invalid",
      "Choose one of your accounts.",
      "expectedAccountId",
    );
  }
}

async function assertOwnedDocumentInTx(
  tx: Pick<DB, "select">,
  userId: string,
  documentId: string | null,
) {
  if (documentId === null) return;
  const found = await first(
    tx
      .select({ source: documents.source, mimeType: documents.mimeType })
      .from(documents)
      .where(and(eq(documents.userId, userId), eq(documents.id, documentId)))
      .limit(1),
  );
  if (!found) throw notFound("Document");
  // A receipt photo is a document too, but a bill's file is a PDF.
  if (found.source === "upload" && found.mimeType !== PDF_MIME) {
    throw new LedgerError("invalid", "The file is not a PDF.", "file");
  }
}

/**
 * Ownership checks and the insert share one transaction. A duplicate external
 * reference is caught by the unique (user, source, ref) index rather than by a
 * read beforehand, so two concurrent imports cannot both pass.
 */
export async function createBill(
  userId: string,
  input: BillInput,
  options: {
    documentId?: string | null;
    extraction?: BillExtractionMeta | null;
    external?: BillExternal;
  } = {},
): Promise<BillView> {
  const ext = options.external;
  let view: BillView;
  try {
    view = await transaction(async (tx) => {
      await assertOwnedAccountInTx(tx, userId, input.expectedAccountId);
      await assertOwnedDocumentInTx(tx, userId, options.documentId ?? null);
      const row = (await first(
        tx
          .insert(bills)
          .values({
            ...input,
            userId,
            documentId: options.documentId ?? null,
            externalSource: ext?.externalSource ?? null,
            externalRef: ext?.externalRef ?? null,
            externalUrl: ext?.externalUrl ?? null,
            extraction: options.extraction
              ? JSON.stringify(options.extraction)
              : null,
          })
          .returning(),
      ))!;
      const created = toView(row);
      await recordChange({
        userId,
        action: "bill.create",
        entityId: created.id,
        summary: billSummary(created),
        after: billSnapshot(created),
      });
      return created;
    });
  } catch (err) {
    if (ext && isUniqueViolation(err)) {
      throw new LedgerError("conflict", "This bill was already imported.");
    }
    throw err;
  }
  afterCommit(() => emitBillChanged(userId, view.id));
  return view;
}

async function allocationCountInTx(
  tx: Pick<DB, "select">,
  userId: string,
  billId: string,
): Promise<number> {
  return (await first(
    tx
      .select({ n: count() })
      .from(billAllocations)
      .where(
        and(
          eq(billAllocations.userId, userId),
          eq(billAllocations.billId, billId),
        ),
      )
      .limit(1),
  ))!.n;
}

/**
 * The stored address for the fields an update leaves out. It belongs to the
 * old creditor when the IBAN changes, so then they are cleared instead.
 */
function keptAddress(current: BillView, input: BillInput): CreditorAddress {
  const otherCreditor =
    current.creditorIban !== null &&
    input.creditorIban !== current.creditorIban;
  return Object.fromEntries(
    CREDITOR_ADDRESS_FIELDS.map((field) => [
      field,
      input[field] !== undefined
        ? input[field]
        : otherCreditor
          ? null
          : current[field],
    ]),
  ) as unknown as CreditorAddress;
}

/**
 * Sets the creditor's address and nothing else. `unless` is checked against the
 * bill as it is inside the transaction.
 */
export async function setCreditorAddress(
  userId: string,
  id: string,
  address: CreditorAddress,
  unless: (current: BillView) => boolean = () => false,
): Promise<boolean> {
  return await transaction(async (tx) => {
    const current = await getBillInTx(tx, userId, id);
    if (unless(current)) return false;
    const row = await first(
      tx
        .update(bills)
        .set(address)
        .where(and(eq(bills.userId, userId), eq(bills.id, id)))
        .returning(),
    );
    if (!row) throw notFound("Bill");
    const updated = toView(row);
    await recordUpdate(
      {
        userId,
        action: "bill.update",
        entityId: id,
        summary: billSummary(updated),
      },
      billFields(current),
      billFields(updated),
    );
    return true;
  }, billsLock(userId));
}

/**
 * Updates the editable fields. Kind and currency are fixed once payments are
 * allocated, because allocations are signed and checked in the bill's direction.
 * The allocation check and the update share one transaction.
 */
export async function updateBill(
  userId: string,
  id: string,
  input: BillInput,
): Promise<BillView> {
  const view = await transaction(async (tx) => {
    const current = await getBillInTx(tx, userId, id);
    await assertOwnedAccountInTx(tx, userId, input.expectedAccountId);
    if (
      (input.kind !== current.kind || input.currency !== current.currency) &&
      (await allocationCountInTx(tx, userId, id)) > 0
    ) {
      throw new LedgerError(
        "conflict",
        "Remove the linked payments before changing the type or currency.",
        input.kind !== current.kind ? "kind" : "currency",
      );
    }
    const row = await first(
      tx
        .update(bills)
        .set({ ...input, ...keptAddress(current, input) })
        .where(and(eq(bills.userId, userId), eq(bills.id, id)))
        .returning(),
    );
    if (!row) throw notFound("Bill");
    const updated = toView(row);
    await recordUpdate(
      {
        userId,
        action: "bill.update",
        entityId: id,
        summary: billSummary(updated),
      },
      billFields(current),
      billFields(updated),
    );
    return updated;
  }, billsLock(userId));
  afterCommit(() => emitBillChanged(userId, id));
  return view;
}

/**
 * Deletes an uploaded document that nothing references any more. The reference
 * check is part of the delete statement, so a bill attached in the meantime
 * keeps its document. A held document stays for the sweep in `held-documents.ts`:
 * undoing the delete of another bill that shared it still needs it.
 */
export async function deleteDocumentIfUnused(
  userId: string,
  documentId: string | null,
): Promise<boolean> {
  if (documentId === null) return false;
  return deleteDocumentWhere(
    userId,
    documentId,
    and(
      eq(documents.source, "upload"),
      isNull(documents.heldUntil),
      documentUnreferenced(),
    ),
  );
}

/**
 * Deletes the bill, its allocations (cascade) and its uploaded document when
 * nothing else uses it. When the delete is made through the API or MCP the
 * document is kept (held) for `HELD_DOCUMENT_TTL_MS` instead, so that undoing
 * the delete restores it too; the sweep in `held-documents.ts` removes it later.
 */
export async function deleteBill(userId: string, id: string): Promise<void> {
  const held = holdsDocumentOnDelete();
  // Allocation checks read the bill and cascade away with it: the delete takes
  // the same lock as them, so an allocation cannot be mid-insert against it.
  const documentId = await transaction(async (tx) => {
    const current = await getBillInTx(tx, userId, id);
    // What the cascade takes along, so the change log can bring it back.
    const allocations = await tx
      .select({
        id: billAllocations.id,
        transactionId: billAllocations.transactionId,
        amount: billAllocations.amount,
        origin: billAllocations.origin,
        createdAt: billAllocations.createdAt,
      })
      .from(billAllocations)
      .where(
        and(eq(billAllocations.userId, userId), eq(billAllocations.billId, id)),
      )
      .orderBy(asc(billAllocations.createdAt), asc(billAllocations.id));
    const dismissals = await tx
      .select({
        id: matchDismissals.id,
        transactionId: matchDismissals.transactionId,
      })
      .from(matchDismissals)
      .where(
        and(eq(matchDismissals.userId, userId), eq(matchDismissals.billId, id)),
      )
      .orderBy(asc(matchDismissals.createdAt), asc(matchDismissals.id));
    // Without these a restored bill would look as if it had never been in a file.
    const fileItems = await tx
      .select({
        id: paymentFileItems.id,
        paymentFileId: paymentFileItems.paymentFileId,
        billId: paymentFileItems.billId,
        amount: paymentFileItems.amount,
        currency: paymentFileItems.currency,
        executionDate: paymentFileItems.executionDate,
        endToEndId: paymentFileItems.endToEndId,
      })
      .from(paymentFileItems)
      .where(
        and(
          eq(paymentFileItems.userId, userId),
          eq(paymentFileItems.billId, id),
        ),
      )
      .orderBy(asc(paymentFileItems.id));
    const [deleted] = await tx
      .delete(bills)
      .where(and(eq(bills.userId, userId), eq(bills.id, id)))
      .returning({ documentId: bills.documentId });
    if (!deleted) throw notFound("Bill");
    // A connection's delete must stay undoable: the document is held, not removed.
    if (held && deleted.documentId !== null) {
      await tx
        .update(documents)
        .set({ heldUntil: new Date(Date.now() + HELD_DOCUMENT_TTL_MS) })
        .where(
          and(
            eq(documents.userId, userId),
            eq(documents.id, deleted.documentId),
          ),
        );
    }
    await recordChange({
      userId,
      action: "bill.delete",
      entityId: id,
      summary: billSummary(current),
      before: {
        ...billSnapshot(current),
        allocations: allocations.map((a) => ({
          id: a.id,
          ...allocationSnapshot({
            billId: id,
            transactionId: a.transactionId,
            amount: a.amount,
            origin: a.origin,
            createdAt: a.createdAt.getTime(),
          }),
        })),
        dismissals: dismissals.map((d) => ({
          id: d.id,
          ...dismissalSnapshot({ billId: id, transactionId: d.transactionId }),
        })),
        ...(fileItems.length > 0 ? { fileItems } : {}),
      },
    });
    return deleted.documentId;
  }, billsLock(userId));
  if (!held) await deleteDocumentIfUnused(userId, documentId);
}

/**
 * Deletes the bill unless a payment is allocated to it; true when it was deleted.
 * The check and the delete share one transaction under the bills lock, so an
 * allocation made in between cannot be cascaded away.
 */
export async function deleteBillIfUnallocated(
  userId: string,
  id: string,
): Promise<boolean> {
  return transaction(async (tx) => {
    if ((await allocationCountInTx(tx, userId, id)) > 0) return false;
    await deleteBill(userId, id);
    return true;
  }, billsLock(userId));
}

/**
 * Puts `note` in front of the bill's own notes, once: nothing changes when the
 * notes already contain it, or when the note would not fit within the notes
 * limit (the user's text is never cut). The change is not announced (a note is
 * not pushed anywhere).
 */
export async function prependBillNote(
  userId: string,
  id: string,
  note: string,
): Promise<"added" | "present" | "too_long"> {
  return transaction(async (tx) => {
    const current = await getBillInTx(tx, userId, id);
    if (current.notes?.includes(note)) return "present";
    const notes = current.notes ? `${note}\n\n${current.notes}` : note;
    if (notes.length > NOTES_MAX_LENGTH) return "too_long";
    const row = await first(
      tx
        .update(bills)
        .set({ notes })
        .where(and(eq(bills.userId, userId), eq(bills.id, id)))
        .returning(),
    );
    if (!row) throw notFound("Bill");
    const updated = toView(row);
    await recordUpdate(
      {
        userId,
        action: "bill.update",
        entityId: id,
        summary: billSummary(updated),
      },
      billFields(current),
      billFields(updated),
    );
    return "added";
  }, billsLock(userId));
}

export async function setBillCancelled(
  userId: string,
  id: string,
  cancelled: boolean,
): Promise<BillView> {
  // Cancelling decides whether an allocation may be added, so it takes the
  // same lock as the allocation check.
  const row = await transaction(async (tx) => {
    const current = await getBillInTx(tx, userId, id);
    const [updated] = await tx
      .update(bills)
      .set({ cancelled })
      .where(and(eq(bills.userId, userId), eq(bills.id, id)))
      .returning();
    if (!updated) throw notFound("Bill");
    if (current.cancelled !== cancelled) {
      await recordChange({
        userId,
        action: cancelled ? "bill.cancel" : "bill.uncancel",
        entityId: id,
        summary: billSummary(current),
        before: { cancelled: current.cancelled },
        after: { cancelled },
      });
    }
    afterCommit(() => emitBillChanged(userId, id));
    return updated;
  }, billsLock(userId));
  return toView(row);
}

export const cancelBill = (userId: string, id: string) =>
  setBillCancelled(userId, id, true);
export const uncancelBill = (userId: string, id: string) =>
  setBillCancelled(userId, id, false);

/** Attaches a stored document; an uploaded document replaced by this one is removed if unused. */
export async function attachDocument(
  userId: string,
  billId: string,
  documentId: string,
): Promise<BillView> {
  const { view, previous } = await transaction(async (tx) => {
    const current = await getBillInTx(tx, userId, billId);
    await assertOwnedDocumentInTx(tx, userId, documentId);
    // The stored warnings are about the file they were read from.
    const extraction =
      current.documentId === documentId ? current.extraction : null;
    const row = await first(
      tx
        .update(bills)
        .set({
          documentId,
          ...(extraction === null ? { extraction: null } : {}),
        })
        .where(and(eq(bills.userId, userId), eq(bills.id, billId)))
        .returning(),
    );
    if (!row) throw notFound("Bill");
    const view = toView(row);
    await recordUpdate(
      {
        userId,
        action: "bill.update",
        entityId: billId,
        summary: billSummary(view),
      },
      { documentId: current.documentId, extraction: current.extraction },
      { documentId: view.documentId, extraction: view.extraction },
    );
    return { view, previous: current.documentId };
  });
  if (previous !== null && previous !== documentId) {
    await deleteDocumentIfUnused(userId, previous);
  }
  return view;
}

export async function setBillExtraction(
  userId: string,
  billId: string,
  extraction: BillExtractionMeta,
): Promise<void> {
  const updated = await getDB()
    .update(bills)
    .set({ extraction: JSON.stringify(extraction) })
    .where(and(eq(bills.userId, userId), eq(bills.id, billId)))
    .returning({ id: bills.id });
  if (updated.length === 0) throw notFound("Bill");
}

export { DOCUMENT_SWEEP_AGE_MS };

/**
 * Removes the user's uploaded documents that nothing references and that are
 * older than a day (abandoned uploads). Returns how many were removed.
 */
export async function sweepUnreferencedDocuments(
  userId: string,
  now: number = Date.now(),
): Promise<number> {
  const cutoff = new Date(now - DOCUMENT_SWEEP_AGE_MS);
  const stale = await getDB()
    .select({ id: documents.id })
    .from(documents)
    .where(
      and(
        eq(documents.userId, userId),
        eq(documents.source, "upload"),
        lt(documents.createdAt, cutoff),
        // A document held for undoing a bill delete is not an abandoned upload.
        isNull(documents.heldUntil),
        documentUnreferenced(),
      ),
    );
  // deleteDocumentIfUnused re-checks the reference inside its delete, so a bill
  // attached since the query above keeps its document.
  let removed = 0;
  for (const d of stale) {
    if (await deleteDocumentIfUnused(userId, d.id)) removed++;
  }
  return removed;
}
