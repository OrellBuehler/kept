import { describe, expect, it } from "vitest";
import { adminAuditLog, authEvents, first, users } from "$lib/server/db";
import { createTestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import { generateTemporaryPassword, verifyPassword } from "./password";
import { resetPassword, resetPasswordFromServer } from "./password-reset";
import { createSession, validateSessionToken } from "./sessions";

describe("password reset", () => {
  const ctx = useTestDB();

  it("makes a temporary password of unambiguous characters", () => {
    const passwords = Array.from({ length: 50 }, generateTemporaryPassword);
    for (const p of passwords) {
      expect(p).toMatch(/^[a-hj-km-np-z2-9]{4}(-[a-hj-km-np-z2-9]{4}){3}$/);
    }
    expect(new Set(passwords).size).toBe(50);
  });

  it("the server command sets a new password and ends the sessions", async () => {
    const admin = await createTestUser({ role: "admin", username: "boss" });
    const { token } = await createSession(admin.id);

    const done = await resetPasswordFromServer(
      " Boss ",
      "a-brand-new-password",
    );

    expect(done).toEqual({ id: admin.id, username: "boss" });
    const row = await first(ctx.db.select().from(users).limit(1));
    expect(
      await verifyPassword("a-brand-new-password", row!.passwordHash),
    ).toBe(true);
    expect(await validateSessionToken(token)).toBeNull();
    expect(await ctx.db.select().from(adminAuditLog)).toEqual([
      expect.objectContaining({
        action: "user_reset_password",
        actorUsername: "Server command",
        targetUsername: "boss",
        details: null,
      }),
    ]);
    expect(await ctx.db.select().from(authEvents)).toEqual([
      expect.objectContaining({ type: "password_reset", userId: admin.id }),
    ]);
  });

  it("the server command refuses an unknown user and a short password", async () => {
    await createTestUser({ username: "boss" });
    const before = await first(ctx.db.select().from(users).limit(1));
    await expect(
      resetPasswordFromServer("nobody", "a-brand-new-password"),
    ).rejects.toMatchObject({ code: "user_not_found" });
    await expect(resetPasswordFromServer("boss", "short")).rejects.toThrow(
      /at least 10/,
    );
    const after = await first(ctx.db.select().from(users).limit(1));
    expect(after?.passwordHash).toBe(before?.passwordHash);
  });

  it("only an administrator can reset a password", async () => {
    const member = await createTestUser();
    const other = await createTestUser();
    await expect(resetPassword(member, other.id)).rejects.toMatchObject({
      code: "forbidden",
    });
  });
});
