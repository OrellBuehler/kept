import { formatAmount } from "$lib/money";
import { todayLocal } from "$lib/server/bills/dates";
import {
  billViews,
  openDueBills,
  type DueBill,
} from "$lib/server/bills/status";
import { billUrl } from "$lib/server/external-api/urls";
import { getPreferences } from "$lib/server/preferences";
import { buildCalendar, type CalendarEvent } from "./ical";

export interface FeedOptions {
  userId: string;
  showAmounts: boolean;
  /** Public origin of this instance, for the links to bills. */
  origin: string;
}

function toEvent(
  bill: DueBill,
  origin: string,
  amount: string | null,
): CalendarEvent {
  const url = billUrl(origin, bill.id);
  const title = `Pay ${bill.creditorName?.trim() || "a bill"}`;
  return {
    uid: `bill-${bill.id}@kept`,
    updatedAt: bill.updatedAt,
    date: bill.dueDate,
    summary: amount === null ? title : `${title} · ${amount}`,
    // Never the IBAN or payment reference: calendars are copied to third parties.
    description: [
      ...(bill.invoiceNumber ? [`Invoice number: ${bill.invoiceNumber}`] : []),
      `Open in Kept: ${url}`,
    ].join("\n"),
    url,
  };
}

/** The calendar of one user's bills that are still to pay. */
export async function calendarFeed({
  userId,
  showAmounts,
  origin,
}: FeedOptions): Promise<string> {
  const [views, { locale }] = await Promise.all([
    billViews(userId, { today: todayLocal() }),
    getPreferences(userId),
  ]);
  return buildCalendar(
    "Kept",
    openDueBills(views).map((bill) =>
      toEvent(
        bill,
        origin,
        showAmounts && bill.remaining !== null
          ? formatAmount(bill.remaining, bill.currency, locale)
          : null,
      ),
    ),
  );
}
