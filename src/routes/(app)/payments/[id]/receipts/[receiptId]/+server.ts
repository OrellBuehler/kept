import { requireUser } from "$lib/server/auth/guards";
import { detectFileType } from "$lib/server/bills/file-types";
import { orNotFoundAsync } from "$lib/server/ledger/http";
import { readReceipt } from "$lib/server/receipts/receipts";
import type { RequestHandler } from "./$types";

function encodeRfc5987(value: string): string {
  return encodeURIComponent(value).replace(
    /['()*]/g,
    (c) => `%${c.charCodeAt(0).toString(16).toUpperCase()}`,
  );
}

export const GET: RequestHandler = async ({ locals, params, url }) => {
  const user = requireUser(locals);
  const { receipt, bytes } = await orNotFoundAsync(() =>
    readReceipt(user.id, params.id, params.receiptId),
  );
  // From the bytes: a file shared with an integration may carry a declared type.
  const type = detectFileType(bytes);
  const disposition =
    type === null || url.searchParams.has("download") ? "attachment" : "inline";
  return new Response(bytes as BodyInit, {
    headers: {
      "Content-Type": type ?? "application/octet-stream",
      "Content-Length": String(bytes.byteLength),
      "Content-Disposition": `${disposition}; filename*=UTF-8''${encodeRfc5987(receipt.fileName)}`,
      "X-Content-Type-Options": "nosniff",
      "Content-Security-Policy":
        type === "application/pdf"
          ? "default-src 'none'; object-src 'none'; frame-ancestors 'self'"
          : "default-src 'none'; frame-ancestors 'self'",
      "Cache-Control": "private, no-store",
      "Referrer-Policy": "no-referrer",
    },
  });
};
