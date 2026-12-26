import { and, asc, count, eq } from "drizzle-orm";
import { FULL_SHARE_BPS, minor, type Minor } from "$lib/money";
import {
  compareGoals,
  goalProgress,
  isGoalAccountType,
  MAX_SAVINGS_GOALS,
  type GoalProgress,
} from "$lib/savings-goals";
import { recordChange, recordUpdate } from "$lib/server/audit/record";
import { savingsGoalState } from "$lib/server/audit/snapshots";
import {
  accounts,
  first,
  getDB,
  savingsGoals,
  transaction,
  type DB,
} from "$lib/server/db";
import { currentValues, localToday } from "$lib/server/ledger/balances";
import { LedgerError, notFound } from "$lib/server/ledger/errors";
import { ledgerLock } from "$lib/server/ledger/lock";
import { parseMoneyInput } from "$lib/server/ledger/schemas";
import type { GoalFormInput } from "./schemas";

export interface SavingsGoalView extends GoalProgress {
  id: string;
  name: string;
  accountId: string;
  accountName: string;
  accountArchived: boolean;
  currency: string;
  target: Minor;
  targetDate: string | null;
}

/** An account a goal can be put on. */
export interface GoalAccount {
  id: string;
  name: string;
  currency: string;
  /** Balance including holdings, at 100%. */
  value: Minor;
  /** What no goal claims yet. */
  free: Minor;
  /** Owned with someone else: the goal still counts the whole balance. */
  joint: boolean;
}

export interface GoalsOverview {
  /** Open and overdue first, reached last; each by target date, then age. */
  goals: SavingsGoalView[];
  accounts: GoalAccount[];
}

export async function goalsOverview(
  userId: string,
  today: string = localToday(),
): Promise<GoalsOverview> {
  const accountRows = await getDB()
    .select({
      id: accounts.id,
      name: accounts.name,
      type: accounts.type,
      currency: accounts.currency,
      archived: accounts.archived,
      openingBalance: accounts.openingBalance,
      openingDate: accounts.openingDate,
      tradesMoveCash: accounts.tradesMoveCash,
      shareBps: accounts.shareBps,
    })
    .from(accounts)
    .where(eq(accounts.userId, userId))
    .orderBy(asc(accounts.sortOrder), asc(accounts.name), asc(accounts.id));
  const rows = await getDB()
    .select()
    .from(savingsGoals)
    .where(eq(savingsGoals.userId, userId))
    .orderBy(asc(savingsGoals.seq), asc(savingsGoals.id));
  const values = await currentValues(userId, accountRows, today);
  const balances = new Map([...values].map(([id, v]) => [id, v.total]));
  const progress = goalProgress(rows, balances, today);
  const byId = new Map(accountRows.map((a) => [a.id, a]));

  const goals = rows
    .sort(
      (a, b) =>
        Number(progress.get(a.id)!.status === "reached") -
          Number(progress.get(b.id)!.status === "reached") ||
        compareGoals(a, b),
    )
    .flatMap((g): SavingsGoalView[] => {
      const account = byId.get(g.accountId);
      // Deleted between the two reads: the goal is gone with it.
      if (!account) return [];
      return [
        {
          id: g.id,
          name: g.name,
          accountId: g.accountId,
          accountName: account.name,
          accountArchived: account.archived,
          currency: account.currency,
          target: g.target,
          targetDate: g.targetDate,
          ...progress.get(g.id)!,
        },
      ];
    });

  const claimed = new Map<string, number>();
  for (const g of goals) {
    claimed.set(g.accountId, (claimed.get(g.accountId) ?? 0) + g.saved);
  }
  return {
    goals,
    accounts: accountRows
      .filter((a) => !a.archived && isGoalAccountType(a.type))
      .map((a) => {
        const value = balances.get(a.id)!;
        return {
          id: a.id,
          name: a.name,
          currency: a.currency,
          value,
          free: minor(Math.max(0, value) - (claimed.get(a.id) ?? 0)),
          joint: a.shareBps < FULL_SHARE_BPS,
        };
      }),
  };
}

export async function listGoals(
  userId: string,
  today: string = localToday(),
): Promise<SavingsGoalView[]> {
  return (await goalsOverview(userId, today)).goals;
}

type Tx = Pick<DB, "select">;

export async function accountHasGoals(
  userId: string,
  accountId: string,
): Promise<boolean> {
  const goal = await first(
    getDB()
      .select({ id: savingsGoals.id })
      .from(savingsGoals)
      .where(
        and(
          eq(savingsGoals.userId, userId),
          eq(savingsGoals.accountId, accountId),
        ),
      )
      .limit(1),
  );
  return goal !== undefined;
}

async function goalAccount(tx: Tx, userId: string, id: string) {
  const account = await first(
    tx
      .select({
        type: accounts.type,
        currency: accounts.currency,
        archived: accounts.archived,
      })
      .from(accounts)
      .where(and(eq(accounts.userId, userId), eq(accounts.id, id)))
      .limit(1),
  );
  if (!account) {
    throw new LedgerError("invalid", "Choose an account.", "accountId");
  }
  return account;
}

function assertEligible(account: Awaited<ReturnType<typeof goalAccount>>) {
  if (account.archived) {
    throw new LedgerError("invalid", "This account is archived.", "accountId");
  }
  if (!isGoalAccountType(account.type)) {
    throw new LedgerError(
      "invalid",
      "Choose an account that holds money.",
      "accountId",
    );
  }
}

function parseTarget(value: string, currency: string): Minor {
  const parsed = parseMoneyInput(value, currency);
  if (!parsed.ok) {
    throw new LedgerError("invalid", parsed.message, "target");
  }
  if (parsed.value <= 0) {
    throw new LedgerError(
      "invalid",
      "Amount must be more than zero.",
      "target",
    );
  }
  return parsed.value;
}

function assertNotPast(date: string | null, today: string) {
  if (date !== null && date < today) {
    throw new LedgerError("invalid", "The date is in the past.", "targetDate");
  }
}

export async function assertGoalRoom(tx: Tx, userId: string): Promise<void> {
  const row = await first(
    tx
      .select({ n: count() })
      .from(savingsGoals)
      .where(eq(savingsGoals.userId, userId)),
  );
  if (row!.n >= MAX_SAVINGS_GOALS) {
    throw new LedgerError(
      "conflict",
      `You can have at most ${MAX_SAVINGS_GOALS} savings goals.`,
    );
  }
}

export async function createGoal(
  userId: string,
  input: GoalFormInput,
  today: string = localToday(),
): Promise<{ id: string }> {
  return await transaction(
    async (tx) => {
      const account = await goalAccount(tx, userId, input.accountId);
      assertEligible(account);
      const target = parseTarget(input.target, account.currency);
      assertNotPast(input.targetDate, today);
      await assertGoalRoom(tx, userId);
      const created = (await first(
        tx
          .insert(savingsGoals)
          .values({
            userId,
            accountId: input.accountId,
            name: input.name,
            target,
            targetDate: input.targetDate,
          })
          .returning(),
      ))!;
      await recordChange({
        userId,
        action: "savings_goal.create",
        entityId: created.id,
        summary: created.name,
        after: savingsGoalState(created, account.currency),
      });
      return { id: created.id };
    },
    { lock: ledgerLock(userId) },
  );
}

export async function findGoal(tx: Tx, userId: string, id: string) {
  return await first(
    tx
      .select({ goal: savingsGoals, currency: accounts.currency })
      .from(savingsGoals)
      .innerJoin(accounts, eq(accounts.id, savingsGoals.accountId))
      .where(
        and(
          eq(savingsGoals.userId, userId),
          eq(accounts.userId, userId),
          eq(savingsGoals.id, id),
        ),
      )
      .limit(1),
  );
}

export async function updateGoal(
  userId: string,
  id: string,
  input: GoalFormInput,
  today: string = localToday(),
): Promise<void> {
  await transaction(
    async (tx) => {
      const current = await findGoal(tx, userId, id);
      if (!current) throw notFound("Savings goal");
      const account = await goalAccount(tx, userId, input.accountId);
      // A goal whose account was archived since can still be edited where it is.
      if (input.accountId !== current.goal.accountId) assertEligible(account);
      const target = parseTarget(input.target, account.currency);
      if (input.targetDate !== current.goal.targetDate) {
        assertNotPast(input.targetDate, today);
      }
      const updated = (await first(
        tx
          .update(savingsGoals)
          .set({
            accountId: input.accountId,
            name: input.name,
            target,
            targetDate: input.targetDate,
          })
          .where(and(eq(savingsGoals.userId, userId), eq(savingsGoals.id, id)))
          .returning(),
      ))!;
      await recordUpdate(
        {
          userId,
          action: "savings_goal.update",
          entityId: id,
          summary: updated.name,
        },
        savingsGoalState(current.goal, current.currency),
        savingsGoalState(updated, account.currency),
        ["currency"],
      );
    },
    { lock: ledgerLock(userId) },
  );
}

async function deleteGoalInTx(
  tx: Pick<DB, "delete">,
  userId: string,
  goal: typeof savingsGoals.$inferSelect,
  currency: string,
): Promise<void> {
  await tx
    .delete(savingsGoals)
    .where(and(eq(savingsGoals.userId, userId), eq(savingsGoals.id, goal.id)));
  await recordChange({
    userId,
    action: "savings_goal.delete",
    entityId: goal.id,
    summary: goal.name,
    before: {
      ...savingsGoalState(goal, currency),
      seq: goal.seq,
      createdAt: goal.createdAt.getTime(),
    },
  });
}

export async function deleteGoal(userId: string, id: string): Promise<void> {
  await transaction(
    async (tx) => {
      const current = await findGoal(tx, userId, id);
      if (!current) throw notFound("Savings goal");
      await deleteGoalInTx(tx, userId, current.goal, current.currency);
    },
    { lock: ledgerLock(userId) },
  );
}

/** The foreign key would remove them too, but without a trace in the change log. */
export async function deleteGoalsOfAccountInTx(
  tx: Pick<DB, "select" | "delete">,
  userId: string,
  accountId: string,
): Promise<void> {
  const rows = await tx
    .select({ goal: savingsGoals, currency: accounts.currency })
    .from(savingsGoals)
    .innerJoin(accounts, eq(accounts.id, savingsGoals.accountId))
    .where(
      and(
        eq(savingsGoals.userId, userId),
        eq(savingsGoals.accountId, accountId),
      ),
    )
    .orderBy(asc(savingsGoals.seq), asc(savingsGoals.id));
  for (const { goal, currency } of rows) {
    await deleteGoalInTx(tx, userId, goal, currency);
  }
}
