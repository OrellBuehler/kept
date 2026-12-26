import { clientKey } from "$lib/server/auth/login";
import { calendarLinkLimiter } from "$lib/server/auth/rate-limit";
import { hashToken } from "$lib/server/auth/sessions";
import { calendarFeed } from "$lib/server/calendar/feed";
import { verifyCalendarToken } from "$lib/server/calendar/links";
import { publicOrigin } from "$lib/server/external-api/urls";
import type { RequestHandler } from "./$types";

const HEADERS = {
  "cache-control": "private, no-store",
  "referrer-policy": "no-referrer",
  "x-robots-tag": "noindex",
};

/** A proxy that compresses may hand the tag back weakened. */
const matches = (header: string | null, etag: string) =>
  header?.split(",").some((tag) => tag.trim().replace(/^W\//, "") === etag) ??
  false;

async function respond({
  params,
  request,
  url,
  getClientAddress,
}: Parameters<RequestHandler>[0]): Promise<Response> {
  const ip = clientKey(getClientAddress);
  const attempt = calendarLinkLimiter.acquire(ip, ip);
  if (!attempt.allowed) {
    return new Response(null, {
      status: 429,
      headers: {
        ...HEADERS,
        "retry-after": String(Math.ceil(attempt.retryAfterMs / 1000)),
      },
    });
  }
  const file = params.file;
  let link;
  try {
    link = file.endsWith(".ics")
      ? await verifyCalendarToken(file.slice(0, -".ics".length))
      : null;
  } catch (err) {
    attempt.release();
    throw err;
  }
  if (!link) return new Response(null, { status: 404, headers: HEADERS });
  attempt.release();

  const body = await calendarFeed({ ...link, origin: publicOrigin(url) });
  const etag = `"${hashToken(body)}"`;
  if (matches(request.headers.get("if-none-match"), etag)) {
    return new Response(null, { status: 304, headers: { ...HEADERS, etag } });
  }
  return new Response(body, {
    headers: {
      ...HEADERS,
      etag,
      "content-type": "text/calendar; charset=utf-8",
      "content-disposition": 'inline; filename="kept.ics"',
    },
  });
}

export const GET: RequestHandler = respond;

export const HEAD: RequestHandler = async (event) => {
  const response = await respond(event);
  return new Response(null, response);
};
