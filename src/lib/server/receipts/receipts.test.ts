import { unzipSync, strFromU8 } from "fflate";
import { eq } from "drizzle-orm";
import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import { MAX_RECEIPTS_PER_PAYMENT } from "$lib/receipt-types";
import { listChanges } from "$lib/server/audit/list";
import { revertChange } from "$lib/server/audit/revert";
import {
  attachDocument,
  createBill,
  deleteBill,
} from "$lib/server/bills/bills";
import { MAX_DOCUMENT_BYTES, storeDocument } from "$lib/server/bills/documents";
import {
  HELD_DOCUMENT_TTL_MS,
  sweepAbandonedDocuments,
  sweepHeldDocuments,
} from "$lib/server/bills/held-documents";
import { DOCUMENT_SWEEP_AGE_MS } from "$lib/server/bills/document-refs";
import { documents, getDB, transactions } from "$lib/server/db";
import { yearEndFolder } from "$lib/server/export/year-end";
import { getImportImpact, undoImport } from "$lib/server/imports/history";
import {
  createManualTransaction,
  deleteTransaction,
} from "$lib/server/ledger/transactions";
import { createTestUser } from "$lib/testing/auth";
import { billInput, seedBill } from "$lib/testing/bills";
import { useTestDB } from "$lib/testing/db";
import {
  seedAccount,
  seedImport,
  seedImportedTransaction,
} from "$lib/testing/ledger";
import { useTestStore } from "$lib/testing/store";
import {
  addReceipt,
  listReceipts,
  readReceipt,
  receiptCounts,
  removeReceipt,
} from "./receipts";

useTestDB();
const blobs = useTestStore();

const pdf = (tag: string) =>
  new TextEncoder().encode(`%PDF-1.4\n${tag}\n%%EOF`);
const jpeg = (tag: string) =>
  new Uint8Array([0xff, 0xd8, 0xff, ...new TextEncoder().encode(tag)]);
const file = (bytes: Uint8Array, fileName = "receipt.pdf") => ({
  bytes,
  fileName,
});

const keys = async () =>
  (await Array.fromAsync(blobs.store.list(""))).map((i) => i.key);
const documentCount = async () =>
  (await getDB().select({ id: documents.id }).from(documents)).length;

async function setup() {
  const user = await createTestUser();
  const account = await seedAccount(user.id);
  const payment = await seedImportedTransaction(user.id, account.id);
  return { user, account, payment };
}

const lastChange = async (userId: string) =>
  (await listChanges(userId, { limit: 1 })).items[0]!;

const later = () => Date.now() + HELD_DOCUMENT_TTL_MS + 60_000;
const nextDay = () => Date.now() + DOCUMENT_SWEEP_AGE_MS + 60_000;

describe("addReceipt", () => {
  it("stores photos and PDFs by content and lists them oldest first", async () => {
    const { user, payment } = await setup();
    await addReceipt(user.id, payment.id, file(jpeg("a"), "photo.JPEG"));
    await addReceipt(user.id, payment.id, file(pdf("b"), "warranty.pdf"));
    const list = await listReceipts(user.id, payment.id);
    expect(list.map((r) => [r.fileName, r.mimeType])).toEqual([
      ["photo.JPEG", "image/jpeg"],
      ["warranty.pdf", "application/pdf"],
    ]);
    expect(await receiptCounts(user.id, [payment.id, "none"])).toEqual({
      [payment.id]: 2,
    });
    const read = await readReceipt(user.id, payment.id, list[0]!.id);
    expect(read.bytes).toEqual(jpeg("a"));
  });

  it("makes the name fit the content", async () => {
    const { user, payment } = await setup();
    const wrong = await addReceipt(
      user.id,
      payment.id,
      file(jpeg("a"), "../x/page.html"),
    );
    expect(wrong.fileName).toBe("page.html.jpg");
    const empty = await addReceipt(user.id, payment.id, file(jpeg("b"), ""));
    expect(empty.fileName).toBe("receipt.jpg");
  });

  it("refuses other content, empty and oversized files without storing anything", async () => {
    const { user, payment } = await setup();
    for (const bytes of [
      new TextEncoder().encode("plain text"),
      new Uint8Array(),
      new Uint8Array(MAX_DOCUMENT_BYTES + 1),
    ]) {
      await expect(
        addReceipt(user.id, payment.id, file(bytes)),
      ).rejects.toMatchObject({ code: "invalid", field: "file" });
    }
    expect(await keys()).toEqual([]);
  });

  it("keeps bills to PDFs", async () => {
    const { user } = await setup();
    await expect(
      storeDocument(user.id, jpeg("a"), "bill.pdf", "application/pdf"),
    ).rejects.toThrow("The file is not a PDF.");
    const { payment } = await setup();
    await expect(
      addReceipt(user.id, payment.id, file(jpeg("a"))),
    ).rejects.toMatchObject({ code: "not_found" });
    const own = await seedImportedTransaction(
      user.id,
      (await seedAccount(user.id)).id,
    );
    await addReceipt(user.id, own.id, file(jpeg("a")));
    const [doc] = await getDB()
      .select({ id: documents.id })
      .from(documents)
      .where(eq(documents.userId, user.id));
    await expect(
      createBill(user.id, billInput(), { documentId: doc!.id }),
    ).rejects.toThrow("The file is not a PDF.");
  });

  it("stores the same content once and attaches it once", async () => {
    const { user, account, payment } = await setup();
    const other = await seedImportedTransaction(user.id, account.id);
    const first = await addReceipt(user.id, payment.id, file(pdf("a")));
    const again = await addReceipt(user.id, payment.id, file(pdf("a")));
    await addReceipt(user.id, other.id, file(pdf("a")));
    expect(again.id).toBe(first.id);
    expect(await listReceipts(user.id, payment.id)).toHaveLength(1);
    expect(await keys()).toHaveLength(1);
  });

  it("allows ten files per payment and cleans up the eleventh", async () => {
    const { user, payment } = await setup();
    for (let i = 0; i < MAX_RECEIPTS_PER_PAYMENT; i++) {
      await addReceipt(user.id, payment.id, file(pdf(`${i}`)));
    }
    await expect(
      addReceipt(user.id, payment.id, file(pdf("eleven"))),
    ).rejects.toThrow("at most 10 files");
    expect(await keys()).toHaveLength(MAX_RECEIPTS_PER_PAYMENT);
  });

  it("shows nothing of another user's payments", async () => {
    const { user, payment } = await setup();
    const receipt = await addReceipt(user.id, payment.id, file(pdf("a")));
    const stranger = await createTestUser();
    const notFound = { code: "not_found" };
    await expect(listReceipts(stranger.id, payment.id)).rejects.toMatchObject(
      notFound,
    );
    await expect(
      readReceipt(stranger.id, payment.id, receipt.id),
    ).rejects.toMatchObject(notFound);
    await expect(
      removeReceipt(stranger.id, payment.id, receipt.id),
    ).rejects.toMatchObject(notFound);
    await expect(
      addReceipt(stranger.id, payment.id, file(pdf("b"))),
    ).rejects.toMatchObject(notFound);
    expect(await receiptCounts(stranger.id, [payment.id])).toEqual({});
    await expect(
      revertChange(stranger.id, (await lastChange(user.id)).id),
    ).rejects.toMatchObject({ reason: "not_found" });
    expect(await listReceipts(user.id, payment.id)).toHaveLength(1);
  });
});

describe("files shared with bills", () => {
  async function shared() {
    const ctx = await setup();
    const bill = await seedBill(ctx.user.id);
    const doc = await storeDocument(ctx.user.id, pdf("s"), "bill.pdf", "");
    await attachDocument(ctx.user.id, bill.id, doc.id);
    const receipt = await addReceipt(
      ctx.user.id,
      ctx.payment.id,
      file(pdf("s")),
    );
    return { ...ctx, bill, doc, receipt };
  }

  it("keeps the file of a deleted bill that is also a receipt", async () => {
    const { user, payment, bill, receipt } = await shared();
    expect(receipt.fileName).toBe("bill.pdf");
    await deleteBill(user.id, bill.id);
    await sweepAbandonedDocuments(nextDay());
    await readReceipt(user.id, payment.id, receipt.id);
    expect(await keys()).toHaveLength(1);
  });

  it("keeps the bill's file when the receipt and its payment are gone", async () => {
    const { user, payment, receipt } = await shared();
    await removeReceipt(user.id, payment.id, receipt.id);
    await sweepHeldDocuments(later());
    await sweepAbandonedDocuments(later());
    expect(await documentCount()).toBe(1);
    expect(await keys()).toHaveLength(1);
  });

  it("removes the file once neither needs it", async () => {
    const { user, payment, bill } = await shared();
    await getDB().delete(transactions).where(eq(transactions.id, payment.id));
    await deleteBill(user.id, bill.id);
    await sweepHeldDocuments(nextDay());
    expect(await documentCount()).toBe(0);
    expect(await keys()).toEqual([]);
  });
});

describe("removing, undo and the sweeps", () => {
  it("holds the file for 30 days and undoing the removal brings it back", async () => {
    const { user, payment } = await setup();
    const receipt = await addReceipt(user.id, payment.id, file(pdf("a")));
    await removeReceipt(user.id, payment.id, receipt.id);
    expect(await listReceipts(user.id, payment.id)).toEqual([]);
    expect(await sweepAbandonedDocuments(nextDay())).toBe(0);
    expect(await sweepHeldDocuments(nextDay())).toBe(0);

    const entry = await lastChange(user.id);
    expect(entry).toMatchObject({
      action: "receipt.delete",
      summary: "receipt.pdf",
    });
    await revertChange(user.id, entry.id);
    expect(await listReceipts(user.id, payment.id)).toEqual([receipt]);
  });

  it("refuses the undo once the file is gone", async () => {
    const { user, payment } = await setup();
    const receipt = await addReceipt(user.id, payment.id, file(pdf("a")));
    await removeReceipt(user.id, payment.id, receipt.id);
    const entry = await lastChange(user.id);
    expect(await sweepHeldDocuments(later())).toBe(1);
    await expect(revertChange(user.id, entry.id)).rejects.toThrow(
      "deleted for good",
    );
    expect(await keys()).toEqual([]);
  });

  it("refuses the undo when the payment is gone", async () => {
    const { user, payment } = await setup();
    const receipt = await addReceipt(user.id, payment.id, file(pdf("a")));
    await removeReceipt(user.id, payment.id, receipt.id);
    const entry = await lastChange(user.id);
    await getDB().delete(transactions).where(eq(transactions.id, payment.id));
    await expect(revertChange(user.id, entry.id)).rejects.toThrow(
      "The payment no longer exists.",
    );
  });

  it("undoes an added receipt; its file goes a day later", async () => {
    const { user, payment } = await setup();
    await addReceipt(user.id, payment.id, file(pdf("a")));
    const entry = await lastChange(user.id);
    expect(entry.action).toBe("receipt.create");
    await revertChange(user.id, entry.id);
    expect(await listReceipts(user.id, payment.id)).toEqual([]);
    expect(await sweepHeldDocuments()).toBe(0);
    expect(await sweepHeldDocuments(nextDay())).toBe(1);
    expect(await keys()).toEqual([]);
  });

  it("keeps an old unused file that is attached while a sweep runs", async () => {
    const { user, payment } = await setup();
    const document = await storeDocument(user.id, pdf("a"), "a.pdf", "");
    await addReceipt(user.id, payment.id, file(pdf("a")));
    const row = (await getDB().select().from(documents))[0]!;
    expect(row.id).toBe(document.id);
    expect(row.heldUntil!.getTime()).toBeGreaterThan(Date.now());
    expect(await sweepHeldDocuments(nextDay())).toBe(0);
    expect((await getDB().select().from(documents))[0]!.heldUntil).toBeNull();
  });

  it("removes what a deleted payment leaves behind after a day", async () => {
    const { user, account } = await setup();
    const manual = await createManualTransaction(user.id, account.id, {
      bookingDate: "2024-02-01",
      valueDate: null,
      amount: minor(-500),
      counterpartyName: "Shop",
      counterpartyIban: null,
      description: null,
      reference: null,
      note: null,
    });
    await addReceipt(user.id, manual.id, file(pdf("a")));
    await deleteTransaction(user.id, manual.id);
    expect(await sweepHeldDocuments()).toBe(0);
    expect(await sweepHeldDocuments(nextDay())).toBe(1);
    expect(await keys()).toEqual([]);
  });
});

describe("replaced and imported payments", () => {
  it("refuses a payment that was added from a transfer", async () => {
    const { user, account } = await setup();
    const mirror = await seedImportedTransaction(user.id, account.id, {
      source: "mirror",
    });
    await expect(
      addReceipt(user.id, mirror.id, file(pdf("a"))),
    ).rejects.toMatchObject({ code: "conflict" });
    expect(await documentCount()).toBe(0);
  });

  it("counts payments with receipts before an import is undone", async () => {
    const { user, account } = await setup();
    const statement = await seedImport(user.id, account.id);
    const row = await seedImportedTransaction(user.id, account.id, {
      importId: statement.id,
    });
    await addReceipt(user.id, row.id, file(pdf("a")));
    await addReceipt(user.id, row.id, file(pdf("b")));
    expect((await getImportImpact(user.id, statement.id)).withReceipts).toBe(1);
    await undoImport(user.id, statement.id);
    expect(await sweepHeldDocuments(nextDay())).toBe(2);
  });
});

describe("year-end folder", () => {
  it("holds the receipts of the year's tax payments and deductions", async () => {
    const { user, account } = await setup();
    const tax = await seedImportedTransaction(user.id, account.id, {
      bookingDate: "2024-05-02",
      counterpartyName: "Tax Office",
      taxYear: 2024,
    });
    const twin = await seedImportedTransaction(user.id, account.id, {
      bookingDate: "2024-05-02",
      counterpartyName: "Tax Office",
      taxYear: 2024,
    });
    const other = await seedImportedTransaction(user.id, account.id, {
      bookingDate: "2024-05-02",
    });
    await addReceipt(user.id, tax.id, file(jpeg("a"), "IMG_1.jpeg"));
    await addReceipt(user.id, twin.id, file(jpeg("b"), "IMG_2.jpeg"));
    await addReceipt(user.id, other.id, file(pdf("unrelated")));

    const folder = await yearEndFolder(user.id, 2024, { today: "2025-02-01" });
    const files = unzipSync(
      new Uint8Array(await new Response(folder.body).arrayBuffer()),
    );
    expect(Object.keys(files).filter((n) => n.startsWith("receipts/"))).toEqual(
      [
        "receipts/2024-05-02 Tax Office.jpeg",
        "receipts/2024-05-02 Tax Office (2).jpeg",
      ],
    );
    expect(strFromU8(files["README.txt"]!)).toContain("receipts: 2 attached");
  });
});
