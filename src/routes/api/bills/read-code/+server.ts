import { error, json } from "@sveltejs/kit";
import { z } from "zod";
import { requireUser } from "$lib/server/auth/guards";
import { QrBillParseError } from "$lib/server/bills/qr-bill";
import { draftFromQrText } from "$lib/server/bills/read-code";
import type { RequestHandler } from "./$types";

const MAX_BODY_CHARS = 20_000;
const NOT_A_QR_BILL = "This is not a Swiss QR-bill.";
const bodySchema = z.object({ text: z.string() });
const textSchema = z.string().max(2000);

/** Reads the text of a QR-bill code. Nothing is stored; the text is never logged. */
export const POST: RequestHandler = async ({ locals, request, url }) => {
  requireUser(locals);
  if (request.headers.get("origin") !== url.origin) {
    error(403, "Cross-origin request rejected");
  }
  const contentType = request.headers.get("content-type") ?? "";
  if (!/^application\/json\s*(;|$)/i.test(contentType)) {
    error(415, "Content-Type must be application/json");
  }
  const declared = Number(request.headers.get("content-length") ?? "0");
  if (declared > MAX_BODY_CHARS) error(413, "Request body too large");
  const raw = await request.text();
  if (raw.length > MAX_BODY_CHARS) error(413, "Request body too large");
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch (err) {
    if (!(err instanceof SyntaxError)) throw err;
    error(400, "Body is not valid JSON");
  }
  const body = bodySchema.safeParse(parsed);
  if (!body.success) error(400, "Expected a JSON object with a text");
  const text = textSchema.safeParse(body.data.text);
  if (!text.success) error(422, NOT_A_QR_BILL);

  try {
    return json(draftFromQrText(text.data));
  } catch (err) {
    if (!(err instanceof QrBillParseError)) throw err;
    error(
      422,
      err.field === "header"
        ? NOT_A_QR_BILL
        : `The QR-bill code is invalid (${err.field}). Enter the bill by hand.`,
    );
  }
};
