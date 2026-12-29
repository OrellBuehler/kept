import type { ChannelKind } from "$lib/notification-types";
import type { listChannels } from "$lib/server/notifications/store";
import type { TriggerSettings } from "$lib/server/notifications/types";

export interface NotificationsData {
  settings: TriggerSettings & {
    cancelByEnabled: boolean;
    cancelByDays: number;
  };
  channels: Awaited<ReturnType<typeof listChannels>>;
  /** Why email cannot be used, or null when it can. */
  emailBlocked: "smtp" | "admin" | null;
  kinds: ChannelKind[];
}
