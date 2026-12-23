// Kept apart from users.ts so the command on the server can be bundled without
// the document and PDF stack that deleting a user needs.
import { eq } from "drizzle-orm";
import {
  authChallenges,
  first,
  getDB,
  transaction,
  users,
  type UserRole,
} from "$lib/server/db";
import { recordAdminActionInTx } from "./admin-audit";
import { logAuthEventInTx } from "./events";
import { generateTemporaryPassword, hashPassword } from "./password";
import { passwordSchema } from "./schemas";
import { userSessionsDelete } from "./sessions";
import { AuthError } from "./types";
import type { InTransaction } from "./users";

/**
 * A new password without the old one: everything signed in or half signed in is
 * ended, web and app sessions alike. API tokens, connected applications and
 * two-step verification stay, as after a password change.
 */
async function replacePassword(
  tx: Pick<ReturnType<typeof getDB>, "update" | "delete" | "insert">,
  userId: string,
  passwordHash: string,
  actorId: string,
): Promise<void> {
  await tx.update(users).set({ passwordHash }).where(eq(users.id, userId));
  await tx.delete(authChallenges).where(eq(authChallenges.userId, userId));
  await userSessionsDelete(tx, userId);
  await logAuthEventInTx(tx, "password_reset", userId, actorId);
}

/** Throws the AuthError resetPassword would; a cheap check before any credential is spent. */
export async function assertCanResetPassword(
  actorId: string,
  targetId: string,
): Promise<void> {
  if (actorId === targetId) {
    throw new AuthError(
      "cannot_reset_self",
      "Change your own password under Settings > Account.",
    );
  }
  const target = await first(
    getDB()
      .select({ id: users.id })
      .from(users)
      .where(eq(users.id, targetId))
      .limit(1),
  );
  if (!target) throw new AuthError("user_not_found", "User not found.");
}

/** An administrator gives another user a temporary password, returned this once. */
export async function resetPassword(
  actor: { id: string; role: UserRole },
  targetId: string,
  audit?: InTransaction<{ id: string; username: string }>,
): Promise<{ username: string; password: string }> {
  if (actor.role !== "admin") {
    throw new AuthError("forbidden", "Administrator access required.");
  }
  await assertCanResetPassword(actor.id, targetId);
  const password = generateTemporaryPassword();
  const passwordHash = await hashPassword(password);
  const username = await transaction(async (tx) => {
    const target = await first(
      tx
        .select({ id: users.id, username: users.username })
        .from(users)
        .where(eq(users.id, targetId))
        .limit(1),
    );
    if (!target) throw new AuthError("user_not_found", "User not found.");
    await replacePassword(tx, target.id, passwordHash, actor.id);
    await audit?.(tx, target);
    return target.username;
  });
  return { username, password };
}

/** Who the audit log names for the command on the server. */
const SERVER_ACTOR = { id: "server", username: "Server command" };

export async function findUserToReset(
  username: string,
): Promise<{ id: string; username: string } | null> {
  const row = await first(
    getDB()
      .select({ id: users.id, username: users.username })
      .from(users)
      .where(eq(users.username, username.trim().toLowerCase()))
      .limit(1),
  );
  return row ?? null;
}

/** For the command on the server, when no administrator can sign in. */
export async function resetPasswordFromServer(
  username: string,
  password: string,
): Promise<{ id: string; username: string }> {
  const passwordHash = await hashPassword(passwordSchema.parse(password));
  return await transaction(async (tx) => {
    const target = await first(
      tx
        .select({ id: users.id, username: users.username })
        .from(users)
        .where(eq(users.username, username.trim().toLowerCase()))
        .limit(1),
    );
    if (!target) throw new AuthError("user_not_found", "User not found.");
    await replacePassword(tx, target.id, passwordHash, SERVER_ACTOR.id);
    await recordAdminActionInTx(tx, SERVER_ACTOR, "user_reset_password", {
      target,
    });
    return target;
  });
}
