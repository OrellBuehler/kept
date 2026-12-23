import { eq } from "drizzle-orm";
import { first, notificationSettings } from "$lib/server/db";
import { SETTING_FIELDS, settingsLock } from "$lib/server/notifications/store";
import {
  assertUnchanged,
  conflict,
  snapshotOf,
  type RevertHandler,
} from "./handler";
import { pick } from "./snapshots";

/** Notification channels have no handler: the log holds nothing to restore them from. */
export const notificationHandlers: Readonly<Record<string, RevertHandler>> = {
  notification_setting: {
    lock: (userId) => settingsLock(userId),
    blocker: () => null,
    async revert({ tx, userId, entry }) {
      const before = snapshotOf(entry.before, "state");
      const after = snapshotOf(entry.after, "state");
      const own = eq(notificationSettings.userId, userId);
      const current = await first(
        tx.select().from(notificationSettings).where(own).limit(1),
      );
      if (!current)
        throw conflict("The notification settings no longer exist.");
      assertUnchanged(
        pick(current, SETTING_FIELDS),
        after,
        "The notification settings",
      );
      await tx.update(notificationSettings).set(before).where(own);
      return {
        action: "notification_setting.update",
        entityId: entry.entityId,
        summary: entry.summary,
        before: after,
        after: before,
      };
    },
  },
};
