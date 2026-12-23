import { requireUser } from "$lib/server/auth/guards";
import { paymentsCsv } from "$lib/server/export/payments";
import { localToday } from "$lib/server/ledger/balances";
import type { RequestHandler } from "./$types";

export const GET: RequestHandler = async ({ locals, url }) => {
  const user = requireUser(locals);
  return new Response(await paymentsCsv(user.id, url.searchParams), {
    headers: {
      "Content-Type": "text/csv; charset=utf-8",
      "Content-Disposition": `attachment; filename="kept-payments-${localToday()}.csv"`,
      "X-Content-Type-Options": "nosniff",
      "Cache-Control": "private, no-store",
    },
  });
};
