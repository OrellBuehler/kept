import { error, json } from "@sveltejs/kit";
import { requireUser } from "$lib/server/auth/guards";
import { todayLocal } from "$lib/server/bills/dates";
import { paymentCode } from "$lib/server/bills/payment-code";
import { PdfExtractError } from "$lib/server/bills/pdf-extract";
import { billView } from "$lib/server/bills/status";
import { orNotFoundAsync } from "$lib/server/ledger/http";
import type { RequestHandler } from "./$types";

const NO_CODE = "The QR code could not be read from the PDF.";

export const GET: RequestHandler = async ({ locals, params }) => {
  const user = requireUser(locals);
  const bill = await orNotFoundAsync(() =>
    billView(user.id, params.id, { today: todayLocal() }),
  );
  if (bill.status !== "open" && bill.status !== "partially_paid") {
    error(404, "There is nothing to pay on this bill.");
  }
  let code;
  try {
    code = await orNotFoundAsync(() => paymentCode(user.id, bill));
  } catch (err) {
    if (!(err instanceof PdfExtractError)) throw err;
    console.warn("bill extraction failed", err.code);
    error(404, NO_CODE);
  }
  if (!code) error(404, NO_CODE);
  return json(code, { headers: { "Cache-Control": "private, no-store" } });
};
