import type { FetchFn } from "./channels/http";
import { afterEach, describe, expect, it, vi } from "vitest";
import { minor } from "$lib/money";
import { reminders } from "$lib/server/app-api/reminders";
import { createBudget, createCategory } from "$lib/server/categories";
import { decryptSecret } from "$lib/server/crypto";
import { getDB, notificationChannels, notificationsSent } from "$lib/server/db";
import { createTestUser } from "$lib/testing/auth";
import { seedBill } from "$lib/testing/bills";
import { useTestDB } from "$lib/testing/db";
import { createSnapshot } from "$lib/server/ledger";
import { markAccountChecked } from "$lib/server/ledger/accounts";
import {
  archiveAccountOn,
  seedAccount,
  seedImport,
  seedImportedTransaction,
} from "$lib/testing/ledger";
import { deliver, sendTest } from "./dispatch";
import { gatherFacts, runNotifications } from "./run";
import {
  getChannelConfig,
  listChannels,
  saveChannel,
  saveSettings,
} from "./store";
import { DEFAULT_SETTINGS } from "./types";

useTestDB();

const NOW = new Date(2026, 9, 3, 9, 0, 0);

const okFetch = () =>
  vi.fn<FetchFn>(async () => new Response(null, { status: 200 }));
const sentCount = async () =>
  (await getDB().select().from(notificationsSent)).length;

async function setup() {
  const user = await createTestUser();
  await saveSettings(user.id, {
    ...DEFAULT_SETTINGS,
    billOverdueEnabled: true,
  });
  await saveChannel(user.id, "ntfy", {
    serverUrl: "https://ntfy.example.org",
    topic: "kept",
    token: "tk_secret",
  });
  return user;
}

afterEach(() => vi.restoreAllMocks());

describe("runNotifications", () => {
  it("notifies once per event and never again", async () => {
    const user = await setup();
    await seedBill(user.id, { dueDate: "2026-09-20" });
    const fetchFn = okFetch();

    await runNotifications({ fetch: fetchFn, smtp: null }, NOW);
    expect(fetchFn).toHaveBeenCalledTimes(1);
    const body = JSON.parse(String(fetchFn.mock.calls[0]![1]!.body));
    expect(body.title).toBe("Bill overdue");
    expect(body.message).toContain("Example Supplier");
    expect(await sentCount()).toBe(1);

    await runNotifications({ fetch: fetchFn, smtp: null }, NOW);
    expect(fetchFn).toHaveBeenCalledTimes(1);

    await seedBill(user.id, { dueDate: "2026-09-25" });
    await runNotifications({ fetch: fetchFn, smtp: null }, NOW);
    expect(fetchFn).toHaveBeenCalledTimes(2);
    expect(await sentCount()).toBe(2);
  });

  it("batches several new events into one message", async () => {
    const user = await setup();
    await seedBill(user.id, { dueDate: "2026-09-20" });
    await seedBill(user.id, { dueDate: "2026-09-21" });
    const fetchFn = okFetch();
    await runNotifications({ fetch: fetchFn, smtp: null }, NOW);
    expect(fetchFn).toHaveBeenCalledTimes(1);
    expect(JSON.parse(String(fetchFn.mock.calls[0]![1]!.body)).title).toBe(
      "Kept: 2 notifications",
    );
    expect(await sentCount()).toBe(2);
  });

  it("keeps events unsent when delivery fails, records the error and retries", async () => {
    const user = await setup();
    await seedBill(user.id, { dueDate: "2026-09-20" });
    const errors = vi.spyOn(console, "error").mockImplementation(() => {});
    const failing = vi.fn<FetchFn>(
      async () => new Response(null, { status: 500 }),
    );

    await runNotifications({ fetch: failing, smtp: null }, NOW);
    expect(await sentCount()).toBe(0);
    const [view] = await listChannels(user.id);
    expect(view.lastError).toContain("5xx");
    expect(view.lastSuccessAt).toBeNull();
    const logged = JSON.stringify(errors.mock.calls);
    expect(logged).not.toContain("Example Supplier");
    expect(logged).not.toContain("tk_secret");

    const fetchFn = okFetch();
    await runNotifications({ fetch: fetchFn, smtp: null }, NOW);
    expect(fetchFn).toHaveBeenCalledTimes(1);
    expect(await sentCount()).toBe(1);
    expect((await listChannels(user.id))[0].lastError).toBeNull();
  });

  it("does nothing without enabled channels or enabled triggers", async () => {
    const user = await setup();
    await seedBill(user.id, { dueDate: "2026-09-20" });
    const fetchFn = okFetch();
    await getDB().update(notificationChannels).set({ enabled: false });
    await runNotifications({ fetch: fetchFn, smtp: null }, NOW);
    await getDB().update(notificationChannels).set({ enabled: true });
    await saveSettings(user.id, DEFAULT_SETTINGS);
    await runNotifications({ fetch: fetchFn, smtp: null }, NOW);
    expect(fetchFn).not.toHaveBeenCalled();
  });

  it("only looks at the user's own data", async () => {
    const user = await setup();
    const other = await createTestUser();
    await seedBill(other.id, { dueDate: "2026-09-20" });
    const fetchFn = okFetch();
    await runNotifications({ fetch: fetchFn, smtp: null }, NOW);
    expect(fetchFn).not.toHaveBeenCalled();
    expect(user.id).not.toBe(other.id);
  });

  it("notifies stale accounts", async () => {
    const user = await createTestUser();
    await saveSettings(user.id, {
      ...DEFAULT_SETTINGS,
      staleImportEnabled: true,
      staleImportDays: 7,
    });
    await saveChannel(user.id, "webhook", {
      url: "https://hooks.example.org/k",
    });
    const account = await seedAccount(user.id, { name: "Main" });
    await seedImport(user.id, account.id, { createdAt: new Date(2026, 9, 1) });
    const fetchFn = okFetch();
    await runNotifications(
      { fetch: fetchFn, smtp: null },
      new Date(2026 + 1, 0, 1),
    );
    expect(fetchFn).toHaveBeenCalledTimes(1);
    const [sent] = await getDB().select().from(notificationsSent);
    expect(sent!.eventKey).toBe(`stale-import:${account.id}:2026-10-01`);
  });

  it("does not report an account that was never imported", async () => {
    const user = await createTestUser();
    const cash = await seedAccount(user.id, { name: "Cash", type: "cash" });
    await createSnapshot(user.id, cash.id, {
      date: "2026-12-31",
      amount: minor(5000),
      note: null,
    });
    const now = new Date(2027, 0, 1);
    const r = await reminders(user.id, { staleImportDays: 1 }, now);
    expect(r.events).toEqual([]);
  });

  it("reports no archived and no other user's account as stale", async () => {
    const user = await createTestUser();
    const other = await createTestUser();
    const old = await seedAccount(user.id, { name: "Old" });
    await seedImport(user.id, old.id, { createdAt: new Date(2026, 9, 1) });
    await archiveAccountOn(user.id, old.id, "2026-10-02");
    const foreign = await seedAccount(other.id);
    await seedImport(other.id, foreign.id, {
      createdAt: new Date(2026, 9, 1),
    });
    const r = await reminders(
      user.id,
      { staleImportDays: 1 },
      new Date(2027, 0, 1),
    );
    expect(r.events).toEqual([]);
  });

  it("does not notify an account the user confirmed has no new transactions", async () => {
    const user = await createTestUser();
    await saveSettings(user.id, {
      ...DEFAULT_SETTINGS,
      staleImportEnabled: true,
      staleImportDays: 7,
    });
    await saveChannel(user.id, "webhook", {
      url: "https://hooks.example.org/k",
    });
    const account = await seedAccount(user.id, { name: "Main" });
    await seedImport(user.id, account.id, { createdAt: new Date(2026, 9, 1) });
    await markAccountChecked(user.id, account.id, new Date(2026, 11, 30));
    const fetchFn = okFetch();
    await runNotifications(
      { fetch: fetchFn, smtp: null },
      new Date(2026 + 1, 0, 1),
    );
    expect(fetchFn).not.toHaveBeenCalled();
  });
});

describe("channels", () => {
  it("stores the configuration encrypted and hides secrets from views", async () => {
    const user = await setup();
    const row = (await getDB().select().from(notificationChannels))[0]!;
    expect(row.configEncrypted).not.toContain("tk_secret");
    expect(JSON.parse(decryptSecret(row.configEncrypted)).token).toBe(
      "tk_secret",
    );
    expect((await getChannelConfig(user.id, "ntfy"))?.topic).toBe("kept");
    const [view] = await listChannels(user.id);
    expect(view.hasSecret).toBe(true);
    expect(JSON.stringify(view)).not.toContain("tk_secret");
  });

  it("sends a test message and records the outcome", async () => {
    const user = await setup();
    vi.spyOn(console, "error").mockImplementation(() => {});
    const ok = await sendTest(user.id, "ntfy", {
      fetch: okFetch(),
      smtp: null,
    });
    expect(ok).toEqual({ ok: true });
    expect((await listChannels(user.id))[0].lastSuccessAt).not.toBeNull();

    const bad = await sendTest(user.id, "ntfy", {
      fetch: vi.fn<FetchFn>(async () => new Response(null, { status: 401 })),
      smtp: null,
    });
    expect(bad.ok).toBe(false);
    expect((await listChannels(user.id))[0].lastError).toContain("credentials");
  });

  it("refuses the email channel when SMTP is not configured", async () => {
    const user = await setup();
    vi.spyOn(console, "error").mockImplementation(() => {});
    await saveChannel(user.id, "email", { to: "me@example.org" });
    const res = await sendTest(user.id, "email", { smtp: null });
    expect(res).toMatchObject({ ok: false });
  });
});

describe("email channel", () => {
  const smtp = {
    host: "smtp.example.org",
    port: 587,
    secure: false,
    user: null,
    password: null,
    from: "kept@example.org",
  };

  it("is sent for administrators only, never for members", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    const admin = await createTestUser({ role: "admin" });
    const member = await createTestUser();
    const sendMail = vi.fn(async () => undefined);
    for (const u of [admin, member]) {
      await saveChannel(u.id, "email", { to: "someone@example.org" });
    }

    expect(await sendTest(admin.id, "email", { smtp, sendMail })).toEqual({
      ok: true,
    });
    expect(sendMail).toHaveBeenCalledTimes(1);

    const refused = await sendTest(member.id, "email", { smtp, sendMail });
    expect(refused).toMatchObject({ ok: false });
    expect(sendMail).toHaveBeenCalledTimes(1);
  });

  it("deliver skips a member's email channel with one warning and no error", async () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    const error = vi.spyOn(console, "error").mockImplementation(() => {});
    const member = await createTestUser();
    await saveChannel(member.id, "email", { to: "someone@example.org" });
    const sendMail = vi.fn(async () => undefined);

    const delivered = await deliver(
      member.id,
      { title: "t", body: "b" },
      { smtp, sendMail },
    );

    expect(delivered).toBe(0);
    expect(sendMail).not.toHaveBeenCalled();
    expect(warn).toHaveBeenCalledTimes(1);
    expect(error).not.toHaveBeenCalled();
  });
});

describe("channels encrypted with another KEPT_SECRET_KEY", () => {
  const keyA = Buffer.alloc(32, 1).toString("base64");
  const keyB = Buffer.alloc(32, 2).toString("base64");
  afterEach(() => vi.unstubAllEnvs());

  async function withUnreadable() {
    vi.stubEnv("KEPT_SECRET_KEY", keyA);
    const user = await setup();
    vi.stubEnv("KEPT_SECRET_KEY", keyB);
    return user;
  }

  it("are listed as needing re-entry without throwing and without leaking anything", async () => {
    const user = await withUnreadable();
    const [view] = await listChannels(user.id);
    expect(view).toMatchObject({
      kind: "ntfy",
      enabled: true,
      needsReentry: true,
      fields: {},
      hasSecret: false,
    });
  });

  it("are skipped when sending: nothing is fetched, nothing is marked sent, only a code is logged", async () => {
    const user = await withUnreadable();
    await seedBill(user.id, { dueDate: "2026-09-20" });
    const fetchFn = okFetch();
    const errors = vi.spyOn(console, "error").mockImplementation(() => {});
    const warns = vi.spyOn(console, "warn").mockImplementation(() => {});
    await runNotifications({ fetch: fetchFn, smtp: null }, NOW);
    expect(fetchFn).not.toHaveBeenCalled();
    expect(await sentCount()).toBe(0);
    const logged = JSON.stringify([errors.mock.calls, warns.mock.calls]);
    expect(logged).not.toContain("tk_secret");
    expect(logged).not.toContain("ntfy.example.org");
  });

  it("sendTest reports that the settings must be entered again", async () => {
    const user = await withUnreadable();
    vi.spyOn(console, "error").mockImplementation(() => {});
    const r = await sendTest(user.id, "ntfy", { fetch: okFetch(), smtp: null });
    expect(r).toMatchObject({ ok: false });
    expect(JSON.stringify(r)).toMatch(/again|re-enter/i);
  });

  it("deliver skips an unreadable channel but still uses a readable one", async () => {
    const user = await withUnreadable();
    await saveChannel(user.id, "webhook", {
      url: "https://hooks.example.org/k",
    });
    const fetchFn = okFetch();
    await seedBill(user.id, { dueDate: "2026-09-20" });
    await runNotifications({ fetch: fetchFn, smtp: null }, NOW);
    expect(fetchFn).toHaveBeenCalledTimes(1);
    expect(String(fetchFn.mock.calls[0]![0])).toBe(
      "https://hooks.example.org/k",
    );
    expect(await sentCount()).toBe(1);
  });

  it("saving the channel again makes it work", async () => {
    const user = await withUnreadable();
    await saveChannel(user.id, "ntfy", {
      serverUrl: "https://ntfy.example.org",
      topic: "kept",
    });
    expect((await listChannels(user.id))[0]).toMatchObject({
      needsReentry: false,
    });
  });
});

describe("budget alerts on a shared account", () => {
  async function seed() {
    const user = await createTestUser();
    const shared = await seedAccount(user.id, {
      name: "Joint",
      shareBps: 5000,
    });
    const food = await createCategory(user.id, {
      name: "Food",
      kind: "expense",
      parentId: null,
      color: null,
      icon: null,
    });
    await createBudget(user.id, {
      categoryId: food.id,
      currency: "CHF",
      amount: minor(50000),
    });
    await seedImportedTransaction(user.id, shared.id, {
      categoryId: food.id,
      amount: minor(-60000),
      bookingDate: "2026-10-02",
    });
    return user;
  }

  it("counts the user's share, like the budgets page", async () => {
    const user = await seed();
    const facts = await gatherFacts(
      user.id,
      { ...DEFAULT_SETTINGS, budgetEnabled: true },
      NOW,
    );
    expect(facts.budgets).toMatchObject([{ spent: 30000, budget: 50000 }]);
    expect(
      (await reminders(user.id, { budgetPercent: 100 }, NOW)).events,
    ).toEqual([]);
    expect(
      (await reminders(user.id, { budgetPercent: 50 }, NOW)).events,
    ).toMatchObject([
      {
        title: "Budget nearly used",
        body: expect.stringMatching(/300\.00 of \S+\s500\.00 spent/),
      },
    ]);
  });

  it("sends no alert for a budget only the other owner's half exceeds", async () => {
    const user = await seed();
    await saveSettings(user.id, {
      ...DEFAULT_SETTINGS,
      budgetEnabled: true,
    });
    await saveChannel(user.id, "webhook", {
      url: "https://hooks.example.org/k",
    });
    const fetchFn = okFetch();
    await runNotifications({ fetch: fetchFn, smtp: null }, NOW);
    expect(fetchFn).not.toHaveBeenCalled();
  });
});
