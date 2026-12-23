/** How transfers linked or unlinked by hand, balances typed by hand and CSV column mappings are undone. */
import { and, eq } from "drizzle-orm";
import type { TransferStatus } from "$lib/ledger-types";
import type { Minor } from "$lib/money";
import {
  accounts,
  balanceSnapshots,
  csvProfiles,
  first,
  transfers,
} from "$lib/server/db";
import { ledgerLock } from "$lib/server/ledger/lock";
import {
  assertUnchanged,
  conflict,
  entityHandler,
  snapshotOf,
  type Current,
  type RevertHandler,
} from "./handler";
import {
  BALANCE_FIELDS,
  CSV_PROFILE_FIELDS,
  pick,
  TRANSFER_FIELDS,
} from "./snapshots";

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

const balanceHandler: RevertHandler = {
  lock: (userId) => ledgerLock(userId),
  blocker: () => null,
  async revert({ tx, userId, entry }) {
    const own = and(
      eq(balanceSnapshots.userId, userId),
      eq(balanceSnapshots.id, entry.entityId),
    );
    const row = await first(
      tx.select().from(balanceSnapshots).where(own).limit(1),
    );
    const result = { entityId: entry.entityId, summary: entry.summary };
    if (entry.action === "snapshot.create") {
      const after = snapshotOf(entry.after, "state");
      if (!row) throw conflict("The balance no longer exists.");
      assertUnchanged(pick(row, BALANCE_FIELDS), after, "The balance");
      await tx.delete(balanceSnapshots).where(own);
      return { ...result, action: "snapshot.delete", before: after };
    }
    const before = snapshotOf(entry.before, "state");
    if (row) throw conflict("The balance exists again already.");
    const saved = {
      accountId: before.accountId as string,
      date: before.date as string,
      amount: before.amount as Minor,
      note: before.note as string | null,
    };
    const account = await first(
      tx
        .select({ currency: accounts.currency })
        .from(accounts)
        .where(
          and(eq(accounts.userId, userId), eq(accounts.id, saved.accountId)),
        )
        .limit(1),
    );
    if (!account) {
      throw conflict("The account of this balance no longer exists.");
    }
    // Older entries did not keep the currency.
    if (before.currency && before.currency !== account.currency) {
      throw conflict("The account has another currency now.");
    }
    const taken = await first(
      tx
        .select({ id: balanceSnapshots.id })
        .from(balanceSnapshots)
        .where(
          and(
            eq(balanceSnapshots.userId, userId),
            eq(balanceSnapshots.accountId, saved.accountId),
            eq(balanceSnapshots.date, saved.date),
            eq(balanceSnapshots.source, "manual"),
          ),
        )
        .limit(1),
    );
    if (taken) throw conflict("A balance is already recorded for this date.");
    await tx
      .insert(balanceSnapshots)
      .values({ ...saved, id: entry.entityId, userId, source: "manual" });
    return { ...result, action: "snapshot.create", after: saved };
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
  snapshot: balanceHandler,
  csv_profile: csvProfileHandler,
};
