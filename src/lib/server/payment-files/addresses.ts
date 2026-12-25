import type { CreditorAddress } from "$lib/server/bills/schemas";
import {
  getBill,
  setCreditorAddress,
  type BillView,
} from "$lib/server/bills/bills";
import { readDocument } from "$lib/server/bills/documents";
import {
  extractBillFromPdf,
  PdfExtractError,
  type PaymentSlip,
} from "$lib/server/bills/pdf-extract";
import { LedgerError } from "$lib/server/ledger/errors";

/** The address on the slip for this IBAN, preferring the slip with the bill's reference. */
function addressOnSlips(
  bill: BillView,
  slips: readonly PaymentSlip[],
): CreditorAddress | null {
  const same = slips.filter((s) => s.qr.creditorIban === bill.creditorIban);
  const exact = same.filter((s) => s.qr.reference === bill.reference);
  const party = [...exact, ...same].find((s) => s.qr.creditor.town !== null)?.qr
    .creditor;
  if (!party) return null;
  return {
    creditorStreet: party.street,
    creditorHouseNumber: party.houseNumber,
    creditorPostalCode: party.postalCode,
    creditorTown: party.town,
    creditorCountry: party.country,
  };
}

async function slipsOf(
  userId: string,
  documentId: string,
): Promise<PaymentSlip[]> {
  try {
    const { bytes } = await readDocument(userId, documentId);
    return (await extractBillFromPdf(bytes)).slips;
  } catch (err) {
    if (err instanceof PdfExtractError) {
      console.warn("address extraction failed", err.code);
    } else if (err instanceof LedgerError && err.code === "not_found") {
      console.warn("document for address extraction is missing");
    } else {
      throw err;
    }
    return [];
  }
}

const needsAddress = (b: BillView) =>
  b.creditorTown === null || b.creditorCountry === null;

/**
 * Reads the creditor address from the QR code of the bills' PDFs. `notFound`
 * counts the bills asked for that are still without one.
 */
export async function fillAddressesFromDocuments(
  userId: string,
  billIds: readonly string[],
): Promise<{ filled: number; notFound: number }> {
  const read = new Map<string, PaymentSlip[]>();
  let filled = 0;
  let missing = 0;
  for (const id of new Set(billIds)) {
    let bill: BillView;
    try {
      bill = await getBill(userId, id);
    } catch (err) {
      if (!(err instanceof LedgerError) || err.code !== "not_found") throw err;
      missing++;
      continue;
    }
    if (!needsAddress(bill)) continue;
    let address: CreditorAddress | null = null;
    if (bill.documentId !== null && bill.creditorIban !== null) {
      let slips = read.get(bill.documentId);
      if (!slips) {
        slips = await slipsOf(userId, bill.documentId);
        read.set(bill.documentId, slips);
      }
      address = addressOnSlips(bill, slips);
    }
    const iban = bill.creditorIban;
    const saved =
      address !== null &&
      (await setCreditorAddress(
        userId,
        id,
        address,
        (now) => now.creditorIban !== iban || !needsAddress(now),
      ));
    if (saved) filled++;
    else missing++;
  }
  return { filled, notFound: missing };
}
