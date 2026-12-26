/** Savings goals: which accounts can hold one, and how far each goal is. Client-safe. */
import { isSpendingAccount, type AccountType } from "$lib/ledger-types";
import { minor, type Minor } from "$lib/money";

export const MAX_SAVINGS_GOALS = 50;

export const isGoalAccountType = (type: AccountType): boolean =>
  type !== "credit_card" && isSpendingAccount(type);

export type GoalStatus = "open" | "reached" | "overdue";

export interface GoalInput {
  id: string;
  accountId: string;
  target: Minor;
  targetDate: string | null;
  seq: number;
}

export interface GoalProgress {
  saved: Minor;
  remaining: Minor;
  /** Whole percent, rounded down: 100 only when reached. */
  percent: number;
  status: GoalStatus;
  /** Null without a date, and when reached or overdue. */
  monthsLeft: number | null;
  /** What to put aside each month to be on time; null like `monthsLeft`. */
  monthly: Minor | null;
}

/** By target date (none last), then the order they were added. */
export function compareGoals(a: GoalInput, b: GoalInput): number {
  if (a.targetDate !== b.targetDate) {
    if (a.targetDate === null) return 1;
    if (b.targetDate === null) return -1;
    return a.targetDate < b.targetDate ? -1 : 1;
  }
  return a.seq - b.seq || a.id.localeCompare(b.id);
}

/** Whole months from `today` until `date`, at least 1. A month's last day completes a month. */
export function monthsUntil(today: string, date: string): number {
  const [y1, m1, d1] = today.split("-").map(Number) as [number, number, number];
  const [y2, m2, d2] = date.split("-").map(Number) as [number, number, number];
  const monthEnd = new Date(Date.UTC(y2, m2, 0)).getUTCDate();
  const months =
    (y2 - y1) * 12 + (m2 - m1) - (d2 < d1 && d2 < monthEnd ? 1 : 0);
  return Math.max(months, 1);
}

/**
 * The goals of one account share its balance: they are filled in the order of
 * `compareGoals`, each up to its target, so nothing is counted twice.
 */
export function goalProgress(
  goals: readonly GoalInput[],
  balances: ReadonlyMap<string, Minor>,
  today: string,
): Map<string, GoalProgress> {
  const left = new Map<string, number>();
  const out = new Map<string, GoalProgress>();
  for (const goal of [...goals].sort(compareGoals)) {
    const available =
      left.get(goal.accountId) ??
      Math.max(0, balances.get(goal.accountId) ?? 0);
    const saved = Math.min(goal.target, available);
    left.set(goal.accountId, available - saved);
    const remaining = goal.target - saved;
    const status: GoalStatus =
      remaining === 0
        ? "reached"
        : goal.targetDate !== null && goal.targetDate < today
          ? "overdue"
          : "open";
    const monthsLeft =
      status === "open" && goal.targetDate !== null
        ? monthsUntil(today, goal.targetDate)
        : null;
    out.set(goal.id, {
      saved: minor(saved),
      remaining: minor(remaining),
      percent: Number((BigInt(saved) * 100n) / BigInt(goal.target)),
      status,
      monthsLeft,
      monthly:
        monthsLeft === null
          ? null
          : minor(
              Number(
                (BigInt(remaining) + BigInt(monthsLeft) - 1n) /
                  BigInt(monthsLeft),
              ),
            ),
    });
  }
  return out;
}
