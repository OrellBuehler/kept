import { MAX_RECEIPTS_PER_PAYMENT } from "$lib/receipt-types";
import { MAX_DOCUMENT_BYTES } from "$lib/server/bills/documents";
import {
  RECEIPT_TYPE_MESSAGE,
  sniffReceiptType,
} from "$lib/server/bills/file-types";
import { getDB } from "$lib/server/db";
import { LedgerError } from "$lib/server/ledger/errors";
import {
  countReceiptsInTx,
  tooManyReceipts,
  type ReceiptFile,
} from "./receipts";

/**
 * The `file` fields of a multipart form. All are checked before any is stored,
 * so a refused file does not leave half of the selection attached.
 */
export async function readReceiptFiles(
  userId: string,
  transactionId: string,
  form: FormData,
): Promise<ReceiptFile[]> {
  const files = form
    .getAll("file")
    .filter((f): f is File => f instanceof File && f.size > 0);
  if (files.length === 0) {
    throw new LedgerError("invalid", RECEIPT_TYPE_MESSAGE, "file");
  }
  const attached = await countReceiptsInTx(getDB(), userId, transactionId);
  if (attached + files.length > MAX_RECEIPTS_PER_PAYMENT) {
    throw tooManyReceipts();
  }
  if (files.some((f) => f.size > MAX_DOCUMENT_BYTES)) {
    throw new LedgerError(
      "invalid",
      `The file is larger than ${MAX_DOCUMENT_BYTES / (1024 * 1024)} MB.`,
      "file",
    );
  }
  const read: ReceiptFile[] = [];
  for (const file of files) {
    const bytes = new Uint8Array(await file.arrayBuffer());
    sniffReceiptType(bytes);
    read.push({ bytes, fileName: file.name });
  }
  return read;
}
