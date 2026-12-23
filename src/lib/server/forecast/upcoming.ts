import { addDays } from "$lib/server/dashboard/dates";
import type { Minor } from "$lib/money";
import { DEFAULT_UPCOMING_DAYS } from "$lib/payments-types";
import {
  accountAllowed,
  isRestricted,
  type Visibility,
} from "$lib/server/ledger/visibility";
import { forecastAccounts, itemSources } from "./index";
import { assignAccounts, compareItems, type ProjectedItem } from "./projection";

/** An expected payment that has not been booked yet. Negative amount: money out. */
export interface UpcomingPayment {
  date: string;
  amount: Minor;
  currency: string;
  /** The account the payment is expected on (see `assignAccounts`); null when none can be named. */
  accountId: string | null;
  accountName: string | null;
  /** Where the item comes from: "bill", "planned" or "recurring". */
  source: string;
  label: string;
  /** The id of the bill, planned item or recurring series, by `source`. */
  ref: string | null;
}

export interface UpcomingOptions {
  /** Today, `YYYY-MM-DD`. */
  today: string;
  /** Horizon in days from today; default 90. */
  days?: number;
  /** Only payments expected on these accounts; payments without an account are left out. */
  accountIds?: readonly string[];
  /** What a restricted credential may see. A payment is only listed when its account is visible. */
  visibility?: Visibility;
  /** Only items of these sources: a credential sees what it has a scope for. */
  sources?: readonly string[];
}

function compareUpcoming(a: ProjectedItem, b: ProjectedItem): number {
  const c = compareItems(a, b);
  if (c !== 0) return c;
  if (a.source !== b.source) return a.source < b.source ? -1 : 1;
  const [ra, rb] = [a.ref ?? "", b.ref ?? ""];
  if (ra !== rb) return ra < rb ? -1 : 1;
  const [xa, xb] = [a.accountId ?? "", b.accountId ?? ""];
  return xa < xb ? -1 : xa > xb ? 1 : 0;
}

/**
 * Payments expected from today to today + `days`, soonest first, built from
 * the same item sources and account assignment as the forecast. Overdue bills
 * and past planned and recurring items that are still expected count as today
 * (as in the forecast). Items are not tied to a category, so a credential restricted to
 * categories sees none.
 */
export async function upcomingPayments(
  userId: string,
  opts: UpcomingOptions,
): Promise<UpcomingPayment[]> {
  const { today, visibility } = opts;
  if (visibility && visibility.categoryIds !== null) return [];
  const to = addDays(today, opts.days ?? DEFAULT_UPCOMING_DAYS);
  const accounts = await forecastAccounts(userId, today);
  const names = new Map(accounts.map((a) => [a.id, a.name]));
  const items = (
    await Promise.all(
      itemSources.map((source) => source(userId, today, to, accounts)),
    )
  ).flat();
  const wanted =
    opts.accountIds === undefined ? null : new Set(opts.accountIds);
  return assignAccounts(items, accounts)
    .filter(
      (i) =>
        i.date <= to &&
        (opts.sources === undefined || opts.sources.includes(i.source)) &&
        (wanted === null ||
          (i.accountId !== null && wanted.has(i.accountId))) &&
        (visibility === undefined ||
          !isRestricted(visibility) ||
          (i.accountId !== null && accountAllowed(visibility, i.accountId))),
    )
    .map((i) => (i.date < today ? { ...i, date: today } : i))
    .sort(compareUpcoming)
    .map((i) => ({
      date: i.date,
      amount: i.amount,
      currency: i.currency,
      accountId: i.accountId,
      accountName:
        i.accountId === null ? null : (names.get(i.accountId) ?? null),
      source: i.source,
      label: i.label,
      ref: i.ref ?? null,
    }));
}
