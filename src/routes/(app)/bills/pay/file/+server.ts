import { json } from "@sveltejs/kit";
import { requireUser } from "$lib/server/auth/guards";
import { LedgerError } from "$lib/server/ledger/errors";
import { createPaymentFile } from "$lib/server/payment-files/payment-files";
import { paymentFileSchema } from "$lib/server/payment-files/schemas";
import type { RequestHandler } from "./$types";

/** A POST, not a link: creating a file records that its bills are in one. */
export const POST: RequestHandler = async ({ locals, request }) => {
  const user = requireUser(locals);
  if (!/form/.test(request.headers.get("content-type") ?? "")) {
    return json({ message: "Send the form." }, { status: 400 });
  }
  const form = await request.formData();
  const parsed = paymentFileSchema.safeParse({
    accountId: form.get("accountId") ?? "",
    billIds: form.getAll("billIds"),
    repeatBillIds: form.getAll("repeatBillIds"),
    debtorName: form.get("debtorName") ?? "",
    when: form.get("when"),
    date: form.get("date") ?? "",
  });
  if (!parsed.success) {
    return json({ message: parsed.error.issues[0]!.message }, { status: 400 });
  }
  try {
    const file = await createPaymentFile(user.id, parsed.data);
    return new Response(file.xml, {
      headers: {
        "content-type": "application/xml; charset=utf-8",
        "content-disposition": `attachment; filename="${file.fileName}"`,
        "cache-control": "no-store",
      },
    });
  } catch (err) {
    if (!(err instanceof LedgerError)) throw err;
    return json(
      { message: err.message },
      { status: err.code === "conflict" ? 409 : 400 },
    );
  }
};
