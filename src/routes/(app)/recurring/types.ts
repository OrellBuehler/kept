import type { RecurringTotals, RecurringView } from "$lib/server/recurring";

export interface Series extends RecurringView {
  /** The last day to cancel, YYYY-MM-DD. */
  cancelBy: string | null;
  /** 0 on the last day, negative once it has passed. */
  cancelInDays: number | null;
}

export interface RecurringData {
  series: Series[];
  totals: RecurringTotals[];
  /** How many days before `cancelBy` the reminder comes. */
  cancelByDays: number;
}
