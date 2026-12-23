import { and, asc, eq } from "drizzle-orm";
import {
  billAllocations,
  bills,
  documents,
  getDB,
  transactions,
} from "$lib/server/db";
import { extensionOf, safeFileName, uniqueName } from "./file-names";

export interface YearDocument {
  documentId: string;
  /** Where it goes in the folder. */
  path: string;
  size: number;
}

export interface YearDocuments {
  documents: YearDocument[];
  /** Bills of the year without a file in Kept, as date and creditor. */
  withoutDocument: string[];
}

/**
 * The documents of the bills that belong to the year, by the rule of the tax
 * year page (the bill is tagged with the year, or has no tag and is paid by a
 * payment that has) or of the deductions report (a payment of the bill is one
 * of the year's deductions, `deductible`).
 */
export async function yearDocuments(
  userId: string,
  year: number,
  deductible: ReadonlySet<string>,
): Promise<YearDocuments> {
  const db = getDB();
  const paid = new Map<
    string,
    { transactionId: string; date: string; taxYear: number | null }[]
  >();
  for (const { billId, ...payment } of await db
    .select({
      billId: billAllocations.billId,
      transactionId: transactions.id,
      date: transactions.bookingDate,
      taxYear: transactions.taxYear,
    })
    .from(billAllocations)
    .innerJoin(transactions, eq(transactions.id, billAllocations.transactionId))
    .where(
      and(eq(billAllocations.userId, userId), eq(transactions.userId, userId)),
    )
    .orderBy(asc(transactions.bookingDate), asc(billAllocations.id))) {
    paid.set(billId, [...(paid.get(billId) ?? []), payment]);
  }

  const rows = await db
    .select({
      id: bills.id,
      creditor: bills.creditorName,
      issueDate: bills.issueDate,
      dueDate: bills.dueDate,
      taxYear: bills.taxYear,
      documentId: documents.id,
      fileName: documents.fileName,
      mimeType: documents.mimeType,
      size: documents.size,
    })
    .from(bills)
    .leftJoin(
      documents,
      and(eq(documents.id, bills.documentId), eq(documents.userId, userId)),
    )
    .where(eq(bills.userId, userId))
    .orderBy(asc(bills.createdAt), asc(bills.id));

  const ofYear = rows
    .filter((bill) => {
      const payments = paid.get(bill.id) ?? [];
      return (
        bill.taxYear === year ||
        (bill.taxYear === null && payments.some((p) => p.taxYear === year)) ||
        payments.some((p) => deductible.has(p.transactionId))
      );
    })
    .map((bill) => ({
      ...bill,
      date:
        bill.issueDate ?? bill.dueDate ?? paid.get(bill.id)?.[0]?.date ?? "",
    }))
    .sort((a, b) => a.date.localeCompare(b.date));

  const result: YearDocuments = { documents: [], withoutDocument: [] };
  const seen = new Set<string>();
  const names = new Set<string>();
  for (const bill of ofYear) {
    if (bill.documentId === null) {
      result.withoutDocument.push(
        `${bill.date} ${bill.creditor ?? "Bill"}`.trim(),
      );
      continue;
    }
    // One file can carry several bills.
    if (seen.has(bill.documentId)) continue;
    seen.add(bill.documentId);
    const title = bill.creditor ?? bill.fileName!.replace(/\.[^.]*$/, "");
    result.documents.push({
      documentId: bill.documentId,
      path: `documents/${uniqueName(
        names,
        safeFileName(`${bill.date} ${title}`),
        extensionOf(bill.mimeType!, bill.fileName!),
      )}`,
      size: bill.size!,
    });
  }
  return result;
}
