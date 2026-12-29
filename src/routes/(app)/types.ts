import type { CancelDeadline } from "$lib/recurring-types";
import type { Dashboard } from "$lib/server/dashboard";
import type { negativeBalanceAlerts } from "$lib/server/forecast";
import type { listNeedsAmount } from "$lib/server/transfers/manual";

export interface DashboardData {
  today: string;
  forecastAlerts: Awaited<ReturnType<typeof negativeBalanceAlerts>>;
  /** FX transfers waiting for the received amount. */
  needsAmount: Awaited<ReturnType<typeof listNeedsAmount>>;
  /** Missing on the old server. */
  cancelDeadlines?: CancelDeadline[];
  dashboard: Dashboard;
}
