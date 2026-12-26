import { and, eq } from "drizzle-orm";
import { minor } from "$lib/money";
import { isGoalAccountType } from "$lib/savings-goals";
import { accounts, first, savingsGoals } from "$lib/server/db";
import { assertGoalRoom, findGoal } from "$lib/server/goals/goals";
import {
  asConflict,
  conflict,
  entityHandler,
  type Current,
  type RevertContext,
  type RevertHandler,
} from "./handler";
import { savingsGoalState } from "./snapshots";
import type { Snapshot } from "./types";

async function findState({ tx, userId, entry }: RevertContext) {
  const found = await findGoal(tx, userId, entry.entityId);
  if (!found) return undefined;
  const fields = savingsGoalState(found.goal, found.currency);
  return {
    fields,
    deleted: {
      ...fields,
      seq: found.goal.seq,
      createdAt: found.goal.createdAt.getTime(),
    },
    summary: found.goal.name,
  };
}

/** The saved values as columns, on an account that can still take them. */
async function columns({ tx, userId }: RevertContext, saved: Snapshot) {
  const account = await first(
    tx
      .select({ type: accounts.type, currency: accounts.currency })
      .from(accounts)
      .where(
        and(
          eq(accounts.userId, userId),
          eq(accounts.id, saved.accountId as string),
        ),
      )
      .limit(1),
  );
  if (!account) throw conflict("The account of this goal no longer exists.");
  if (account.currency !== saved.currency) {
    throw conflict("The account has another currency now.");
  }
  if (!isGoalAccountType(account.type)) {
    throw conflict("The account can no longer have a savings goal.");
  }
  return {
    accountId: saved.accountId as string,
    name: saved.name as string,
    target: minor(saved.target as number),
    targetDate: saved.targetDate as string | null,
  };
}

const goalHandler = entityHandler<Current>({
  what: "The savings goal",
  find: findState,
  async remove({ tx, userId, entry }) {
    await tx
      .delete(savingsGoals)
      .where(
        and(
          eq(savingsGoals.userId, userId),
          eq(savingsGoals.id, entry.entityId),
        ),
      );
  },
  async update(ctx, current, values) {
    const { tx, userId, entry } = ctx;
    await tx
      .update(savingsGoals)
      .set(await columns(ctx, { ...current.fields, ...values }))
      .where(
        and(
          eq(savingsGoals.userId, userId),
          eq(savingsGoals.id, entry.entityId),
        ),
      );
    return (await findState(ctx))!;
  },
  async restore(ctx, saved) {
    const { tx, userId, entry } = ctx;
    const values = await columns(ctx, saved);
    await asConflict(() => assertGoalRoom(tx, userId));
    await tx.insert(savingsGoals).values({
      ...values,
      id: entry.entityId,
      userId,
      seq: saved.seq as number,
      createdAt: new Date(saved.createdAt as number),
    });
    return (await findState(ctx))!;
  },
});

export const goalHandlers: Readonly<Record<string, RevertHandler>> = {
  savings_goal: goalHandler,
};
