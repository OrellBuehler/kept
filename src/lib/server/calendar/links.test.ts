import { eq } from "drizzle-orm";
import { describe, expect, it } from "vitest";
import { authEvents, calendarLinks, getDB } from "$lib/server/db";
import { createTestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import {
  createCalendarLink,
  listCalendarLinks,
  MAX_CALENDAR_LINKS,
  removeCalendarLink,
  updateCalendarLink,
  verifyCalendarToken,
} from "./links";

useTestDB();

const input = { name: "Phone", showAmounts: false };

const events = async (userId: string) =>
  (
    await getDB()
      .select({ type: authEvents.type })
      .from(authEvents)
      .where(eq(authEvents.userId, userId))
  )
    .map((e) => e.type)
    .sort();

describe("calendar links", () => {
  it("stores only the hash of the token and logs every change", async () => {
    const u = await createTestUser();
    const { id, token } = await createCalendarLink(u.id, input);
    expect(token).toMatch(/^[A-Za-z0-9_-]{43}$/);
    const rows = await getDB().select().from(calendarLinks);
    expect(JSON.stringify(rows)).not.toContain(token);
    expect(await verifyCalendarToken(token)).toEqual({
      userId: u.id,
      showAmounts: false,
    });
    await updateCalendarLink(u.id, id, { ...input, showAmounts: true });
    expect(await verifyCalendarToken(token)).toMatchObject({
      showAmounts: true,
    });
    await removeCalendarLink(u.id, id);
    expect(await verifyCalendarToken(token)).toBeNull();
    expect(await listCalendarLinks(u.id)).toEqual([]);
    expect(await events(u.id)).toEqual([
      "calendar_link_created",
      "calendar_link_revoked",
      "calendar_link_updated",
    ]);
  });

  it("refuses unknown and malformed tokens", async () => {
    for (const bad of ["", "abc", "a".repeat(43), "a".repeat(5000)]) {
      expect(await verifyCalendarToken(bad)).toBeNull();
    }
  });

  it("refreshes lastUsedAt at most once a minute", async () => {
    const u = await createTestUser();
    const { token } = await createCalendarLink(u.id, input);
    const used = async () => (await listCalendarLinks(u.id))[0]!.lastUsedAt;
    expect(await used()).toBeNull();
    const start = Date.UTC(2027, 0, 1);
    await verifyCalendarToken(token, start);
    await verifyCalendarToken(token, start + 30_000);
    expect(await used()).toBe(start);
    await verifyCalendarToken(token, start + 61_000);
    expect(await used()).toBe(start + 61_000);
  });

  it("allows at most ten links per user", async () => {
    const a = await createTestUser();
    const b = await createTestUser();
    for (let i = 0; i < MAX_CALENDAR_LINKS; i++) {
      await createCalendarLink(a.id, input);
    }
    await expect(createCalendarLink(a.id, input)).rejects.toThrow(/at most 10/);
    await expect(createCalendarLink(b.id, input)).resolves.toBeDefined();
  });

  it("keeps another user's links out of reach", async () => {
    const a = await createTestUser();
    const b = await createTestUser();
    const { id } = await createCalendarLink(a.id, input);
    expect(await listCalendarLinks(b.id)).toEqual([]);
    await expect(
      updateCalendarLink(b.id, id, { name: "x", showAmounts: true }),
    ).rejects.toThrow("Calendar link not found.");
    await expect(removeCalendarLink(b.id, id)).rejects.toThrow(
      "Calendar link not found.",
    );
    expect((await listCalendarLinks(a.id))[0]).toMatchObject({
      name: "Phone",
      showAmounts: false,
    });
    expect(await events(b.id)).toEqual([]);
  });
});
