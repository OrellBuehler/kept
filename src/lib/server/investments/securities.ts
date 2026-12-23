import { ledgerLock } from "$lib/server/ledger/lock";
import { and, asc, eq } from "drizzle-orm";
import type { SecurityKind } from "$lib/investment-types";
import { recordChange, recordUpdate } from "$lib/server/audit/record";
import {
  deletedSecuritySnapshot,
  pick,
  SECURITY_FIELDS,
} from "$lib/server/audit/snapshots";
import {
  type DB,
  first,
  getDB,
  securities,
  securityPrices,
  trades,
  transaction,
} from "$lib/server/db";
import { LedgerError, notFound } from "$lib/server/ledger/errors";
import type { SecurityInput } from "./schemas";

export interface SecurityView {
  id: string;
  name: string;
  kind: SecurityKind;
  isin: string | null;
  symbol: string | null;
  currency: string;
}

type Tx = Pick<DB, "select" | "insert" | "update" | "delete">;

const columns = {
  id: securities.id,
  name: securities.name,
  kind: securities.kind,
  isin: securities.isin,
  symbol: securities.symbol,
  currency: securities.currency,
};

export async function listSecurities(userId: string): Promise<SecurityView[]> {
  return await getDB()
    .select(columns)
    .from(securities)
    .where(eq(securities.userId, userId))
    .orderBy(asc(securities.name), asc(securities.id));
}

export async function getSecurity(
  userId: string,
  id: string,
): Promise<SecurityView> {
  const row = await first(
    getDB()
      .select(columns)
      .from(securities)
      .where(and(eq(securities.userId, userId), eq(securities.id, id)))
      .limit(1),
  );
  if (!row) throw notFound("Security");
  return row;
}

export async function createSecurity(
  userId: string,
  input: SecurityInput,
): Promise<SecurityView> {
  const id = await transaction(async (tx) => {
    const created = (
      await tx
        .insert(securities)
        .values({ ...input, userId })
        .returning(columns)
    )[0]!;
    await recordChange({
      userId,
      action: "security.create",
      entityId: created.id,
      summary: created.name,
      after: pick(created, SECURITY_FIELDS),
    });
    return created.id;
  });
  return await getSecurity(userId, id);
}

/**
 * The checks and the writes share one transaction (and the ledger lock), so a
 * trade or a manual price added in between cannot slip past the currency guard.
 */
export async function updateSecurityInTx(
  tx: Tx,
  userId: string,
  id: string,
  input: SecurityInput,
): Promise<{ before: SecurityView; after: SecurityView }> {
  const current = await first(
    tx
      .select(columns)
      .from(securities)
      .where(and(eq(securities.userId, userId), eq(securities.id, id)))
      .limit(1),
  );
  if (!current) throw notFound("Security");
  const currencyChanged = input.currency !== current.currency;
  const symbolChanged = input.symbol !== current.symbol;

  if (currencyChanged) {
    const used = await first(
      tx
        .select({ id: trades.id })
        .from(trades)
        .where(and(eq(trades.userId, userId), eq(trades.securityId, id)))
        .limit(1),
    );
    if (used) {
      throw new LedgerError(
        "conflict",
        "The currency cannot change while the security has trades.",
        "currency",
      );
    }
    const manual = await first(
      tx
        .select({ id: securityPrices.id })
        .from(securityPrices)
        .where(
          and(
            eq(securityPrices.securityId, id),
            eq(securityPrices.source, "manual"),
          ),
        )
        .limit(1),
    );
    if (manual) {
      throw new LedgerError(
        "conflict",
        "The currency cannot change while the security has manual prices. Delete them first.",
        "currency",
      );
    }
  }

  const updated = (
    await tx
      .update(securities)
      .set(input)
      .where(and(eq(securities.userId, userId), eq(securities.id, id)))
      .returning(columns)
  )[0]!;
  if (currencyChanged || symbolChanged) {
    await tx
      .delete(securityPrices)
      .where(
        and(
          eq(securityPrices.securityId, id),
          eq(securityPrices.source, "provider"),
        ),
      );
  }
  return { before: current, after: updated };
}

export async function updateSecurity(
  userId: string,
  id: string,
  input: SecurityInput,
): Promise<SecurityView> {
  await transaction(
    async (tx) => {
      const { before, after } = await updateSecurityInTx(tx, userId, id, input);
      await recordUpdate(
        {
          userId,
          action: "security.update",
          entityId: id,
          summary: after.name,
        },
        pick(before, SECURITY_FIELDS),
        pick(after, SECURITY_FIELDS),
      );
    },
    { lock: ledgerLock(userId) },
  );
  return await getSecurity(userId, id);
}

/** The prices of a security that were entered by hand, oldest first. */
export async function manualPricesInTx(
  tx: Tx,
  userId: string,
  securityId: string,
) {
  return await tx
    .select({
      id: securityPrices.id,
      date: securityPrices.date,
      price: securityPrices.price,
    })
    .from(securityPrices)
    .where(
      and(
        eq(securityPrices.userId, userId),
        eq(securityPrices.securityId, securityId),
        eq(securityPrices.source, "manual"),
      ),
    )
    .orderBy(asc(securityPrices.date), asc(securityPrices.id));
}

/**
 * The checks and the delete of `deleteSecurity`; records nothing. Returns the
 * row and the manual prices that went with it.
 */
export async function deleteSecurityInTx(tx: Tx, userId: string, id: string) {
  const security = await first(
    tx
      .select()
      .from(securities)
      .where(and(eq(securities.userId, userId), eq(securities.id, id)))
      .limit(1),
  );
  if (!security) throw notFound("Security");
  const used = await first(
    tx
      .select({ id: trades.id })
      .from(trades)
      .where(and(eq(trades.userId, userId), eq(trades.securityId, id)))
      .limit(1),
  );
  if (used) {
    throw new LedgerError(
      "conflict",
      "The security cannot be deleted while it has trades.",
    );
  }
  const prices = await manualPricesInTx(tx, userId, id);
  await tx
    .delete(securities)
    .where(and(eq(securities.userId, userId), eq(securities.id, id)));
  return { security, prices };
}

/** Blocked while trades reference the security; its prices go with it. */
export async function deleteSecurity(
  userId: string,
  id: string,
): Promise<void> {
  await transaction(
    async (tx) => {
      const { security, prices } = await deleteSecurityInTx(tx, userId, id);
      await recordChange({
        userId,
        action: "security.delete",
        entityId: id,
        summary: security.name,
        before: deletedSecuritySnapshot(security, prices),
      });
    },
    { lock: ledgerLock(userId) },
  );
}
