import { afterEach, describe, expect, it } from "vitest";
import {
  calendarLinkLimiter,
  CALENDAR_FAILURES_PER_IP,
} from "$lib/server/auth/rate-limit";
import {
  createCalendarLink,
  removeCalendarLink,
} from "$lib/server/calendar/links";
import { createTestUser } from "$lib/testing/auth";
import { seedBill } from "$lib/testing/bills";
import { useTestDB } from "$lib/testing/db";
import { createTestEvent } from "$lib/testing/event";
import { GET, HEAD } from "./+server";

useTestDB();

afterEach(() => calendarLinkLimiter.reset());

function request(
  file: string,
  headers: Record<string, string> = {},
  handler = GET,
): Promise<Response> {
  return handler(
    createTestEvent({
      url: `http://kept.test/calendar/${file}`,
      params: { file },
      headers,
    }) as never,
  ) as Promise<Response>;
}

async function link() {
  const user = await createTestUser();
  const { id, token } = await createCalendarLink(user.id, {
    name: "Phone",
    showAmounts: false,
  });
  await seedBill(user.id, { dueDate: "2027-01-10" });
  return { user, id, file: `${token}.ics` };
}

describe("GET /calendar/[token].ics", () => {
  it("serves the owner's calendar with private headers", async () => {
    const { file } = await link();
    const res = await request(file);
    expect(res.status).toBe(200);
    expect(res.headers.get("content-type")).toBe(
      "text/calendar; charset=utf-8",
    );
    expect(res.headers.get("cache-control")).toBe("private, no-store");
    expect(res.headers.get("referrer-policy")).toBe("no-referrer");
    expect(res.headers.get("x-robots-tag")).toBe("noindex");
    expect(res.headers.get("content-disposition")).toBe(
      'inline; filename="kept.ics"',
    );
    expect(await res.text()).toContain("SUMMARY:Pay Example Supplier");
  });

  it("answers 304 while nothing changed", async () => {
    const { user, file } = await link();
    const etag = (await request(file)).headers.get("etag")!;
    for (const value of [etag, `W/${etag}`, `"other", ${etag}`]) {
      const res = await request(file, { "if-none-match": value });
      expect(res.status, value).toBe(304);
      expect(await res.text()).toBe("");
    }
    await seedBill(user.id, { dueDate: "2027-02-10" });
    expect((await request(file, { "if-none-match": etag })).status).toBe(200);
  });

  it("answers HEAD without a body", async () => {
    const { file } = await link();
    const res = await request(file, {}, HEAD);
    expect(res.status).toBe(200);
    expect(res.headers.get("etag")).toBeTruthy();
    expect(res.body).toBeNull();
  });

  it("gives removed, unknown and malformed tokens the same empty 404", async () => {
    const { user, id, file } = await link();
    await removeCalendarLink(user.id, id);
    for (const bad of [file, `${"a".repeat(43)}.ics`, "nonsense.ics", "x"]) {
      const res = await request(bad);
      expect(res.status, bad).toBe(404);
      expect(await res.text(), bad).toBe("");
    }
  });

  it("slows down an address that keeps trying wrong tokens", async () => {
    const { file } = await link();
    // Good requests do not use up the budget.
    for (let i = 0; i <= CALENDAR_FAILURES_PER_IP; i++) {
      expect((await request(file)).status).toBe(200);
    }
    for (let i = 0; i < CALENDAR_FAILURES_PER_IP; i++) {
      expect((await request("wrong.ics")).status).toBe(404);
    }
    const res = await request("wrong.ics");
    expect(res.status).toBe(429);
    expect(Number(res.headers.get("retry-after"))).toBeGreaterThan(0);
  });
});
