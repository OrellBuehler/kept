import { minor, type Minor } from "$lib/money";
import type { PayableBill } from "$lib/server/payment-files/payment-files";

/** How far ahead a due date still counts as "pay it now". */
export const DUE_SOON_DAYS = 30;

type Bill = Pick<
  PayableBill,
  | "id"
  | "problems"
  | "maybePaid"
  | "lastFile"
  | "overdue"
  | "dueDate"
  | "currency"
  | "remaining"
  | "documentId"
>;

const day = (date: string) => new Date(`${date}T00:00:00Z`);

export function addDays(date: string, days: number): string {
  const d = day(date);
  d.setUTCDate(d.getUTCDate() + days);
  return d.toISOString().slice(0, 10);
}

export const isWeekend = (date: string) =>
  [0, 6].includes(day(date).getUTCDay());

/** The Monday a weekend date moves to; null for a working day or no date. */
export function weekendMove(date: string): string | null {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(date) || !isWeekend(date)) return null;
  return addDays(date, day(date).getUTCDay() === 6 ? 2 : 1);
}

export function nextWorkingDay(today: string): string {
  const next = addDays(today, 1);
  return weekendMove(next) ?? next;
}

/** Bills that can go into a file, and those that lack something first. */
export function groupBills<T extends Bill>(bills: readonly T[]) {
  return {
    payable: bills.filter((b) => b.problems.length === 0),
    blocked: bills.filter((b) => b.problems.length > 0),
  };
}

export const needsOnlyAddress = (bill: Bill) =>
  bill.problems.length > 0 &&
  bill.problems.every((p) => p.code === "no_address");

/** The bills whose address can be read from their PDF. */
export const readableAddresses = (bills: readonly Bill[]) =>
  bills
    .filter((b) => needsOnlyAddress(b) && b.documentId !== null)
    .map((b) => b.id);

export function tickedByDefault(bill: Bill, today: string): boolean {
  return (
    bill.problems.length === 0 &&
    !bill.maybePaid &&
    bill.lastFile === null &&
    (bill.overdue ||
      (bill.dueDate !== null && bill.dueDate <= addDays(today, DUE_SOON_DAYS)))
  );
}

export function initialSelection(
  bills: readonly Bill[],
  preselected: readonly string[],
  today: string,
): string[] {
  if (preselected.length > 0) return [...preselected];
  return bills.filter((b) => tickedByDefault(b, today)).map((b) => b.id);
}

/** One total per currency, in the order the currencies first appear. */
export function totals(
  bills: readonly Pick<Bill, "currency" | "remaining">[],
): { currency: string; amount: Minor }[] {
  const sums = new Map<string, number>();
  for (const b of bills) {
    sums.set(b.currency, (sums.get(b.currency) ?? 0) + (b.remaining ?? 0));
  }
  return [...sums].map(([currency, sum]) => ({ currency, amount: minor(sum) }));
}

/** The currencies the bank has to convert when paying from this account. */
export function convertedCurrencies(
  bills: readonly Pick<Bill, "currency">[],
  accountCurrency: string,
): string[] {
  return [
    ...new Set(
      bills.map((b) => b.currency).filter((c) => c !== accountCurrency),
    ),
  ];
}

export function fileName(disposition: string | null, fallback: string): string {
  return /filename="([^"]+)"/.exec(disposition ?? "")?.[1] ?? fallback;
}
