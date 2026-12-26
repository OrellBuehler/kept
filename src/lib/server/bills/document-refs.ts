/**
 * What keeps a document alive. Every "is this file still used?" check goes
 * through here, so that a new kind of reference is added in one place.
 */
import { and, eq, exists, notExists, or, sql } from "drizzle-orm";
import { bills, documents, getDB, transactionDocuments } from "$lib/server/db";

/** An unreferenced upload younger than this may still be on its way to a bill. */
export const DOCUMENT_SWEEP_AGE_MS = 24 * 60 * 60 * 1000;

const ofBills = () =>
  getDB()
    .select({ one: sql`1` })
    .from(bills)
    .where(eq(bills.documentId, documents.id));

const ofPayments = () =>
  getDB()
    .select({ one: sql`1` })
    .from(transactionDocuments)
    .where(eq(transactionDocuments.documentId, documents.id));

export const documentReferenced = () =>
  or(exists(ofBills()), exists(ofPayments()));

export const documentUnreferenced = () =>
  and(notExists(ofBills()), notExists(ofPayments()));
