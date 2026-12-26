import QRCode from "qrcode";
import type { Minor } from "$lib/money";
import type { BillView } from "./bills";
import { extractionOfDocument } from "./extraction";
import { matchingSlip, slipValues, type SlipValues } from "./slips";

export type PaymentCode =
  | {
      state: "ok";
      svg: string;
      /** What the code asks for, null when it leaves the amount open. */
      amount: Minor | null;
      remaining: Minor | null;
      currency: string;
    }
  /** No code of the PDF names the bill's IBAN, currency and reference. */
  | { state: "changed" };

/** The slip the bill pays with: the amount may differ, IBAN, currency and reference may not. */
function slipOfBill(
  slips: readonly SlipValues[],
  bill: SlipValues,
): number | null {
  const fits = slips.flatMap((slip, i) =>
    slip.creditorIban === bill.creditorIban &&
    slip.currency === bill.currency &&
    slip.reference === bill.reference
      ? [i]
      : [],
  );
  if (fits.length <= 1) return fits[0] ?? null;
  const exact = matchingSlip(
    fits.map((i) => slips[i]!),
    bill,
  );
  if (exact !== null) return fits[exact]!;
  const named = fits.filter(
    (i) => bill.message !== null && slips[i]!.message === bill.message,
  );
  return named.length === 1 ? named[0]! : null;
}

/** The payload as printed, in one byte mode segment of UTF-8 as the Swiss standard asks. */
export function renderPaymentCode(text: string): Promise<string> {
  return QRCode.toString([{ data: Buffer.from(text, "utf8"), mode: "byte" }], {
    type: "svg",
    errorCorrectionLevel: "M",
    margin: 4,
    width: 560,
  });
}

/** Null when the bill's PDF has no readable QR-bill code. */
export async function paymentCode(
  userId: string,
  bill: BillView & { remaining: Minor | null },
): Promise<PaymentCode | null> {
  if (!bill.documentId) return null;
  const { slips } = await extractionOfDocument(userId, bill.documentId);
  if (slips.length === 0) return null;
  const chosen = slipOfBill(
    slips.map((s) => slipValues(s.qr)),
    bill,
  );
  if (chosen === null) return { state: "changed" };
  const slip = slips[chosen]!;
  return {
    state: "ok",
    svg: await renderPaymentCode(slip.text),
    amount: slipValues(slip.qr).amount,
    remaining: bill.remaining,
    currency: bill.currency,
  };
}
