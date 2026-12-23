import { and, asc, eq } from "drizzle-orm";
import type { Minor } from "$lib/money";
import { bills, getDB } from "$lib/server/db";
import type { QrBill } from "./qr-bill";

/** The values that tell one slip from another, on a slip and on a bill made from it. */
export interface SlipValues {
  creditorIban: string | null;
  reference: string | null;
  amount: Minor | null;
  currency: string;
  message: string | null;
}

export function slipValues(qr: QrBill): SlipValues {
  return {
    creditorIban: qr.creditorIban,
    reference: qr.reference,
    // A bill has no zero amount: it is left open.
    amount: qr.amount !== null && qr.amount > 0 ? qr.amount : null,
    currency: qr.currency,
    message: qr.message,
  };
}

const sameAccount = (a: SlipValues, b: SlipValues) =>
  a.creditorIban === b.creditorIban && a.currency === b.currency;

const sameReference = (a: SlipValues, b: SlipValues) =>
  sameAccount(a, b) && a.reference === b.reference;

const sameMessage = (a: SlipValues, b: SlipValues) =>
  sameAccount(a, b) && a.message !== null && a.message === b.message;

const samePayment = (a: SlipValues, b: SlipValues) =>
  sameReference(a, b) && a.amount === b.amount;

const identical = (a: SlipValues, b: SlipValues) =>
  samePayment(a, b) && a.message === b.message;

/** The index of the one slip that passes `test`, null when none or several do. */
function only(
  slips: readonly SlipValues[],
  test: (slip: SlipValues, index: number) => boolean,
): number | null {
  const found = slips.flatMap((slip, i) => (test(slip, i) ? [i] : []));
  return found.length === 1 ? found[0]! : null;
}

/** For each slip the id of the bill made from it, or null. A bill takes one slip. */
export function billsBySlip(
  slips: readonly SlipValues[],
  made: readonly (SlipValues & { id: string })[],
): (string | null)[] {
  const out: (string | null)[] = slips.map(() => null);
  let rest = [...made];
  for (const matches of [identical, samePayment]) {
    rest = rest.filter((bill) => {
      const i = slips.findIndex(
        (slip, n) => out[n] === null && matches(slip, bill),
      );
      if (i >= 0) out[i] = bill.id;
      return i < 0;
    });
  }
  // A bill that was edited, such as the typed amount of an open slip, only
  // counts when one free slip and one free bill fit each other.
  for (const matches of [sameReference, sameMessage]) {
    rest = rest.filter((bill) => {
      const i = only(
        slips,
        (slip, n) => out[n] === null && matches(slip, bill),
      );
      if (i === null) return true;
      if (rest.filter((b) => matches(slips[i]!, b)).length > 1) return true;
      out[i] = bill.id;
      return false;
    });
  }
  return out;
}

/** The slip these values were most likely taken from, also after some were edited. */
export function matchingSlip(
  slips: readonly SlipValues[],
  values: SlipValues,
): number | null {
  for (const matches of [identical, samePayment]) {
    const i = slips.findIndex((slip) => matches(slip, values));
    if (i >= 0) return i;
  }
  return (
    (values.reference !== null
      ? only(slips, (s) => sameReference(s, values))
      : null) ??
    only(slips, (s) => sameAccount(s, values) && s.amount === values.amount)
  );
}

export async function billsOfDocument(
  userId: string,
  documentId: string,
): Promise<(SlipValues & { id: string })[]> {
  return await getDB()
    .select({
      id: bills.id,
      creditorIban: bills.creditorIban,
      reference: bills.reference,
      amount: bills.amount,
      currency: bills.currency,
      message: bills.message,
    })
    .from(bills)
    .where(and(eq(bills.userId, userId), eq(bills.documentId, documentId)))
    .orderBy(asc(bills.createdAt), asc(bills.id));
}
