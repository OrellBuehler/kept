/** How transfers linked or unlinked by hand, and CSV column mappings, are undone. */
import { and, eq } from "drizzle-orm";
import type { TransferStatus } from "$lib/ledger-types";
import { csvProfiles, first, transfers } from "$lib/server/db";
import { ledgerLock } from "$lib/server/ledger/lock";
import {
  assertUnchanged,
  conflict,
  entityHandler,
  snapshotOf,
  type Current,
  type RevertHandler,
} from "./handler";
import { CSV_PROFILE_FIELDS, pick, TRANSFER_FIELDS } from "./snapshots";

const transferHandler: RevertHandler = {
  lock: (userId) => ledgerLock(userId),
  blocker: (entry) =>
    entry.action === "transfer.delete" &&
    entry.before?.method === "mirrored" &&
    entry.before.status === "linked"
      ? "The copied payment was deleted with this link, so the link cannot be restored."
      : null,
  async revert({ tx, userId, entry }) {
    const row = await first(
      tx
        .select()
        .from(transfers)
        .where(
          and(eq(transfers.userId, userId), eq(transfers.id, entry.entityId)),
        )
        .limit(1),
    );
    if (!row) throw conflict("The transfer no longer exists.");
    const setStatus = (status: TransferStatus) =>
      tx.update(transfers).set({ status }).where(eq(transfers.id, row.id));
    const current = pick(row, TRANSFER_FIELDS);
    const result = { entityId: row.id, summary: entry.summary };
    if (entry.action === "transfer.create") {
      const after = snapshotOf(entry.after, "state");
      assertUnchanged(current, after, "The transfer");
      // Dismissed, like unlinking it: the pair is not linked again by itself.
      await setStatus("dismissed");
      return { ...result, action: "transfer.delete", before: after };
    }
    const before = snapshotOf(entry.before, "state");
    assertUnchanged(
      current,
      { ...before, status: "dismissed" },
      "The transfer",
    );
    await setStatus(before.status as TransferStatus);
    return { ...result, action: "transfer.create", after: before };
  },
};

const csvProfileState = (row: typeof csvProfiles.$inferSelect) => {
  const fields = pick(row, CSV_PROFILE_FIELDS);
  return { id: row.id, fields, deleted: fields, summary: row.name };
};

const ownProfile = (userId: string, id: string) =>
  and(eq(csvProfiles.userId, userId), eq(csvProfiles.id, id));

const csvProfileHandler = entityHandler<
  Current & ReturnType<typeof csvProfileState>
>({
  what: "The CSV column mapping",
  async find({ tx, userId, entry }) {
    const row = await first(
      tx
        .select()
        .from(csvProfiles)
        .where(ownProfile(userId, entry.entityId))
        .limit(1),
    );
    return row && csvProfileState(row);
  },
  async remove({ tx, userId }, current) {
    await tx.delete(csvProfiles).where(ownProfile(userId, current.id));
  },
  async update({ tx, userId }, current, values) {
    const row = await first(
      tx
        .update(csvProfiles)
        .set(values as Partial<typeof csvProfiles.$inferInsert>)
        .where(ownProfile(userId, current.id))
        .returning(),
    );
    return csvProfileState(row!);
  },
  async restore({ tx, userId, entry }, saved) {
    const row = await first(
      tx
        .insert(csvProfiles)
        .values({
          ...(saved as { accountId: string; name: string; profile: string }),
          id: entry.entityId,
          userId,
        })
        .returning(),
    );
    return csvProfileState(row!);
  },
});

export const ledgerHandlers: Record<string, RevertHandler> = {
  transfer: transferHandler,
  csv_profile: csvProfileHandler,
};
