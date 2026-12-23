import { z } from "zod";
import type { Minor } from "$lib/money";
import { DEFAULT_UPCOMING_DAYS, MAX_UPCOMING_DAYS } from "$lib/payments-types";
import type { Grant } from "$lib/server/auth/grant";
import { addDays } from "$lib/server/dashboard/dates";
import { BILL_SOURCE } from "$lib/server/forecast/bills";
import { PLANNED_SOURCE } from "$lib/server/forecast/planned";
import { RECURRING_SOURCE } from "$lib/server/forecast/recurring";
import { upcomingPayments } from "$lib/server/forecast/upcoming";
import { localToday } from "$lib/server/ledger/balances";

export interface UpcomingPaymentDto {
  /** `YYYY-MM-DD`; an overdue bill counts as today. */
  date: string;
  /** Signed minor units of `currency`: outgoing is negative. */
  amount: Minor;
  currency: string;
  accountId: string | null;
  /** Only with the accounts:read permission. */
  accountName: string | null;
  /** `bill`, `planned` or `recurring`. */
  source: string;
  label: string;
  /** The id of the bill, planned item or recurring series, by `source`. */
  ref: string | null;
}

export interface UpcomingPaymentsDto {
  from: string;
  to: string;
  items: UpcomingPaymentDto[];
}

export const upcomingQuery = z.object({
  days: z
    .string()
    .regex(/^\d{1,3}$/, "Use a whole number.")
    .transform(Number)
    .pipe(
      z
        .number()
        .int()
        .min(1, "Must be at least 1.")
        .max(MAX_UPCOMING_DAYS, `Must be at most ${MAX_UPCOMING_DAYS}.`),
    )
    .optional(),
  accountId: z.string().min(1).max(64).optional(),
});
export type UpcomingQuery = z.output<typeof upcomingQuery>;

/**
 * Payments expected from today on (open bills with a due date, planned items,
 * confirmed recurring payments), soonest first. Bills are only listed with the
 * bills:read permission, recurring payments with recurring:read, account names
 * with accounts:read; the grant's account restriction narrows the list
 * (a token with one cannot hold forecast:read, so this is a second line of
 * defence).
 */
export async function listUpcomingPaymentDtos(
  userId: string,
  grant: Grant,
  query: UpcomingQuery,
  today: string = localToday(),
): Promise<UpcomingPaymentsDto> {
  const days = query.days ?? DEFAULT_UPCOMING_DAYS;
  const named = grant.scopes.includes("accounts:read");
  const sources = [
    PLANNED_SOURCE,
    ...(grant.scopes.includes("bills:read") ? [BILL_SOURCE] : []),
    ...(grant.scopes.includes("recurring:read") ? [RECURRING_SOURCE] : []),
  ];
  const items = await upcomingPayments(userId, {
    today,
    days,
    accountIds: query.accountId === undefined ? undefined : [query.accountId],
    visibility: grant,
    sources,
  });
  return {
    from: today,
    to: addDays(today, days),
    items: items.map((i) => ({
      ...i,
      accountName: named ? i.accountName : null,
    })),
  };
}
