import { describe, expect, it, vi } from "vitest";
import { totpCode } from "$lib/server/auth/totp";
import {
  confirmTotpEnrolment,
  getTwoFactorStatus,
  startTotpEnrolment,
} from "$lib/server/auth/two-factor";
import { createApiToken, verifyApiToken } from "$lib/server/auth/api-tokens";
import {
  createPendingLogin,
  getPendingLogin,
} from "$lib/server/auth/challenges";
import { verifyPassword } from "$lib/server/auth/password";
import { validateSessionToken } from "$lib/server/auth/sessions";
import { findUserById, listUsers } from "$lib/server/auth/users";
import { adminAuditLog, authEvents, changeLog, getDB } from "$lib/server/db";
import {
  listAdminAuditLog,
  recordAdminAction,
} from "$lib/server/auth/admin-audit";
import { adminActionLimiter } from "$lib/server/auth/rate-limit";
import { beforeEach } from "vitest";
import {
  addPasskey,
  createTestUser,
  enableTotp,
  loginTestUser,
} from "$lib/testing/auth";
import { markSessionReauthenticated } from "$lib/server/auth/two-factor";
import { useTestDB } from "$lib/testing/db";
import { createTestEvent, outcome } from "$lib/testing/event";
import { actions, load } from "./+page.server";

describe("admin/users", () => {
  useTestDB();
  beforeEach(() => adminActionLimiter.reset());

  it("lists users without password hashes", async () => {
    const admin = await createTestUser({ role: "admin" });
    await createTestUser();
    const r = await outcome(() =>
      load(createTestEvent({ user: admin }) as never),
    );
    const users = (r as { value: { users: Record<string, unknown>[] } }).value
      .users;
    expect(users).toHaveLength(2);
    for (const u of users) expect(u).not.toHaveProperty("passwordHash");
  });

  it("creates a member with normalized username", async () => {
    const admin = await createTestUser({ role: "admin" });
    const r = await outcome(() =>
      actions.create(
        createTestEvent({
          user: admin,
          form: {
            adminPassword: admin.password,
            username: " Bob ",
            password: "a-long-enough-password",
            role: "member",
            displayName: "",
          },
        }) as never,
      ),
    );
    expect(r).toEqual({
      type: "return",
      value: { created: true, username: "bob" },
    });
    expect((await listUsers()).find((u) => u.username === "bob")).toMatchObject(
      {
        role: "member",
        displayName: null,
      },
    );
  });

  it("rejects a duplicate username, an invalid role and a short password", async () => {
    const admin = await createTestUser({ role: "admin", username: "boss" });
    const dup = await outcome(() =>
      actions.create(
        createTestEvent({
          user: admin,
          form: {
            adminPassword: admin.password,
            username: "BOSS",
            password: "a-long-enough-password",
            role: "member",
          },
        }) as never,
      ),
    );
    expect(dup).toMatchObject({ type: "fail", status: 400 });
    expect(JSON.stringify(dup)).toContain("already taken");

    const bad = await outcome(() =>
      actions.create(
        createTestEvent({
          user: admin,
          form: {
            adminPassword: admin.password,
            username: "carol",
            password: "short",
            role: "root",
          },
        }) as never,
      ),
    );
    expect(bad).toMatchObject({ type: "fail", status: 400 });
    const errors = (bad as { data: { errors: object } }).data.errors;
    expect(Object.keys(errors).sort()).toEqual(["password", "role"]);
  });

  it("deletes another user", async () => {
    const admin = await createTestUser({ role: "admin" });
    const member = await createTestUser();
    const r = await outcome(() =>
      actions.delete(
        createTestEvent({
          user: admin,
          form: { userId: member.id, adminPassword: admin.password },
        }) as never,
      ),
    );
    expect(r).toEqual({ type: "return", value: { deleted: true } });
    expect(await listUsers()).toHaveLength(1);
  });

  it("cannot delete self or the last admin", async () => {
    const admin = await createTestUser({ role: "admin" });
    const r = await outcome(() =>
      actions.delete(
        createTestEvent({
          user: admin,
          form: { userId: admin.id, adminPassword: admin.password },
        }) as never,
      ),
    );
    expect(r).toMatchObject({ type: "fail", status: 400 });
    expect(await listUsers()).toHaveLength(1);
  });

  it("rejects a missing userId", async () => {
    const admin = await createTestUser({ role: "admin" });
    const r = await outcome(() =>
      actions.delete(
        createTestEvent({
          user: admin,
          form: { adminPassword: admin.password },
        }) as never,
      ),
    );
    expect(r).toMatchObject({ type: "fail", status: 400 });
  });

  it("admin resets a user's two-factor and the event is logged without secrets", async () => {
    const admin = await createTestUser({ role: "admin" });
    const member = await createTestUser();
    const { secret } = await startTotpEnrolment(member.id, member.username);
    await confirmTotpEnrolment(member.id, totpCode(secret, Date.now()));
    const flagged = await outcome(() =>
      load(createTestEvent({ user: admin }) as never),
    );
    const users = (
      flagged as { value: { users: { id: string; twoFactor: boolean }[] } }
    ).value.users;
    expect(users.find((u) => u.id === member.id)?.twoFactor).toBe(true);

    const r = await outcome(() =>
      actions.resetTwoFactor(
        createTestEvent({
          user: admin,
          form: { userId: member.id, adminPassword: admin.password },
        }) as never,
      ),
    );
    expect(r).toEqual({ type: "return", value: { twoFactorReset: true } });
    expect((await getTwoFactorStatus(member.id)).enabled).toBe(false);
    const event = (await getDB().select().from(authEvents)).find(
      (e) => e.type === "two_factor_reset",
    );
    expect(event).toMatchObject({ userId: member.id, actorId: admin.id });
    expect(JSON.stringify(event)).not.toContain(secret);
  });

  it("a member cannot reset two-factor", async () => {
    const member = await createTestUser();
    const other = await createTestUser();
    const r = await outcome(() =>
      actions.resetTwoFactor(
        createTestEvent({ user: member, form: { userId: other.id } }) as never,
      ),
    );
    expect(r).toEqual({ type: "error", status: 403 });
  });

  it("reset of an unknown user fails cleanly", async () => {
    const admin = await createTestUser({ role: "admin" });
    const r = await outcome(() =>
      actions.resetTwoFactor(
        createTestEvent({
          user: admin,
          form: { userId: "missing", adminPassword: admin.password },
        }) as never,
      ),
    );
    expect(r).toMatchObject({ type: "fail", status: 400 });
  });

  describe("password confirmation and audit trail", () => {
    const audit = async () => await getDB().select().from(adminAuditLog);

    it("create, delete and reset need the admin's own password", async () => {
      const admin = await createTestUser({ role: "admin" });
      const member = await createTestUser();
      const base = { username: "dave", password: "a-long-enough-password" };
      for (const adminPassword of [undefined, "", "wrong-password-here"]) {
        const form = (extra: Record<string, string>) =>
          adminPassword === undefined ? extra : { ...extra, adminPassword };
        const results = await Promise.all([
          outcome(() =>
            actions.create(
              createTestEvent({
                user: admin,
                form: form({ ...base, role: "admin" }),
              }) as never,
            ),
          ),
          outcome(() =>
            actions.delete(
              createTestEvent({
                user: admin,
                form: form({ userId: member.id }),
              }) as never,
            ),
          ),
          outcome(() =>
            actions.resetTwoFactor(
              createTestEvent({
                user: admin,
                form: form({ userId: member.id }),
              }) as never,
            ),
          ),
        ]);
        for (const r of results) {
          expect(r).toMatchObject({ type: "fail", status: 400 });
        }
      }
      expect(await listUsers()).toHaveLength(2);
      // only the three real wrong-password attempts are audited, and no action is
      expect((await audit()).map((r) => r.action)).toEqual([
        "admin_confirm_failed",
        "admin_confirm_failed",
        "admin_confirm_failed",
      ]);
      expect(
        (await audit()).every((r) => r.details === "reason=password"),
      ).toBe(true);
    });

    it("wrong password attempts are rate limited", async () => {
      const admin = await createTestUser({ role: "admin" });
      const member = await createTestUser();
      let last: unknown;
      for (let i = 0; i < 6; i++) {
        last = await outcome(() =>
          actions.delete(
            createTestEvent({
              user: admin,
              form: { userId: member.id, adminPassword: "nope-nope-nope" },
            }) as never,
          ),
        );
      }
      expect(last).toMatchObject({ type: "fail", status: 429 });
      expect(await listUsers()).toHaveLength(2);
    });

    it("records rate-limit hits once per window instead of once per request", async () => {
      const admin = await createTestUser({ role: "admin" });
      const member = await createTestUser();
      for (let i = 0; i < 12; i++) {
        await outcome(() =>
          actions.delete(
            createTestEvent({
              user: admin,
              form: { userId: member.id, adminPassword: "nope-nope-nope" },
            }) as never,
          ),
        );
      }
      const actionsSeen = (await audit()).map((r) => r.action);
      expect(
        actionsSeen.filter((a) => a === "admin_confirm_failed"),
      ).toHaveLength(5);
      expect(
        actionsSeen.filter((a) => a === "admin_confirm_rate_limited"),
      ).toHaveLength(1);
    });

    it("records create, delete and reset without secrets", async () => {
      const admin = await createTestUser({ role: "admin", username: "boss" });
      const member = await createTestUser({ username: "worker" });
      await outcome(() =>
        actions.create(
          createTestEvent({
            user: admin,
            form: {
              adminPassword: admin.password,
              username: "newadmin",
              password: "a-long-enough-password",
              role: "admin",
            },
          }) as never,
        ),
      );
      await outcome(() =>
        actions.resetTwoFactor(
          createTestEvent({
            user: admin,
            form: { adminPassword: admin.password, userId: member.id },
          }) as never,
        ),
      );
      await outcome(() =>
        actions.delete(
          createTestEvent({
            user: admin,
            form: { adminPassword: admin.password, userId: member.id },
          }) as never,
        ),
      );
      const rows = await audit();
      expect(rows.map((r) => r.action).sort()).toEqual([
        "user_create",
        "user_delete",
        "user_reset_two_factor",
      ]);
      const created = rows.find((r) => r.action === "user_create")!;
      expect(created).toMatchObject({
        actorUserId: admin.id,
        actorUsername: "boss",
        targetUsername: "newadmin",
        details: "role=admin",
      });
      const text = JSON.stringify(rows);
      expect(text).not.toContain(admin.password);
      expect(text).not.toContain("a-long-enough-password");
      expect(text).not.toContain("passwordHash");
    });

    it("failed actions leave no audit entry", async () => {
      const admin = await createTestUser({ role: "admin" });
      await outcome(() =>
        actions.delete(
          createTestEvent({
            user: admin,
            form: { adminPassword: admin.password, userId: admin.id },
          }) as never,
        ),
      );
      expect(await audit()).toHaveLength(0);
    });

    it("load shows the newest entries to admins only", async () => {
      const admin = await createTestUser({ role: "admin" });
      const member = await createTestUser();
      for (let i = 0; i < 25; i++) {
        await recordAdminAction(admin, "backup_download");
      }
      const r = (await outcome(() =>
        load(createTestEvent({ user: admin }) as never),
      )) as { value: { audit: { action: string }[] } };
      expect(r.value.audit).toHaveLength(20);
      expect(r.value.audit[0].action).toBe("backup_download");

      expect(
        await outcome(() => load(createTestEvent({ user: member }) as never)),
      ).toEqual({ type: "error", status: 403 });
      await expect(listAdminAuditLog(member)).rejects.toThrow(/Administrator/);
    });
  });
  describe("second factor on the acting administrator", () => {
    const audit = async () => await getDB().select().from(adminAuditLog);
    const create = (
      user: Awaited<ReturnType<typeof createTestUser>>,
      extra: Record<string, string>,
      session?: Awaited<ReturnType<typeof loginTestUser>>["session"],
    ) =>
      outcome(() =>
        actions.create(
          createTestEvent({
            user,
            session,
            form: {
              username: "erin",
              password: "a-long-enough-password",
              role: "member",
              ...extra,
            },
          }) as never,
        ),
      );

    it("with an authenticator app the password alone is not enough", async () => {
      const admin = await createTestUser({ role: "admin" });
      const [recovery] = await enableTotp(admin);

      for (const code of [undefined, "", "000000", "bad"]) {
        const r = await create(admin, {
          adminPassword: admin.password,
          ...(code === undefined ? {} : { adminCode: code }),
        });
        expect(r).toMatchObject({ type: "fail", status: 400 });
        expect(JSON.stringify(r)).toContain("adminCode");
      }
      expect(await listUsers()).toHaveLength(1);
      expect((await audit()).every((r) => r.details === "reason=code")).toBe(
        true,
      );
      expect(await audit()).toHaveLength(4);

      const ok = await create(admin, {
        adminPassword: admin.password,
        adminCode: recovery,
      });
      expect(ok).toMatchObject({ type: "return" });
      expect(await listUsers()).toHaveLength(2);
    });

    describe("actions that cannot succeed do not spend the code", () => {
      const run = (
        action: "delete" | "resetTwoFactor",
        user: Awaited<ReturnType<typeof createTestUser>>,
        extra: Record<string, string>,
      ) =>
        outcome(() =>
          actions[action](
            createTestEvent({
              user,
              form: { adminPassword: user.password, ...extra },
            }) as never,
          ),
        );

      it("a taken username on create", async () => {
        const admin = await createTestUser({ role: "admin" });
        await createTestUser({ username: "erin" });
        const [recovery] = await enableTotp(admin);
        const dup = await create(admin, {
          adminPassword: admin.password,
          adminCode: recovery,
        });
        expect(dup).toMatchObject({ type: "fail", status: 400 });
        expect(JSON.stringify(dup)).toContain("already taken");
        const ok = await create(admin, {
          adminPassword: admin.password,
          adminCode: recovery,
          username: "frank",
        });
        expect(ok).toMatchObject({ type: "return" });
      });

      it("deleting yourself, an unknown user or a missing target", async () => {
        const admin = await createTestUser({ role: "admin" });
        const member = await createTestUser();
        const [recovery] = await enableTotp(admin);
        for (const userId of [admin.id, "missing"]) {
          const r = await run("delete", admin, { userId, adminCode: recovery });
          expect(r).toMatchObject({ type: "fail", status: 400 });
          expect(JSON.stringify(r)).not.toContain("adminCode");
        }
        const ok = await run("delete", admin, {
          userId: member.id,
          adminCode: recovery,
        });
        expect(ok).toMatchObject({ type: "return" });
      });

      it("resetting an unknown user", async () => {
        const admin = await createTestUser({ role: "admin" });
        const member = await createTestUser();
        const [recovery] = await enableTotp(admin);
        const bad = await run("resetTwoFactor", admin, {
          userId: "missing",
          adminCode: recovery,
        });
        expect(bad).toMatchObject({ type: "fail", status: 400 });
        const ok = await run("resetTwoFactor", admin, {
          userId: member.id,
          adminCode: recovery,
        });
        expect(ok).toMatchObject({ type: "return" });
      });

      it("a failed precheck is not audited and needs no password", async () => {
        const admin = await createTestUser({ role: "admin" });
        const r = await outcome(() =>
          actions.delete(
            createTestEvent({
              user: admin,
              form: { adminPassword: "wrong-password-here", userId: admin.id },
            }) as never,
          ),
        );
        expect(r).toMatchObject({ type: "fail", status: 400 });
        expect(await audit()).toHaveLength(0);
      });
    });

    it("a correct code does not replace the password", async () => {
      const admin = await createTestUser({ role: "admin" });
      const [recovery] = await enableTotp(admin);
      const r = await create(admin, {
        adminPassword: "wrong-password-here",
        adminCode: recovery,
      });
      expect(r).toMatchObject({ type: "fail", status: 400 });
      expect(await listUsers()).toHaveLength(1);
    });

    it("a wrong code counts against the same rate limit", async () => {
      const admin = await createTestUser({ role: "admin" });
      await enableTotp(admin);
      let last: unknown;
      for (let i = 0; i < 6; i++) {
        last = await create(admin, {
          adminPassword: admin.password,
          adminCode: "000000",
        });
      }
      expect(last).toMatchObject({ type: "fail", status: 429 });
    });

    it("with only passkeys, a recent passkey step-up of the session is required too", async () => {
      const admin = await createTestUser({ role: "admin" });
      await addPasskey(admin.id);
      const { session } = await loginTestUser(admin);

      const refused = await create(
        admin,
        { adminPassword: admin.password },
        session,
      );
      expect(refused).toMatchObject({ type: "fail", status: 400 });
      expect(JSON.stringify(refused)).toContain("passkey");
      expect(await listUsers()).toHaveLength(1);

      await markSessionReauthenticated(admin.id, session.id);
      const wrong = await create(
        admin,
        { adminPassword: "wrong-password-here" },
        session,
      );
      expect(wrong).toMatchObject({ type: "fail", status: 400 });
      const ok = await create(
        admin,
        { adminPassword: admin.password },
        session,
      );
      expect(ok).toMatchObject({ type: "return" });
      expect(await listUsers()).toHaveLength(2);
    });

    it("exposes which extra proof the forms must ask for", async () => {
      const plain = await createTestUser({ role: "admin" });
      const withTotp = await createTestUser({ role: "admin" });
      await enableTotp(withTotp);
      const withKey = await createTestUser({ role: "admin" });
      await addPasskey(withKey.id);
      const mode = async (user: typeof plain) =>
        (
          (await outcome(() => load(createTestEvent({ user }) as never))) as {
            value: { confirmMode: string };
          }
        ).value.confirmMode;
      expect(await mode(plain)).toBe("password");
      expect(await mode(withTotp)).toBe("totp");
      expect(await mode(withKey)).toBe("passkey");
    });
  });

  describe("password reset", () => {
    const audit = async () => await getDB().select().from(adminAuditLog);
    const reset = (
      user: Awaited<ReturnType<typeof createTestUser>>,
      form: Record<string, string>,
    ) =>
      outcome(() =>
        actions.resetPassword(createTestEvent({ user, form }) as never),
      );
    const hashOf = async (id: string) => (await findUserById(id))!.passwordHash;

    it("gives a temporary password once and signs the user out everywhere", async () => {
      const admin = await createTestUser({ role: "admin", username: "boss" });
      const member = await createTestUser({ username: "worker" });
      await enableTotp(member);
      const web = await loginTestUser(member);
      const app = await loginTestUser(member);
      const mine = await loginTestUser(admin);
      const pending = await createPendingLogin(member.id);
      const { token } = await createApiToken(member.id, {
        name: "Companion",
        scopes: ["bills:read"],
        categoryIds: null,
        expiresAt: null,
      });
      const logs = (["log", "info", "warn", "error"] as const).map((m) =>
        vi.spyOn(console, m).mockImplementation(() => {}),
      );

      const r = (await reset(admin, {
        userId: member.id,
        adminPassword: admin.password,
      })) as { value: { temporaryPassword: string } };
      const temporary = r.value.temporaryPassword;
      expect(r).toEqual({
        type: "return",
        value: {
          passwordReset: true,
          username: "worker",
          temporaryPassword: expect.stringMatching(
            /^[a-z2-9]{4}(-[a-z2-9]{4}){3}$/,
          ),
        },
      });

      const hash = await hashOf(member.id);
      expect(await verifyPassword(temporary, hash)).toBe(true);
      expect(await verifyPassword(member.password, hash)).toBe(false);
      expect(await validateSessionToken(web.token)).toBeNull();
      expect(await validateSessionToken(app.token)).toBeNull();
      expect(await getPendingLogin(pending.token)).toBeNull();
      expect(await validateSessionToken(mine.token)).not.toBeNull();
      expect(await verifyApiToken(token)).not.toBeNull();
      expect((await getTwoFactorStatus(member.id)).enabled).toBe(true);

      expect(await audit()).toEqual([
        expect.objectContaining({
          action: "user_reset_password",
          actorUsername: "boss",
          targetUsername: "worker",
          details: null,
        }),
      ]);
      const events = await getDB().select().from(authEvents);
      expect(events.find((e) => e.type === "password_reset")).toMatchObject({
        userId: member.id,
        actorId: admin.id,
      });
      const written = JSON.stringify([
        await audit(),
        events,
        await getDB().select().from(changeLog),
        logs.flatMap((l) => l.mock.calls),
        await outcome(() => load(createTestEvent({ user: admin }) as never)),
      ]);
      expect(written).not.toContain(temporary);
      logs.forEach((l) => l.mockRestore());
    });

    it("refuses the administrator's own password and points to the account settings", async () => {
      const admin = await createTestUser({ role: "admin" });
      const before = await hashOf(admin.id);
      const r = await reset(admin, {
        userId: admin.id,
        adminPassword: admin.password,
      });
      expect(r).toMatchObject({
        type: "fail",
        status: 400,
        data: {
          errors: {
            form: ["Change your own password under Settings > Account."],
          },
        },
      });
      expect(await hashOf(admin.id)).toBe(before);
    });

    it("is refused to a member, even with their own password", async () => {
      const member = await createTestUser();
      const other = await createTestUser();
      const before = await hashOf(other.id);
      const r = await reset(member, {
        userId: other.id,
        adminPassword: member.password,
      });
      expect(r).toEqual({ type: "error", status: 403 });
      expect(await hashOf(other.id)).toBe(before);
      expect(await audit()).toHaveLength(0);
    });

    it("needs the administrator's password, and a code with two-step on", async () => {
      const admin = await createTestUser({ role: "admin" });
      const member = await createTestUser();
      const before = await hashOf(member.id);
      expect(
        await reset(admin, { userId: member.id, adminPassword: "wrong-one-x" }),
      ).toMatchObject({ type: "fail", status: 400 });
      await enableTotp(admin);
      expect(
        await reset(admin, {
          userId: member.id,
          adminPassword: admin.password,
        }),
      ).toMatchObject({
        type: "fail",
        status: 400,
        data: { errors: { adminCode: ["That code is not valid."] } },
      });
      expect(await hashOf(member.id)).toBe(before);
    });

    it("an unknown user fails before anything is confirmed", async () => {
      const admin = await createTestUser({ role: "admin" });
      const r = await reset(admin, {
        userId: "missing",
        adminPassword: "wrong-one-x",
      });
      expect(r).toMatchObject({
        type: "fail",
        data: { errors: { form: ["User not found."] } },
      });
      expect(await audit()).toHaveLength(0);
    });
  });
});
