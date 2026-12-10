import { and, asc, desc, eq, inArray, isNull, lt, or } from "drizzle-orm";
import { z } from "zod";
import {
  API_SCOPES,
  API_TOKEN_PREFIX,
  HIDDEN_FIELDS,
  IMPLIED_SCOPES,
  scopeConflicts,
  type ApiScope,
  type HiddenField,
} from "$lib/api-tokens";
import {
  accounts,
  apiTokens,
  categories,
  first,
  getDB,
  transaction,
} from "$lib/server/db";
import { LedgerError, notFound } from "$lib/server/ledger/errors";
import { logAuthEventInTx } from "./events";
import { hashToken } from "./sessions";

export const MAX_ACTIVE_TOKENS = 25;
export const MAX_TOKEN_CATEGORIES = 100;
export const MAX_TOKEN_ACCOUNTS = 100;
export const TOKEN_NAME_MAX = 64;
/** `lastUsedAt` is written at most this often per token. */
export const LAST_USED_THROTTLE_MS = 60_000;
/** Longest an expiry may lie in the future. */
export const MAX_TOKEN_LIFETIME_MS = 5 * 365 * 24 * 60 * 60 * 1000;
const PREFIX_LENGTH = API_TOKEN_PREFIX.length + 6;
/** A token is `kept_` plus 43 base64url characters; anything much longer is not worth hashing. */
const MAX_TOKEN_LENGTH = 128;

/** The stored form of a choice: the known groups in their fixed order, null when none. */
export function normalizeHidden(
  fields: readonly HiddenField[] | null | undefined,
): HiddenField[] | null {
  const chosen = HIDDEN_FIELDS.filter((f) => fields?.includes(f));
  return chosen.length > 0 ? chosen : null;
}

/** The permissions a token or connection may hold; implied scopes are added. */
export const scopesSchema = z
  .array(z.enum(API_SCOPES))
  .min(1, "Choose at least one permission.")
  .transform((s) => {
    const all = new Set<ApiScope>(s);
    for (const scope of s) {
      for (const implied of IMPLIED_SCOPES[scope] ?? []) all.add(implied);
    }
    return API_SCOPES.filter((scope) => all.has(scope));
  });

/** Null: all categories. An empty list is refused, never read as "all". */
export const categoryIdsSchema = z
  .array(z.string().min(1).max(64))
  .min(1, "Choose at least one category.")
  .max(MAX_TOKEN_CATEGORIES)
  .nullable()
  .transform((ids) => (ids ? [...new Set(ids)] : null));

/** Null: all accounts. An empty list is refused, never read as "all". */
export const accountIdsSchema = z
  .array(z.string().min(1).max(64))
  .min(1, "Choose at least one account.")
  .max(MAX_TOKEN_ACCOUNTS)
  .nullable()
  .optional()
  .transform((ids) => (ids ? [...new Set(ids)] : null));

/** Groups of fields the credential never receives; empty or left out: none. Stored as null when none. */
export const hiddenFieldsSchema = z
  .array(z.enum(HIDDEN_FIELDS))
  .optional()
  .transform((fields) => normalizeHidden(fields));

/** Adds an issue per scope that cannot be combined with the chosen restrictions. */
export function refuseScopeConflicts(
  v: {
    scopes: readonly ApiScope[];
    categoryIds: string[] | null;
    accountIds?: string[] | null;
    hiddenFields?: readonly HiddenField[] | null;
  },
  ctx: z.RefinementCtx,
): void {
  for (const conflict of scopeConflicts(v.scopes, {
    categoryIds: v.categoryIds,
    accountIds: v.accountIds ?? null,
    hiddenFields: v.hiddenFields ?? null,
  })) {
    ctx.addIssue({
      code: "custom",
      path: ["scopes"],
      message: conflict.message,
    });
  }
}

export const createApiTokenSchema = z
  .object({
    name: z
      .string()
      .trim()
      .min(1, "Enter a name for the token.")
      .max(
        TOKEN_NAME_MAX,
        `Name must be at most ${TOKEN_NAME_MAX} characters.`,
      ),
    scopes: scopesSchema,
    categoryIds: categoryIdsSchema,
    accountIds: accountIdsSchema,
    hiddenFields: hiddenFieldsSchema,
    expiresAt: z.date().nullable(),
  })
  .superRefine(refuseScopeConflicts);
export type CreateApiTokenInput = z.input<typeof createApiTokenSchema>;
/** A parsed token form; `accountIds` may be left out for "all accounts". */
export type NewApiToken = Omit<
  z.output<typeof createApiTokenSchema>,
  "accountIds" | "hiddenFields"
> & {
  accountIds?: string[] | null;
  hiddenFields?: readonly HiddenField[] | null;
};

export interface ApiTokenInfo {
  id: string;
  name: string;
  prefix: string;
  scopes: ApiScope[];
  categoryIds: string[] | null;
  accountIds: string[] | null;
  hiddenFields: HiddenField[];
  lastUsedAt: number | null;
  expiresAt: number | null;
  revokedAt: number | null;
  createdAt: number;
}

/** What the request handlers need to know about the token that authenticated a request. */
export interface ApiTokenAuth {
  id: string;
  userId: string;
  /** The token's name when it was verified: a display snapshot for the change log. */
  name: string;
  scopes: ApiScope[];
  categoryIds: string[] | null;
  accountIds: string[] | null;
  /** Left out: nothing is hidden. */
  hiddenFields?: HiddenField[];
}

type Row = typeof apiTokens.$inferSelect;

function toInfo(row: Row): ApiTokenInfo {
  return {
    id: row.id,
    name: row.name,
    prefix: row.prefix,
    scopes: row.scopes,
    categoryIds: row.categoryIds,
    accountIds: row.accountIds,
    hiddenFields: row.hiddenFields ?? [],
    lastUsedAt: row.lastUsedAt?.getTime() ?? null,
    expiresAt: row.expiresAt?.getTime() ?? null,
    revokedAt: row.revokedAt?.getTime() ?? null,
    createdAt: row.createdAt.getTime(),
  };
}

function generateToken(): string {
  return (
    API_TOKEN_PREFIX +
    Buffer.from(crypto.getRandomValues(new Uint8Array(32))).toString(
      "base64url",
    )
  );
}

/** Throws a LedgerError unless the expiry is in the future and within five years. */
export function assertExpiry(expiresAt: Date | null, now: number): void {
  if (expiresAt === null) return;
  const at = expiresAt.getTime();
  if (at <= now) {
    throw new LedgerError(
      "invalid",
      "The expiry must be in the future.",
      "expires",
    );
  }
  if (at > now + MAX_TOKEN_LIFETIME_MS) {
    throw new LedgerError(
      "invalid",
      "The expiry must be within five years.",
      "expires",
    );
  }
}

/** Throws a LedgerError unless every restriction id names one of the user's own categories or accounts. */
export async function assertOwnRestrictions(
  db: Pick<ReturnType<typeof getDB>, "select">,
  userId: string,
  categoryIds: readonly string[] | null,
  accountIds: readonly string[] | null,
): Promise<void> {
  if (categoryIds !== null) {
    const owned = await db
      .select({ id: categories.id })
      .from(categories)
      .where(
        and(
          eq(categories.userId, userId),
          inArray(categories.id, [...categoryIds]),
        ),
      );
    if (owned.length !== categoryIds.length) {
      throw new LedgerError(
        "invalid",
        "Choose your own categories.",
        "categoryIds",
      );
    }
  }
  if (accountIds !== null) {
    const owned = await db
      .select({ id: accounts.id })
      .from(accounts)
      .where(
        and(eq(accounts.userId, userId), inArray(accounts.id, [...accountIds])),
      );
    if (owned.length !== accountIds.length) {
      throw new LedgerError(
        "invalid",
        "Choose your own accounts.",
        "accountIds",
      );
    }
  }
}

/**
 * Creates a token and returns its plaintext, which exists nowhere else: only
 * its hash is stored. The category and account restrictions must name the
 * user's own categories and accounts.
 */
export async function createApiToken(
  userId: string,
  input: NewApiToken,
  now: number = Date.now(),
): Promise<{ token: string; info: ApiTokenInfo }> {
  assertExpiry(input.expiresAt, now);
  const token = generateToken();
  const accountIds = input.accountIds ? [...new Set(input.accountIds)] : null;
  const row = await transaction(
    async (tx) => {
      const active = await tx
        .select({ id: apiTokens.id, expiresAt: apiTokens.expiresAt })
        .from(apiTokens)
        .where(and(eq(apiTokens.userId, userId), isNull(apiTokens.revokedAt)));
      const live = active.filter(
        (t) => t.expiresAt === null || t.expiresAt.getTime() > now,
      );
      if (live.length >= MAX_ACTIVE_TOKENS) {
        throw new LedgerError(
          "invalid",
          `You can have at most ${MAX_ACTIVE_TOKENS} active tokens. Revoke one first.`,
        );
      }
      await assertOwnRestrictions(tx, userId, input.categoryIds, accountIds);
      const created = (await first(
        tx
          .insert(apiTokens)
          .values({
            userId,
            name: input.name,
            tokenHash: hashToken(token),
            prefix: token.slice(0, PREFIX_LENGTH),
            scopes: input.scopes,
            categoryIds: input.categoryIds,
            accountIds,
            hiddenFields: normalizeHidden(input.hiddenFields),
            expiresAt: input.expiresAt,
          })
          .returning(),
      ))!;
      await logAuthEventInTx(tx, "api_token_created", userId);
      return created;
    },
    { lock: `api-tokens:${userId}` },
  );
  return { token, info: toInfo(row) };
}

/** Throws a LedgerError naming the permissions a credential holds that cannot be combined with the groups to hide. */
export function assertNoHiddenConflicts(
  credential: {
    scopes: readonly ApiScope[];
    categoryIds: readonly string[] | null;
    accountIds: readonly string[] | null;
  },
  hiddenFields: readonly HiddenField[],
): void {
  const conflicts = scopeConflicts(credential.scopes, {
    categoryIds: credential.categoryIds,
    accountIds: credential.accountIds,
    hiddenFields,
  });
  if (conflicts.length > 0) {
    throw new LedgerError(
      "invalid",
      [...new Set(conflicts.map((c) => c.message))].join(" "),
      "hiddenFields",
    );
  }
}

/**
 * Changes what a token must not see. Refused when the token holds a permission
 * that cannot work without it (create a new token to change its permissions).
 * Takes effect on the next request; recorded in the security log.
 */
export async function updateApiTokenHiddenFields(
  userId: string,
  id: string,
  hiddenFields: readonly HiddenField[] | null,
): Promise<void> {
  const chosen = normalizeHidden(hiddenFields);
  await transaction(async (tx) => {
    const row = await first(
      tx
        .select()
        .from(apiTokens)
        .where(and(eq(apiTokens.userId, userId), eq(apiTokens.id, id)))
        .limit(1),
    );
    if (!row) throw notFound("Token");
    if (row.revokedAt !== null) {
      throw new LedgerError("invalid", "This token has been revoked.");
    }
    assertNoHiddenConflicts(row, chosen ?? []);
    await tx
      .update(apiTokens)
      .set({ hiddenFields: chosen })
      .where(and(eq(apiTokens.userId, userId), eq(apiTokens.id, id)));
    await logAuthEventInTx(tx, "api_token_updated", userId);
  });
}

/** The user's tokens, newest first, revoked and expired ones included. */
export async function listApiTokens(userId: string): Promise<ApiTokenInfo[]> {
  const rows = await getDB()
    .select()
    .from(apiTokens)
    .where(eq(apiTokens.userId, userId))
    .orderBy(desc(apiTokens.createdAt), asc(apiTokens.id));
  return rows.map(toInfo);
}

/** Revoking is permanent and idempotent; another user's token is "not found". */
export async function revokeApiToken(
  userId: string,
  id: string,
  now: number = Date.now(),
): Promise<void> {
  await transaction(async (tx) => {
    const row = await first(
      tx
        .select({ id: apiTokens.id, revokedAt: apiTokens.revokedAt })
        .from(apiTokens)
        .where(and(eq(apiTokens.userId, userId), eq(apiTokens.id, id)))
        .limit(1),
    );
    if (!row) throw notFound("Token");
    if (row.revokedAt !== null) return;
    await tx
      .update(apiTokens)
      .set({ revokedAt: new Date(now) })
      .where(and(eq(apiTokens.userId, userId), eq(apiTokens.id, id)));
    await logAuthEventInTx(tx, "api_token_revoked", userId);
  });
}

export type ApiTokenFailure = "invalid" | "revoked" | "expired";

export type VerifiedApiToken =
  { ok: true; token: ApiTokenAuth } | { ok: false; reason: ApiTokenFailure };

/**
 * Looks a presented token up by its hash. Revoked and expired tokens are
 * refused. `lastUsedAt` is refreshed at most once per LAST_USED_THROTTLE_MS.
 */
export async function verifyApiToken(
  presented: string,
  now: number = Date.now(),
): Promise<VerifiedApiToken> {
  if (
    !presented.startsWith(API_TOKEN_PREFIX) ||
    presented.length > MAX_TOKEN_LENGTH
  ) {
    return { ok: false, reason: "invalid" };
  }
  const db = getDB();
  const row = await first(
    db
      .select()
      .from(apiTokens)
      .where(eq(apiTokens.tokenHash, hashToken(presented)))
      .limit(1),
  );
  if (!row) return { ok: false, reason: "invalid" };
  if (row.revokedAt !== null) return { ok: false, reason: "revoked" };
  if (row.expiresAt !== null && row.expiresAt.getTime() <= now) {
    return { ok: false, reason: "expired" };
  }
  const stale = new Date(now - LAST_USED_THROTTLE_MS);
  if (row.lastUsedAt === null || row.lastUsedAt.getTime() <= stale.getTime()) {
    await db
      .update(apiTokens)
      .set({ lastUsedAt: new Date(now) })
      .where(
        and(
          eq(apiTokens.id, row.id),
          or(isNull(apiTokens.lastUsedAt), lt(apiTokens.lastUsedAt, stale)),
        ),
      );
  }
  return {
    ok: true,
    token: {
      id: row.id,
      userId: row.userId,
      name: row.name,
      scopes: row.scopes,
      categoryIds: row.categoryIds,
      accountIds: row.accountIds,
      hiddenFields: row.hiddenFields ?? [],
    },
  };
}
