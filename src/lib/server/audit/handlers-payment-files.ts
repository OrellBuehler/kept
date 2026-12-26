import { and, asc, eq, inArray } from "drizzle-orm";
import type { Minor } from "$lib/money";
import {
  accounts,
  bills,
  first,
  paymentFileItems,
  paymentFiles,
} from "$lib/server/db";
import { billsLock } from "$lib/server/bills/bills";
import {
  conflict,
  entityHandler,
  type Current,
  type RevertContext,
  type RevertHandler,
  type Tx,
} from "./handler";
import { paymentFileSnapshot } from "./snapshots";

export interface SavedFileItem {
  id: string;
  billId: string;
  amount: Minor;
  currency: string;
  executionDate: string;
  endToEndId: string;
}

const own = (userId: string, id: string) =>
  and(eq(paymentFiles.userId, userId), eq(paymentFiles.id, id));

async function load(
  tx: Tx,
  userId: string,
  id: string,
): Promise<Current | undefined> {
  const file = await first(
    tx.select().from(paymentFiles).where(own(userId, id)).limit(1),
  );
  if (!file) return undefined;
  const items = await tx
    .select()
    .from(paymentFileItems)
    .where(
      and(
        eq(paymentFileItems.userId, userId),
        eq(paymentFileItems.paymentFileId, id),
      ),
    )
    .orderBy(asc(paymentFileItems.id));
  const account = await first(
    tx
      .select({ name: accounts.name })
      .from(accounts)
      .where(and(eq(accounts.userId, userId), eq(accounts.id, file.accountId)))
      .limit(1),
  );
  const snapshot = paymentFileSnapshot(file, items);
  return { fields: snapshot, deleted: snapshot, summary: account?.name ?? "" };
}

const paymentFileEntity = entityHandler<Current>({
  what: "The payment file",
  find: ({ tx, userId, entry }) => load(tx, userId, entry.entityId),
  async remove({ tx, userId, entry }) {
    await tx.delete(paymentFiles).where(own(userId, entry.entityId));
  },
  update() {
    throw conflict("A payment file cannot be edited.");
  },
  async restore({ tx, userId, entry, warnings }: RevertContext, saved) {
    const account = await first(
      tx
        .select({ id: accounts.id })
        .from(accounts)
        .where(
          and(
            eq(accounts.userId, userId),
            eq(accounts.id, saved.accountId as string),
          ),
        )
        .limit(1),
    );
    if (!account) throw conflict("The account of the file no longer exists.");
    const items = saved.items as SavedFileItem[];
    const left = new Set(
      (
        await tx
          .select({ id: bills.id })
          .from(bills)
          .where(
            and(
              eq(bills.userId, userId),
              inArray(
                bills.id,
                items.map((i) => i.billId),
              ),
            ),
          )
      ).map((b) => b.id),
    );
    const kept = items.filter((i) => left.has(i.billId));
    if (kept.length < items.length) {
      warnings.push("Some bills of this file have been deleted since.");
    }
    await tx.insert(paymentFiles).values({
      id: entry.entityId,
      userId,
      accountId: account.id,
      messageId: saved.messageId as string,
      executionDate: (saved.executionDate ?? null) as string | null,
      debtorName: saved.debtorName as string,
      count: saved.count as number,
      createdAt: new Date(saved.createdAt as number),
    });
    if (kept.length > 0) {
      await tx
        .insert(paymentFileItems)
        .values(
          kept.map((i) => ({ ...i, userId, paymentFileId: entry.entityId })),
        );
    }
    return (await load(tx, userId, entry.entityId))!;
  },
});

export const paymentFileHandlers: Record<string, RevertHandler> = {
  payment_file: {
    ...paymentFileEntity,
    lock: (userId) => billsLock(userId).lock,
  },
};
