import { and, desc, eq } from "drizzle-orm";
import {
  LOAN_ACCOUNT_TYPES,
  type AccountType,
  type RowSource,
} from "$lib/ledger-types";
import { minor, type Minor } from "$lib/money";
import {
  accounts,
  balanceSnapshots,
  first,
  getDB,
  isUniqueViolation,
  transaction,
  type DB,
} from "$lib/server/db";
import { recordChange } from "$lib/server/audit/record";
import { BALANCE_FIELDS, pick } from "$lib/server/audit/snapshots";
import { ledgerLock } from "./lock";
import { LedgerError, notFound } from "./errors";
import type { SnapshotInput } from "./schemas";

export interface SnapshotView {
  id: string;
  accountId: string;
  importId: string | null;
  source: RowSource;
  /** End-of-day balance on this date. */
  date: string;
  amount: Minor;
  note: string | null;
}

const columns = {
  id: balanceSnapshots.id,
  accountId: balanceSnapshots.accountId,
  importId: balanceSnapshots.importId,
  source: balanceSnapshots.source,
  date: balanceSnapshots.date,
  amount: balanceSnapshots.amount,
  note: balanceSnapshots.note,
};

/**
 * What a balance typed by hand is stored as: for a mortgage or loan it is what
 * is owed, with or without a sign. Imported statements keep the file's sign.
 */
export function enteredBalance(type: AccountType, amount: Minor): Minor {
  return LOAN_ACCOUNT_TYPES.includes(type) && amount > 0
    ? minor(-amount)
    : amount;
}

async function assertAccount(
  userId: string,
  accountId: string,
  conn: Pick<DB, "select"> = getDB(),
) {
  const found = await first(
    conn
      .select({ type: accounts.type, currency: accounts.currency })
      .from(accounts)
      .where(and(eq(accounts.userId, userId), eq(accounts.id, accountId)))
      .limit(1),
  );
  if (!found) throw notFound("Account");
  return found;
}

/** Newest first. */
export async function listSnapshots(
  userId: string,
  accountId: string,
): Promise<SnapshotView[]> {
  await assertAccount(userId, accountId);
  return await getDB()
    .select(columns)
    .from(balanceSnapshots)
    .where(
      and(
        eq(balanceSnapshots.userId, userId),
        eq(balanceSnapshots.accountId, accountId),
      ),
    )
    .orderBy(desc(balanceSnapshots.date), desc(balanceSnapshots.source));
}

export async function getSnapshot(
  userId: string,
  id: string,
): Promise<SnapshotView> {
  const row = await first(
    getDB()
      .select(columns)
      .from(balanceSnapshots)
      .where(
        and(eq(balanceSnapshots.userId, userId), eq(balanceSnapshots.id, id)),
      )
      .limit(1),
  );
  if (!row) throw notFound("Balance");
  return row;
}

/*
 * Note for the import flow: imported snapshots must be upserted on
 * (accountId, date, source="import"); this helper only creates manual ones and
 * rejects a second manual snapshot for the same date.
 */
export async function createSnapshot(
  userId: string,
  accountId: string,
  input: SnapshotInput,
): Promise<SnapshotView> {
  let row: { id: string };
  try {
    // A balance pins the account's currency, so it is added under the ledger
    // lock that a currency change and deleting the account also take.
    // The unique index on (account, date, source) rejects a second manual balance for the date.
    row = await transaction(
      async (tx) => {
        const account = await assertAccount(userId, accountId, tx);
        const created = (
          await tx
            .insert(balanceSnapshots)
            .values({
              ...input,
              amount: enteredBalance(account.type, input.amount),
              userId,
              accountId,
              source: "manual",
            })
            .returning(columns)
        )[0]!;
        await recordChange({
          userId,
          action: "snapshot.create",
          entityId: created.id,
          after: pick(created, BALANCE_FIELDS),
        });
        return created;
      },
      { lock: ledgerLock(userId) },
    );
  } catch (err) {
    if (isUniqueViolation(err)) {
      throw new LedgerError(
        "conflict",
        "A balance is already recorded for this date.",
        "date",
      );
    }
    throw err;
  }
  return await getSnapshot(userId, row.id);
}

/** Manual balances only; imported ones go away with their import. */
export async function deleteSnapshot(
  userId: string,
  id: string,
): Promise<void> {
  const current = await getSnapshot(userId, id);
  if (current.source !== "manual") {
    throw new LedgerError(
      "conflict",
      "Imported balances cannot be deleted. Delete the import instead.",
    );
  }
  await transaction(async (tx) => {
    const deleted = await tx
      .delete(balanceSnapshots)
      .where(
        and(eq(balanceSnapshots.userId, userId), eq(balanceSnapshots.id, id)),
      )
      .returning({ id: balanceSnapshots.id });
    if (deleted.length > 0) {
      const { currency } = await assertAccount(userId, current.accountId, tx);
      await recordChange({
        userId,
        action: "snapshot.delete",
        entityId: id,
        // The currency, so that an undo never restores the amount into another one.
        before: { ...pick(current, BALANCE_FIELDS), currency },
      });
    }
  });
}
