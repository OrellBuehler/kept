import { isDeepStrictEqual } from "node:util";
import { and, asc, eq, ne } from "drizzle-orm";
import { CHANNEL_LABELS, type ChannelKind } from "$lib/notification-types";
import { recordChange, recordUpdate } from "$lib/server/audit/record";
import { pick } from "$lib/server/audit/snapshots";
import {
  SecretUnreadableError,
  decryptSecret,
  encryptSecret,
} from "$lib/server/crypto";
import {
  first,
  getDB,
  notificationChannels,
  notificationSettings,
  notificationsSent,
  transaction,
  users,
} from "$lib/server/db";
import type { EmailConfig } from "./channels/email";
import type { NtfyConfig } from "./channels/ntfy";
import type { WebhookConfig } from "./channels/webhook";
import { DEFAULT_SETTINGS, type TriggerSettings } from "./types";

export type ChannelConfig = NtfyConfig | WebhookConfig | EmailConfig;

type SettingsRow = typeof notificationSettings.$inferSelect;

function toSettings(row: SettingsRow | undefined): TriggerSettings {
  if (!row) return { ...DEFAULT_SETTINGS };
  return {
    billDueEnabled: row.billDueEnabled,
    billDueDays: row.billDueDays,
    billOverdueEnabled: row.billOverdueEnabled,
    budgetEnabled: row.budgetEnabled,
    budgetPercent: row.budgetPercent,
    staleImportEnabled: row.staleImportEnabled,
    staleImportDays: row.staleImportDays,
    lowBalanceEnabled: row.lowBalanceEnabled,
    pillar3aEnabled: row.pillar3aEnabled,
  };
}

export async function getSettings(userId: string): Promise<TriggerSettings> {
  return toSettings(
    await first(
      getDB()
        .select()
        .from(notificationSettings)
        .where(eq(notificationSettings.userId, userId))
        .limit(1),
    ),
  );
}

export const SETTING_FIELDS = [
  "billDueEnabled",
  "billDueDays",
  "billOverdueEnabled",
  "budgetEnabled",
  "budgetPercent",
  "staleImportEnabled",
  "staleImportDays",
  "lowBalanceEnabled",
  "pillar3aEnabled",
] as const satisfies readonly (keyof TriggerSettings)[];

export const settingsLock = (userId: string) =>
  `notification-settings:${userId}`;

type NewerSetting = "lowBalanceEnabled" | "pillar3aEnabled";

/** A newer switch that is left out keeps what is stored. */
export type SettingsInput = Omit<TriggerSettings, NewerSetting> & {
  [K in NewerSetting]?: boolean;
};

export async function saveSettings(
  userId: string,
  input: SettingsInput,
): Promise<void> {
  await transaction(
    async (tx) => {
      const previous = await getSettings(userId);
      const settings: TriggerSettings = {
        ...input,
        lowBalanceEnabled:
          input.lowBalanceEnabled ?? previous.lowBalanceEnabled,
        pillar3aEnabled: input.pillar3aEnabled ?? previous.pillar3aEnabled,
      };
      await tx
        .insert(notificationSettings)
        .values({ userId, ...settings })
        .onConflictDoUpdate({
          target: notificationSettings.userId,
          set: settings,
        });
      await recordUpdate(
        {
          userId,
          action: "notification_setting.update",
          entityId: userId,
          summary: "Notifications",
        },
        pick(previous, SETTING_FIELDS),
        pick(settings, SETTING_FIELDS),
      );
    },
    { lock: settingsLock(userId) },
  );
}

export function anyTriggerEnabled(s: TriggerSettings): boolean {
  return (
    s.billDueEnabled ||
    s.billOverdueEnabled ||
    s.budgetEnabled ||
    s.staleImportEnabled ||
    s.lowBalanceEnabled ||
    s.pillar3aEnabled
  );
}

/** Users who have at least one trigger switched on. */
export async function usersWithTriggers(): Promise<
  {
    userId: string;
    settings: TriggerSettings;
  }[]
> {
  return (await getDB().select().from(notificationSettings))
    .map((r) => ({ userId: r.userId, settings: toSettings(r) }))
    .filter((u) => anyTriggerEnabled(u.settings));
}

type ChannelRow = typeof notificationChannels.$inferSelect;

async function channelRow(
  userId: string,
  kind: ChannelKind,
): Promise<ChannelRow | null> {
  return (
    (await first(
      getDB()
        .select()
        .from(notificationChannels)
        .where(
          and(
            eq(notificationChannels.userId, userId),
            eq(notificationChannels.kind, kind),
          ),
        )
        .limit(1),
    )) ?? null
  );
}

/** Decrypted settings of a channel; null when it is not configured. */
export async function getChannelConfig<K extends ChannelKind>(
  userId: string,
  kind: K,
): Promise<
  | (K extends "ntfy"
      ? NtfyConfig
      : K extends "webhook"
        ? WebhookConfig
        : EmailConfig)
  | null
> {
  const row = await channelRow(userId, kind);
  if (!row) return null;
  return JSON.parse(decryptSecret(row.configEncrypted));
}

/**
 * Email goes out through the instance's SMTP account to any address the sender picks, so
 * only administrators may use it; users have no verified address of their own to restrict it to.
 */
export async function mayUseEmail(userId: string): Promise<boolean> {
  const row = await first(
    getDB()
      .select({ role: users.role })
      .from(users)
      .where(eq(users.id, userId))
      .limit(1),
  );
  return row?.role === "admin";
}

export interface SaveChannelOptions {
  /**
   * The secret field a blank form leaves out. When `config` lacks it, the
   * stored value is kept.
   */
  keepSecret?: "token" | "secret";
  /** Remove the stored secret instead of keeping it (also allows a save when it cannot be read). */
  dropSecret?: boolean;
  /**
   * The config field holding the address the secret is sent to. The stored secret is only
   * kept while that address keeps its origin (scheme, host, port); otherwise it must be re-entered.
   */
  secretSentTo?: "serverUrl" | "url";
}

/** Whether two addresses have the same scheme, host and port; unparseable ones never do. */
function sameOrigin(a: unknown, b: unknown): boolean {
  if (typeof a !== "string" || typeof b !== "string") return false;
  try {
    return new URL(a).origin === new URL(b).origin;
  } catch (err) {
    if (err instanceof TypeError) return false;
    throw err;
  }
}

export type SaveChannelResult =
  | { ok: true }
  /** Nothing was written: the address moved to another origin and no secret was given, so the stored one is not carried over. */
  | { ok: false; reason: "secret_origin_changed" }
  /** Nothing was written: the stored secret cannot be decrypted, and the caller neither supplied one nor allowed dropping it. */
  | { ok: false; reason: "secret_unreadable" };

const channelLock = (userId: string, kind: ChannelKind) =>
  `notification-channel:${userId}:${kind}`;

const ofChannel = (userId: string, kind: ChannelKind) =>
  and(
    eq(notificationChannels.userId, userId),
    eq(notificationChannels.kind, kind),
  );

/** The stored settings, or null when they cannot be decrypted. */
function readConfig(row: ChannelRow): Record<string, string> | null {
  try {
    return JSON.parse(decryptSecret(row.configEncrypted));
  } catch (err) {
    if (!(err instanceof SecretUnreadableError)) throw err;
    return null;
  }
}

/**
 * Stores the channel settings. Keeping the stored secret and the write happen
 * in one transaction, so a concurrent save cannot be overwritten by a stale
 * copy of its secret. The change log gets the channel's kind only, never an
 * address, a topic or a secret.
 */
export async function saveChannel(
  userId: string,
  kind: ChannelKind,
  config: ChannelConfig,
  options: SaveChannelOptions = {},
): Promise<SaveChannelResult> {
  return await transaction(
    async (tx) => {
      const field = options.keepSecret;
      const next: ChannelConfig & { token?: string; secret?: string } = {
        ...config,
      };
      const row = await first(
        tx
          .select()
          .from(notificationChannels)
          .where(ofChannel(userId, kind))
          .limit(1),
      );
      const previous = row ? readConfig(row) : null;
      const unreadable = row !== undefined && previous === null;
      if (field && next[field] === undefined) {
        const urlField = options.secretSentTo;
        const movedOrigin =
          previous?.[field] &&
          urlField &&
          !sameOrigin(
            previous[urlField],
            (next as unknown as Record<string, unknown>)[urlField],
          );
        if (movedOrigin && !options.dropSecret) {
          return { ok: false, reason: "secret_origin_changed" } as const;
        }
        // Explicitly removed: the stored secret is never copied.
        if (!options.dropSecret) {
          if (previous?.[field]) next[field] = previous[field];
          else if (unreadable) {
            return { ok: false, reason: "secret_unreadable" } as const;
          }
        }
      }
      const configEncrypted = encryptSecret(JSON.stringify(next));
      const [saved] = await tx
        .insert(notificationChannels)
        .values({ userId, kind, configEncrypted })
        .onConflictDoUpdate({
          target: [notificationChannels.userId, notificationChannels.kind],
          set: { configEncrypted, lastError: null, lastErrorAt: null },
        })
        .returning({ id: notificationChannels.id });
      // Compared as they would be stored, without the fields that are left out.
      if (!isDeepStrictEqual(previous, JSON.parse(JSON.stringify(next)))) {
        await recordChange({
          userId,
          action: row
            ? "notification_channel.update"
            : "notification_channel.create",
          entityId: saved!.id,
          summary: CHANNEL_LABELS[kind],
        });
      }
      return { ok: true } as const;
    },
    { lock: channelLock(userId, kind) },
  );
}

export async function setChannelEnabled(
  userId: string,
  kind: ChannelKind,
  enabled: boolean,
): Promise<void> {
  await transaction(
    async (tx) => {
      const [changed] = await tx
        .update(notificationChannels)
        .set({ enabled })
        .where(
          and(
            ofChannel(userId, kind),
            ne(notificationChannels.enabled, enabled),
          ),
        )
        .returning({ id: notificationChannels.id });
      if (!changed) return;
      await recordChange({
        userId,
        action: "notification_channel.update",
        entityId: changed.id,
        summary: CHANNEL_LABELS[kind],
        before: { sendsMessages: !enabled },
        after: { sendsMessages: enabled },
      });
    },
    { lock: channelLock(userId, kind) },
  );
}

export async function deleteChannel(
  userId: string,
  kind: ChannelKind,
): Promise<void> {
  await transaction(
    async (tx) => {
      const [deleted] = await tx
        .delete(notificationChannels)
        .where(ofChannel(userId, kind))
        .returning({ id: notificationChannels.id });
      if (!deleted) return;
      await recordChange({
        userId,
        action: "notification_channel.delete",
        entityId: deleted.id,
        summary: CHANNEL_LABELS[kind],
      });
    },
    { lock: channelLock(userId, kind) },
  );
}

export async function recordChannelResult(
  userId: string,
  kind: ChannelKind,
  reason: string | null,
  now: Date = new Date(),
): Promise<void> {
  await getDB()
    .update(notificationChannels)
    .set(
      reason === null
        ? { lastSuccessAt: now, lastError: null, lastErrorAt: null }
        : { lastError: reason, lastErrorAt: now },
    )
    .where(
      and(
        eq(notificationChannels.userId, userId),
        eq(notificationChannels.kind, kind),
      ),
    );
}

/** Everything the UI may see: no token, no secret. */
export interface ChannelView {
  kind: ChannelKind;
  enabled: boolean;
  /** Non-secret settings, by field name. */
  fields: Record<string, string>;
  hasSecret: boolean;
  /** The stored settings cannot be decrypted (KEPT_SECRET_KEY changed): save them again or remove the channel. */
  needsReentry: boolean;
  lastSuccessAt: number | null;
  lastError: string | null;
  lastErrorAt: number | null;
}

function toView(row: ChannelRow): ChannelView {
  let config: Record<string, string | undefined>;
  let needsReentry = false;
  try {
    config = JSON.parse(decryptSecret(row.configEncrypted));
  } catch (err) {
    if (!(err instanceof SecretUnreadableError)) throw err;
    config = {};
    needsReentry = true;
  }
  const { token, secret, ...fields } = config;
  return {
    kind: row.kind,
    enabled: row.enabled,
    fields: fields as Record<string, string>,
    hasSecret: Boolean(token ?? secret),
    needsReentry,
    lastSuccessAt: row.lastSuccessAt?.getTime() ?? null,
    lastError: row.lastError,
    lastErrorAt: row.lastErrorAt?.getTime() ?? null,
  };
}

export async function listChannels(userId: string): Promise<ChannelView[]> {
  return (
    (
      await getDB()
        .select()
        .from(notificationChannels)
        .where(eq(notificationChannels.userId, userId))
        // One channel per kind, so this is a total order.
        .orderBy(asc(notificationChannels.kind))
    ).map(toView)
  );
}

export async function listEnabledChannelKinds(
  userId: string,
): Promise<ChannelKind[]> {
  return (await listChannels(userId))
    .filter((c) => c.enabled && !c.needsReentry)
    .map((c) => c.kind);
}

export async function sentKeys(userId: string): Promise<Set<string>> {
  return new Set(
    (
      await getDB()
        .select({ key: notificationsSent.eventKey })
        .from(notificationsSent)
        .where(eq(notificationsSent.userId, userId))
    ).map((r) => r.key),
  );
}

export async function markSent(
  userId: string,
  keys: readonly string[],
): Promise<void> {
  if (keys.length === 0) return;
  await getDB()
    .insert(notificationsSent)
    .values(keys.map((eventKey) => ({ userId, eventKey })))
    .onConflictDoNothing();
}
