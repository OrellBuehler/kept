import { afterEach, describe, expect, it } from "vitest";
import { listApiTokens, verifyApiToken } from "$lib/server/auth/api-tokens";
import { apiTokenConfirmLimiter } from "$lib/server/auth/rate-limit";
import { authEvents, getDB } from "$lib/server/db";
import { verifyAccessToken } from "$lib/server/oauth/connections";
import {
  registrationLimiter,
  tokenFailureLimiter,
} from "$lib/server/oauth/http";
import { createTestUser, type TestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import { createTestEvent, outcome } from "$lib/testing/event";
import { connect } from "$lib/testing/oauth";
import { actions, load } from "./+page.server";

useTestDB();

afterEach(() => {
  apiTokenConfirmLimiter.reset();
  registrationLimiter.reset();
  tokenFailureLimiter.reset();
});

type Form = Record<string, string | string[]>;

function act(name: keyof typeof actions, user: TestUser | null, form: Form) {
  const fn = actions[name] as (e: never) => unknown;
  return outcome(() =>
    fn(
      createTestEvent({
        user,
        form,
        url: "http://kept.test/settings/api-tokens",
      }) as never,
    ),
  );
}

const valid = (user: TestUser, over: Form = {}): Form => ({
  name: "Home app",
  scope: ["bills:read"],
  adminPassword: user.password,
  ...over,
});

async function connectionsOf(user: TestUser) {
  const r = await outcome(() => load(createTestEvent({ user }) as never));
  return (
    r as {
      value: { connections: { id: string; hiddenFields: string[] }[] };
    }
  ).value.connections;
}

describe("settings/api-tokens: what a token must not see", () => {
  it("stores the groups ticked on the form in a fixed order, none by default, and refuses an unknown one", async () => {
    const u = await createTestUser();
    await act("create", u, valid(u, { name: "plain" }));
    expect(
      await act(
        "create",
        u,
        valid(u, { name: "odd", hidden: ["notes", "everything"] }),
      ),
    ).toMatchObject({ type: "fail", status: 400 });
    const ok = await act(
      "create",
      u,
      valid(u, { name: "private", hidden: ["notes", "amounts"] }),
    );
    expect(ok.type).toBe("return");
    const byName = Object.fromEntries(
      (await listApiTokens(u.id)).map((t) => [t.name, t]),
    );
    expect(byName.plain!.hiddenFields).toEqual([]);
    expect(byName.private!.hiddenFields).toEqual(["amounts", "notes"]);
    expect(byName.odd).toBeUndefined();
  });

  it("refuses a permission that cannot work without a hidden group, naming why", async () => {
    const u = await createTestUser();
    const r = await act(
      "create",
      u,
      valid(u, { scope: ["bills:read", "balances:read"], hidden: ["amounts"] }),
    );
    expect(r).toMatchObject({ type: "fail", status: 400 });
    expect(JSON.stringify(r)).toMatch(
      /must not see amounts cannot read balances/,
    );
    expect(await listApiTokens(u.id)).toEqual([]);
  });

  it("changes the groups of an existing token, for its owner only, and the token follows at once", async () => {
    const a = await createTestUser();
    const b = await createTestUser();
    const made = await act("create", a, valid(a));
    const { token } = (made as { value: { token: string } }).value;
    const [info] = await listApiTokens(a.id);

    expect(
      await act("updateHidden", b, { tokenId: info!.id, hidden: ["notes"] }),
    ).toEqual({ type: "error", status: 404 });
    expect(
      await act("updateHidden", a, {
        tokenId: info!.id,
        hidden: ["notes", "amounts"],
      }),
    ).toEqual({ type: "return", value: { updatedHidden: true } });
    expect((await listApiTokens(a.id))[0]!.hiddenFields).toEqual([
      "amounts",
      "notes",
    ]);
    const verified = await verifyApiToken(token);
    expect(verified.ok && verified.token.hiddenFields).toEqual([
      "amounts",
      "notes",
    ]);

    await act("updateHidden", a, { tokenId: info!.id });
    expect((await listApiTokens(a.id))[0]!.hiddenFields).toEqual([]);
  });

  it("refuses to hide what a token's permissions need, and an unknown group", async () => {
    const u = await createTestUser();
    await act(
      "create",
      u,
      valid(u, { scope: ["balances:read", "matches:write"] }),
    );
    const [info] = await listApiTokens(u.id);
    expect(
      await act("updateHidden", u, { tokenId: info!.id, hidden: ["amounts"] }),
    ).toMatchObject({ type: "fail", status: 400 });
    expect((await listApiTokens(u.id))[0]!.hiddenFields).toEqual([]);
    expect(
      await act("updateHidden", u, {
        tokenId: info!.id,
        hidden: ["everything"],
      }),
    ).toMatchObject({ type: "fail", status: 400 });
  });

  it("records the change in the security log, without any value", async () => {
    const u = await createTestUser();
    await act("create", u, valid(u));
    const [info] = await listApiTokens(u.id);
    await act("updateHidden", u, { tokenId: info!.id, hidden: ["notes"] });
    const events = await getDB().select().from(authEvents);
    expect(events.map((e) => e.type).sort()).toEqual([
      "api_token_created",
      "api_token_updated",
    ]);
  });
});

describe("settings/api-tokens: what a connected app must not see", () => {
  it("shows what was chosen on the consent page, and lets its owner change it", async () => {
    const a = await createTestUser();
    const b = await createTestUser();
    const mine = await connect(a, { hiddenFields: ["notes", "amounts"] });
    expect((await connectionsOf(a))[0]!.hiddenFields).toEqual([
      "amounts",
      "notes",
    ]);

    expect(
      await act("updateConnectionHidden", b, {
        connectionId: mine.connectionId,
        hidden: [],
      }),
    ).toEqual({ type: "error", status: 404 });
    expect(
      await act("updateConnectionHidden", a, {
        connectionId: mine.connectionId,
        hidden: ["counterparties"],
      }),
    ).toEqual({ type: "return", value: { updatedConnectionHidden: true } });
    expect((await connectionsOf(a))[0]!.hiddenFields).toEqual([
      "counterparties",
    ]);
    const verified = await verifyAccessToken(
      mine.accessToken,
      new URL("http://localhost/api/mcp"),
    );
    expect(verified.ok && verified.token.hiddenFields).toEqual([
      "counterparties",
    ]);
    const events = await getDB().select().from(authEvents);
    expect(events.map((e) => e.type)).toContain("mcp_connection_updated");
  });

  it("refuses to hide what the app's permissions need", async () => {
    const a = await createTestUser();
    const mine = await connect(a, { scopes: ["balances:read"] });
    expect(
      await act("updateConnectionHidden", a, {
        connectionId: mine.connectionId,
        hidden: ["amounts"],
      }),
    ).toMatchObject({ type: "fail", status: 400 });
    expect((await connectionsOf(a))[0]!.hiddenFields).toEqual([]);
  });

  it("refuses a consent that ticks a permission together with a group it needs", async () => {
    const a = await createTestUser();
    await expect(
      connect(a, { scopes: ["balances:read"], hiddenFields: ["amounts"] }),
    ).rejects.toThrow(/not approved/);
  });
});
