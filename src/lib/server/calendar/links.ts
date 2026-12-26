import { and, asc, desc, eq, isNull, lt, or } from "drizzle-orm";
import { z } from "zod";
import { LAST_USED_THROTTLE_MS } from "$lib/server/auth/api-tokens";
import { logAuthEventInTx } from "$lib/server/auth/events";
import { hashToken } from "$lib/server/auth/sessions";
import { calendarLinks, first, getDB, transaction } from "$lib/server/db";
import { LedgerError, notFound } from "$lib/server/ledger/errors";

export const MAX_CALENDAR_LINKS = 10;
export const CALENDAR_LINK_NAME_MAX = 64;

export const calendarLinkSchema = z.object({
  name: z
    .string("Enter a name.")
    .trim()
    .min(1, "Enter a name.")
    .max(
      CALENDAR_LINK_NAME_MAX,
      `Name must be at most ${CALENDAR_LINK_NAME_MAX} characters.`,
    ),
  /** A checkbox: left out means off. */
  showAmounts: z
    .string()
    .optional()
    .transform((v) => v === "on" || v === "true"),
});
export type CalendarLinkInput = z.output<typeof calendarLinkSchema>;

export interface CalendarLinkInfo {
  id: string;
  name: string;
  showAmounts: boolean;
  lastUsedAt: number | null;
  createdAt: number;
}

/** 32 random bytes as base64url. */
const TOKEN = /^[A-Za-z0-9_-]{43}$/;

const ownLink = (userId: string, id: string) =>
  and(eq(calendarLinks.userId, userId), eq(calendarLinks.id, id));

/** Returns the token, which exists nowhere else: only its hash is stored. */
export async function createCalendarLink(
  userId: string,
  input: CalendarLinkInput,
): Promise<{ id: string; token: string }> {
  const token = Buffer.from(
    crypto.getRandomValues(new Uint8Array(32)),
  ).toString("base64url");
  const id = crypto.randomUUID();
  await transaction(
    async (tx) => {
      const existing = await tx
        .select({ id: calendarLinks.id })
        .from(calendarLinks)
        .where(eq(calendarLinks.userId, userId));
      if (existing.length >= MAX_CALENDAR_LINKS) {
        throw new LedgerError(
          "invalid",
          `You can have at most ${MAX_CALENDAR_LINKS} calendar links. Remove one first.`,
        );
      }
      await tx
        .insert(calendarLinks)
        .values({ id, userId, ...input, tokenHash: hashToken(token) });
      await logAuthEventInTx(tx, "calendar_link_created", userId);
    },
    { lock: `calendar-links:${userId}` },
  );
  return { id, token };
}

export async function listCalendarLinks(
  userId: string,
): Promise<CalendarLinkInfo[]> {
  const rows = await getDB()
    .select({
      id: calendarLinks.id,
      name: calendarLinks.name,
      showAmounts: calendarLinks.showAmounts,
      lastUsedAt: calendarLinks.lastUsedAt,
      createdAt: calendarLinks.createdAt,
    })
    .from(calendarLinks)
    .where(eq(calendarLinks.userId, userId))
    .orderBy(desc(calendarLinks.createdAt), asc(calendarLinks.id));
  return rows.map((r) => ({
    ...r,
    lastUsedAt: r.lastUsedAt?.getTime() ?? null,
    createdAt: r.createdAt.getTime(),
  }));
}

export async function updateCalendarLink(
  userId: string,
  id: string,
  input: CalendarLinkInput,
): Promise<void> {
  await transaction(async (tx) => {
    const updated = await tx
      .update(calendarLinks)
      .set(input)
      .where(ownLink(userId, id))
      .returning({ id: calendarLinks.id });
    if (updated.length === 0) throw notFound("Calendar link");
    await logAuthEventInTx(tx, "calendar_link_updated", userId);
  });
}

export async function removeCalendarLink(
  userId: string,
  id: string,
): Promise<void> {
  await transaction(async (tx) => {
    const removed = await tx
      .delete(calendarLinks)
      .where(ownLink(userId, id))
      .returning({ id: calendarLinks.id });
    if (removed.length === 0) throw notFound("Calendar link");
    await logAuthEventInTx(tx, "calendar_link_revoked", userId);
  });
}

/** The link behind a presented token, or null. `lastUsedAt` is refreshed at most once per throttle period. */
export async function verifyCalendarToken(
  presented: string,
  now: number = Date.now(),
): Promise<{ userId: string; showAmounts: boolean } | null> {
  if (!TOKEN.test(presented)) return null;
  const db = getDB();
  const row = await first(
    db
      .select()
      .from(calendarLinks)
      .where(eq(calendarLinks.tokenHash, hashToken(presented)))
      .limit(1),
  );
  if (!row) return null;
  const stale = new Date(now - LAST_USED_THROTTLE_MS);
  if (row.lastUsedAt === null || row.lastUsedAt.getTime() <= stale.getTime()) {
    await db
      .update(calendarLinks)
      .set({ lastUsedAt: new Date(now) })
      .where(
        and(
          eq(calendarLinks.id, row.id),
          or(
            isNull(calendarLinks.lastUsedAt),
            lt(calendarLinks.lastUsedAt, stale),
          ),
        ),
      );
  }
  return { userId: row.userId, showAmounts: row.showAmounts };
}
