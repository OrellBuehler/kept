import { and, eq } from "drizzle-orm";
import { minor, type Minor } from "$lib/money";
import { recordChange, recordUpdate } from "$lib/server/audit/record";
import { pick } from "$lib/server/audit/snapshots";
import { first, getDB, plannedItems, transaction } from "$lib/server/db";
import { getAccount } from "$lib/server/ledger/accounts";
import { LedgerError, notFound } from "$lib/server/ledger/errors";
import { parseMoneyInput } from "$lib/server/ledger/schemas";
import {
  assignAccounts,
  type ForecastAccount,
  type ProjectedItem,
} from "./projection";
import type { PlannedItemInput } from "./schemas";

export const PLANNED_SOURCE = "planned";

export interface PlannedItemView {
  id: string;
  accountId: string | null;
  date: string;
  /** Signed: positive is income, negative is an expense. */
  amount: Minor;
  currency: string;
  label: string;
}

const columns = {
  id: plannedItems.id,
  accountId: plannedItems.accountId,
  date: plannedItems.date,
  amount: plannedItems.amount,
  currency: plannedItems.currency,
  label: plannedItems.label,
};

export async function listPlannedItems(
  userId: string,
): Promise<PlannedItemView[]> {
  return await getDB()
    .select(columns)
    .from(plannedItems)
    .where(eq(plannedItems.userId, userId))
    .orderBy(plannedItems.date, plannedItems.id);
}

async function getPlannedItem(
  userId: string,
  id: string,
): Promise<PlannedItemView> {
  const row = await first(
    getDB()
      .select(columns)
      .from(plannedItems)
      .where(and(eq(plannedItems.userId, userId), eq(plannedItems.id, id)))
      .limit(1),
  );
  if (!row) throw notFound("Planned item");
  return row;
}

async function toValues(userId: string, input: PlannedItemInput) {
  let currency = input.currency;
  if (input.accountId !== null) {
    try {
      currency = (await getAccount(userId, input.accountId)).currency;
    } catch (err) {
      if (err instanceof LedgerError && err.code === "not_found") {
        throw new LedgerError("invalid", "Choose an account.", "accountId");
      }
      throw err;
    }
  }
  if (currency === null) {
    throw new LedgerError(
      "invalid",
      "Choose an account or enter a currency.",
      "currency",
    );
  }
  const parsed = parseMoneyInput(input.amount, currency);
  if (!parsed.ok) {
    throw new LedgerError("invalid", parsed.message, "amount");
  }
  const abs = Math.abs(parsed.value);
  if (abs === 0) {
    throw new LedgerError("invalid", "Amount must not be zero.", "amount");
  }
  return {
    accountId: input.accountId,
    date: input.date,
    label: input.label,
    currency,
    amount: minor(input.direction === "expense" ? -abs : abs),
  };
}

const AUDIT_FIELDS = [
  "accountId",
  "date",
  "amount",
  "currency",
  "label",
] as const;

export async function createPlannedItem(
  userId: string,
  input: PlannedItemInput,
): Promise<PlannedItemView> {
  const values = await toValues(userId, input);
  return await transaction(async (tx) => {
    const created = (
      await tx
        .insert(plannedItems)
        .values({ userId, ...values })
        .returning(columns)
    )[0]!;
    await recordChange({
      userId,
      action: "planned_item.create",
      entityId: created.id,
      summary: created.label,
      after: pick(created, AUDIT_FIELDS),
    });
    return created;
  });
}

export async function updatePlannedItem(
  userId: string,
  id: string,
  input: PlannedItemInput,
): Promise<PlannedItemView> {
  const previous = await getPlannedItem(userId, id);
  const values = await toValues(userId, input);
  return await transaction(async (tx) => {
    const updated = await tx
      .update(plannedItems)
      .set(values)
      .where(and(eq(plannedItems.userId, userId), eq(plannedItems.id, id)))
      .returning(columns);
    if (updated.length === 0) throw notFound("Planned item");
    await recordUpdate(
      {
        userId,
        action: "planned_item.update",
        entityId: id,
        summary: updated[0]!.label,
      },
      pick(previous, AUDIT_FIELDS),
      pick(updated[0]!, AUDIT_FIELDS),
      ["currency"],
    );
    return updated[0]!;
  });
}

export async function deletePlannedItem(
  userId: string,
  id: string,
): Promise<void> {
  await transaction(async (tx) => {
    const deleted = await tx
      .delete(plannedItems)
      .where(and(eq(plannedItems.userId, userId), eq(plannedItems.id, id)))
      .returning(columns);
    if (deleted.length === 0) throw notFound("Planned item");
    await recordChange({
      userId,
      action: "planned_item.delete",
      entityId: id,
      summary: deleted[0]!.label,
      before: pick(deleted[0]!, AUDIT_FIELDS),
    });
  });
}

/**
 * Whether a planned item is still expected. Once its date has passed it stays
 * so, as of today, only while the data of the account it falls on does not
 * reach that date: from then on the payment is in the balance, or it did not
 * happen. Without an account it is over with its date.
 */
export function isExpected(
  item: ProjectedItem,
  accounts: readonly ForecastAccount[],
  today: string,
): boolean {
  if (item.date >= today) return true;
  const { accountId } = assignAccounts([item], accounts)[0]!;
  const account = accounts.find((a) => a.id === accountId);
  return (
    account !== undefined &&
    (account.dataUntil === null || account.dataUntil < item.date)
  );
}

export function plannedToItems(
  planned: readonly PlannedItemView[],
): ProjectedItem[] {
  return planned.map((p) => ({
    date: p.date,
    amount: p.amount,
    currency: p.currency,
    accountId: p.accountId,
    source: PLANNED_SOURCE,
    label: p.label,
    ref: p.id,
  }));
}
