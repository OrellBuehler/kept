/** How changes to pension certificates and the pension profile are undone. */
import { and, eq } from "drizzle-orm";
import type { Minor } from "$lib/money";
import type { EarlyRetirement } from "$lib/pension";
import { first, pensionCertificates, pensionProfiles } from "$lib/server/db";
import { ledgerLock } from "$lib/server/ledger/lock";
import {
  assertDateFreeInTx,
  findCertificateInTx,
  removeCertificateInTx,
  replaceEarlyInTx,
  requirePensionAccountInTx,
  type StoredCertificate,
} from "$lib/server/pension/certificates";
import {
  assertUnchanged,
  conflict,
  entityHandler,
  snapshotOf,
  type RevertHandler,
  type Tx,
} from "./handler";
import {
  certificateSnapshot,
  datedSummary,
  pick,
  PENSION_PROFILE_FIELDS,
} from "./snapshots";
import type { Snapshot } from "./types";

function certificateState(c: StoredCertificate) {
  const fields = certificateSnapshot(c.row, c.early);
  return {
    id: c.row.id,
    fields,
    deleted: { ...fields, createdAt: c.row.createdAt.getTime() },
    summary: datedSummary(c.accountName, c.row.asOf),
  };
}

const certificateColumns = (s: Snapshot) => ({
  accountId: s.accountId as string,
  asOf: s.asOf as string,
  savings: s.savings as Minor,
  projected: s.projected as Minor,
  interestBps: s.interestBps as number,
  yearlyPension: (s.yearlyPension ?? null) as Minor | null,
  maxBuyIn: (s.maxBuyIn ?? null) as Minor | null,
  homeWithdrawal: (s.homeWithdrawal ?? null) as Minor | null,
});

/** The account must still take certificates, and have none of that date. */
async function assertPlace(
  tx: Tx,
  userId: string,
  columns: { accountId: string; asOf: string },
  exceptId: string | null,
) {
  await requirePensionAccountInTx(tx, userId, columns.accountId);
  await assertDateFreeInTx(
    tx,
    userId,
    columns.accountId,
    columns.asOf,
    exceptId,
  );
}

const certificateHandler = entityHandler<ReturnType<typeof certificateState>>({
  what: "The pension certificate",
  async find({ tx, userId, entry }) {
    const found = await findCertificateInTx(tx, userId, entry.entityId);
    return found && certificateState(found);
  },
  async remove({ tx, userId }, current) {
    await removeCertificateInTx(tx, userId, current.id);
  },
  async update({ tx, userId }, current, values) {
    const next = { ...current.fields, ...values };
    const columns = certificateColumns(next);
    await assertPlace(tx, userId, columns, current.id);
    await tx
      .update(pensionCertificates)
      .set(columns)
      .where(
        and(
          eq(pensionCertificates.userId, userId),
          eq(pensionCertificates.id, current.id),
        ),
      );
    if ("early" in values) {
      await replaceEarlyInTx(
        tx,
        userId,
        current.id,
        next.early as EarlyRetirement[],
      );
    }
    return certificateState(
      (await findCertificateInTx(tx, userId, current.id))!,
    );
  },
  async restore({ tx, userId, entry }, saved) {
    const columns = certificateColumns(saved);
    await assertPlace(tx, userId, columns, null);
    await tx.insert(pensionCertificates).values({
      ...columns,
      id: entry.entityId,
      userId,
      createdAt: new Date(saved.createdAt as number),
    });
    await replaceEarlyInTx(
      tx,
      userId,
      entry.entityId,
      saved.early as EarlyRetirement[],
    );
    return certificateState(
      (await findCertificateInTx(tx, userId, entry.entityId))!,
    );
  },
});

const profileHandler: RevertHandler = {
  lock: (userId) => ledgerLock(userId),
  blocker: () => null,
  async revert({ tx, userId, entry }) {
    const before = snapshotOf(entry.before, "state");
    const after = snapshotOf(entry.after, "state");
    const own = eq(pensionProfiles.userId, userId);
    const current = await first(
      tx.select().from(pensionProfiles).where(own).limit(1),
    );
    if (!current) throw conflict("The pension details no longer exist.");
    assertUnchanged(
      pick(current, PENSION_PROFILE_FIELDS),
      after,
      "The pension details",
    );
    await tx.update(pensionProfiles).set(before).where(own);
    return {
      action: "pension_profile.update",
      entityId: entry.entityId,
      summary: entry.summary,
      before: after,
      after: before,
    };
  },
};

export const pensionHandlers: Readonly<Record<string, RevertHandler>> = {
  pension_certificate: certificateHandler,
  pension_profile: profileHandler,
};
