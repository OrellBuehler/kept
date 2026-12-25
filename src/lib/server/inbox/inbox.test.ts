import { useTestStore } from "$lib/testing/store";
import {
  existsSync,
  mkdirSync,
  mkdtempSync,
  readdirSync,
  readFileSync,
  rmSync,
  utimesSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { runAutoMatching } from "$lib/server/bills/suggestions";
import { eq } from "drizzle-orm";
import { accounts } from "$lib/server/db";
import { getDB, inboxFiles, transactions } from "$lib/server/db";
import {
  changePendingAccount,
  confirmImport,
  deletePending,
  listRecentImports,
  saveCsvProfile,
  undoImport,
} from "$lib/server/imports";
import { createTestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import {
  EXAMPLE_IBAN,
  EXAMPLE_IBAN_OTHER,
  EXAMPLE_IBAN_THIRD,
} from "$lib/testing/fixtures/bill-identifiers";
import { IBAN_DE } from "$lib/testing/fixtures/values";
import { buildCamt, buildCamtMulti } from "$lib/testing/fixtures/camt053/build";
import { fixture } from "$lib/testing/fixtures";
import { SIMPLE_CSV_PROFILE, uploadFixture } from "$lib/testing/imports";
import { seedAccount } from "$lib/testing/ledger";
import {
  getInboxView,
  listInboxEntries,
  readInboxConfig,
  scanInbox,
  startInboxReview,
  type InboxConfig,
} from "./inbox";

vi.mock("$lib/server/bills/suggestions", async (orig) => {
  const actual = await orig<typeof import("$lib/server/bills/suggestions")>();
  return { ...actual, runAutoMatching: vi.fn(actual.runAutoMatching) };
});

// Runs after the n-th buildPreview call (the inbox previews once, confirm rebuilds it).
let afterPreview: { skip: number; run: () => Promise<void> } | null = null;
vi.mock("$lib/server/imports/preview", async (orig) => {
  const actual = await orig<typeof import("$lib/server/imports/preview")>();
  return {
    ...actual,
    buildPreview: async (...args: Parameters<typeof actual.buildPreview>) => {
      const preview = await actual.buildPreview(...args);
      if (afterPreview && afterPreview.skip-- <= 0) {
        const { run } = afterPreview;
        afterPreview = null;
        await run();
      }
      return preview;
    },
  };
});

useTestDB();
const blobs = useTestStore();

let config: InboxConfig;
beforeEach(() => {
  config = {
    dir: mkdtempSync(join(tmpdir(), "kept-inbox-")),
    intervalSeconds: 60,
  };
});
afterEach(() => {
  afterPreview = null;
  rmSync(config.dir, { recursive: true, force: true });
});

const NOW = Date.UTC(2025, 0, 15, 12, 0, 0);
const scan = () => scanInbox(config, { now: NOW });

function drop(
  username: string,
  name: string,
  bytes: Uint8Array,
  folder?: string,
  ageMs = 60_000,
) {
  const dir = folder
    ? join(config.dir, username, folder)
    : join(config.dir, username);
  mkdirSync(dir, { recursive: true });
  const path = join(dir, name);
  writeFileSync(path, bytes);
  const t = new Date(NOW - ageMs);
  utimesSync(path, t, t);
  return path;
}

const names = (user: string, folder: string) => {
  const dir = join(config.dir, user, folder);
  return existsSync(dir) ? readdirSync(dir) : [];
};

async function setup() {
  const user = await createTestUser({ username: "alice" });
  const account = await seedAccount(user.id, {
    name: "Main",
    iban: EXAMPLE_IBAN,
  });
  return { user, account };
}

const count = async (accountId: string) =>
  (
    await getDB()
      .select()
      .from(transactions)
      .where(eq(transactions.accountId, accountId))
  ).length;

describe("readInboxConfig", () => {
  it("is off without KEPT_INBOX_DIR and validates the interval", () => {
    expect(readInboxConfig({})).toBeNull();
    expect(readInboxConfig({ KEPT_INBOX_DIR: "/data/inbox" })).toEqual({
      dir: "/data/inbox",
      intervalSeconds: 60,
    });
    expect(() =>
      readInboxConfig({ KEPT_INBOX_DIR: "/x", KEPT_INBOX_INTERVAL: "1" }),
    ).toThrow(/Invalid inbox configuration/);
  });
});

describe("scanInbox", () => {
  it("imports a camt file whose IBAN matches an account and moves it to processed", async () => {
    const { user, account } = await setup();
    drop("alice", "stmt.xml", fixture("camt053/overlap-a.xml"));
    const summary = await scan();
    expect(summary).toMatchObject({ imported: 1, failed: 0, review: 0 });
    expect(await count(account.id)).toBe(5);
    expect(names("alice", "processed")).toHaveLength(1);
    expect(names("alice", "processed")[0]).toMatch(/stmt\.xml$/);
    expect(readdirSync(join(config.dir, "alice")).sort()).toEqual([
      "processed",
    ]);
    expect((await listInboxEntries(user.id))[0]).toMatchObject({
      status: "imported",
      accountName: "Main",
      newCount: 5,
    });
    // The handoff through the store leaves nothing behind.
    const left: string[] = [];
    for await (const b of blobs.store.list("pending-imports/"))
      left.push(b.key);
    expect(left).toEqual([]);
  });

  it("imports a camt.054 notification by its IBAN, without balances to check", async () => {
    const { user, account } = await setup();
    drop("alice", "notification.xml", fixture("camt054/overlap-a.xml"));
    expect(await scan()).toMatchObject({ imported: 1, failed: 0, review: 0 });
    expect(await count(account.id)).toBe(3);
    expect((await listInboxEntries(user.id))[0]).toMatchObject({
      status: "imported",
      newCount: 3,
    });
  });

  it.each([".sta", ".mt940", ".txt"])(
    "imports an MT940 file with the %s extension by its :25: IBAN",
    async (ext) => {
      const { account } = await setup();
      drop("alice", `statement${ext}`, fixture("mt940/unstructured.sta"));
      expect(await scan()).toMatchObject({ imported: 1, failed: 0, review: 0 });
      expect(await count(account.id)).toBe(4);
      expect(names("alice", "processed")).toHaveLength(1);
    },
  );

  it("fails an MT940 file whose account is unknown and says why", async () => {
    await setup();
    drop("alice", "other.sta", fixture("mt940/basic.sta"));
    expect(await scan()).toMatchObject({ imported: 0, failed: 1 });
    const failed = names("alice", "failed");
    const reasonFile = failed.find((f) => f.endsWith(".reason.txt"))!;
    const reason = readFileSync(
      join(config.dir, "alice", "failed", reasonFile),
      "utf8",
    );
    expect(reason).toMatch(/No account of yours has the statement's IBAN/);
    expect(reason).not.toContain(IBAN_DE);
  });

  it("runs bill auto-matching after an imported file, and a matching failure does not fail the import", async () => {
    const { user, account } = await setup();
    vi.mocked(runAutoMatching).mockClear();
    vi.mocked(runAutoMatching).mockImplementationOnce(() => {
      throw new Error("boom");
    });
    vi.spyOn(console, "warn").mockImplementation(() => {});
    drop("alice", "stmt.xml", fixture("camt053/overlap-a.xml"));
    const summary = await scan();
    expect(summary).toMatchObject({ imported: 1, failed: 0 });
    expect(await count(account.id)).toBe(5);
    expect(runAutoMatching).toHaveBeenCalledTimes(1);
    expect(runAutoMatching).toHaveBeenCalledWith(user.id);
  });

  it("does not run bill auto-matching when nothing was imported", async () => {
    await setup();
    vi.mocked(runAutoMatching).mockClear();
    drop("alice", "notes.txt", new TextEncoder().encode("hello"));
    await scan();
    expect(runAutoMatching).not.toHaveBeenCalled();
  });

  it("mirrors transfers from an inbox import onto an account filled from transfers", async () => {
    const { user, account } = await setup();
    const savings = await seedAccount(user.id, {
      name: "Savings",
      iban: EXAMPLE_IBAN_OTHER,
      fillFromTransfers: true,
    });
    drop(
      "alice",
      "transfer.xml",
      buildCamt({
        iban: EXAMPLE_IBAN,
        entries: [
          {
            date: "2024-07-01",
            amount: "10.00",
            sign: "DBIT",
            ref: "T1",
            counterpartyIban: EXAMPLE_IBAN_OTHER,
          },
        ],
      }),
    );
    expect(await scan()).toMatchObject({ imported: 1 });
    expect(await count(account.id)).toBe(1);
    const mirrors = await getDB()
      .select()
      .from(transactions)
      .where(eq(transactions.accountId, savings.id));
    expect(mirrors).toEqual([
      expect.objectContaining({ source: "mirror", amount: 1000 }),
    ]);
  });

  it("fails a camt file with an unknown IBAN and writes a reason file", async () => {
    const { user, account } = await setup();
    drop(
      "alice",
      "other.xml",
      buildCamt({
        iban: IBAN_DE,
        entries: [
          { date: "2024-07-01", amount: "1.00", sign: "CRDT", ref: "X1" },
        ],
      }),
    );
    expect(await scan()).toMatchObject({ failed: 1, imported: 0 });
    expect(await count(account.id)).toBe(0);
    const failed = names("alice", "failed");
    expect(failed).toHaveLength(2);
    const reasonFile = failed.find((f) => f.endsWith(".reason.txt"))!;
    const reason = readFileSync(
      join(config.dir, "alice", "failed", reasonFile),
      "utf8",
    );
    expect(reason).toMatch(/No account of yours has the statement's IBAN/);
    expect(reason).not.toContain(IBAN_DE);
    expect((await listInboxEntries(user.id))[0]).toMatchObject({
      status: "failed",
    });
  });

  it("imports a csv in an account folder using the saved profile", async () => {
    const { user, account } = await setup();
    await saveCsvProfile(user.id, account.id, "Simple", SIMPLE_CSV_PROFILE);
    drop("alice", "export.csv", fixture("csv/overlap-a.csv"), "main");
    const summary = await scan();
    expect(summary.imported).toBe(1);
    expect(await count(account.id)).toBeGreaterThan(0);
    expect(names("alice", "processed")).toHaveLength(1);
  });

  it("leaves a csv without a profile for review and the user can continue it", async () => {
    const { user, account } = await setup();
    drop("alice", "export.csv", fixture("csv/overlap-a.csv"), "Main");
    expect(await scan()).toMatchObject({ review: 1, imported: 0 });
    expect(await count(account.id)).toBe(0);
    expect(names("alice", "review")).toHaveLength(1);
    const [entry] = await listInboxEntries(user.id);
    expect(entry).toMatchObject({ status: "review" });
    const target = await startInboxReview(config, user, entry!.id);
    expect(target).toMatch(/^\/import\/[\w-]+\/mapping$/);
    expect(
      (await getInboxView(user.id, user.username, config)).entries,
    ).toHaveLength(1);
  });

  it("follows a reviewed file to the account the user moves it to", async () => {
    const { user, account } = await setup();
    const other = await seedAccount(user.id, { name: "Other", iban: null });
    await saveCsvProfile(user.id, other.id, "Simple", SIMPLE_CSV_PROFILE);
    drop("alice", "export.csv", fixture("csv/overlap-a.csv"), "Main");
    await scan();
    const [entry] = await listInboxEntries(user.id);
    const target = await startInboxReview(config, user, entry!.id);
    const pendingId = target.split("/")[2]!;
    await changePendingAccount(user.id, pendingId, other.id);
    expect((await listInboxEntries(user.id))[0]).toMatchObject({
      status: "review",
      accountName: "Other",
    });
    await confirmImport(user.id, pendingId);
    await scan();
    expect((await listInboxEntries(user.id))[0]!.status).toBe("imported");
    expect(names("alice", "review")).toEqual([]);
    expect(await count(account.id)).toBe(0);
    expect(await count(other.id)).toBeGreaterThan(0);
  });

  it("imports a file dropped again after its review was cancelled, once nothing holds it back", async () => {
    const { user, account } = await setup();
    drop("alice", "export.csv", fixture("csv/overlap-a.csv"), "Main");
    await scan();
    const [entry] = await listInboxEntries(user.id);
    const target = await startInboxReview(config, user, entry!.id);
    await deletePending(user.id, target.split("/")[2]!);
    await saveCsvProfile(user.id, account.id, "Simple", SIMPLE_CSV_PROFILE);
    drop("alice", "export-2.csv", fixture("csv/overlap-a.csv"), "Main");
    expect(await scan()).toMatchObject({ imported: 1, duplicate: 0 });
    expect(await count(account.id)).toBeGreaterThan(0);
    expect(names("alice", "review")).toEqual([]);
    expect(names("alice", "processed")).toHaveLength(2);
    const rows = await getDB().select().from(inboxFiles);
    expect(rows).toHaveLength(1);
    expect(rows[0]).toMatchObject({ status: "imported", reviewFile: null });
  });

  it("holds a file dropped again for review once more, keeping one copy in review", async () => {
    const { user } = await setup();
    drop("alice", "export.csv", fixture("csv/overlap-a.csv"), "Main");
    await scan();
    drop("alice", "again.csv", fixture("csv/overlap-a.csv"), "Main");
    expect(await scan()).toMatchObject({ review: 1, duplicate: 0 });
    const [file] = names("alice", "review");
    expect(names("alice", "review")).toHaveLength(1);
    expect(file).toMatch(/again\.csv$/);
    const rows = await getDB().select().from(inboxFiles);
    expect(rows).toHaveLength(1);
    expect(rows[0]).toMatchObject({ status: "review", reviewFile: file });
    expect(await startInboxReview(config, user, rows[0]!.id)).toMatch(
      /\/mapping$/,
    );
    drop("alice", "again.csv", fixture("csv/overlap-a.csv"), "Main");
    expect(await scan()).toMatchObject({ review: 1 });
    expect(names("alice", "review")).toEqual([file]);
  });

  it("does not show or let another user review an entry", async () => {
    const { user } = await setup();
    const other = await createTestUser();
    drop("alice", "export.csv", fixture("csv/overlap-a.csv"), "Main");
    await scan();
    const [entry] = await listInboxEntries(user.id);
    expect(await listInboxEntries(other.id)).toEqual([]);
    expect(
      (await getInboxView(other.id, other.username, config)).entries,
    ).toEqual([]);
    await expect(startInboxReview(config, other, entry!.id)).rejects.toThrow(
      /no longer waiting/,
    );
  });

  it("fails csv in the root and in a folder matching no account", async () => {
    await setup();
    drop("alice", "a.csv", fixture("csv/overlap-a.csv"));
    drop("alice", "b.csv", fixture("csv/overlap-b.csv"), "nonexistent");
    expect(await scan()).toMatchObject({ failed: 2 });
  });

  it("does not process the same file twice", async () => {
    const { account } = await setup();
    drop("alice", "one.xml", fixture("camt053/overlap-a.xml"));
    await scan();
    drop("alice", "copy.xml", fixture("camt053/overlap-a.xml"));
    const summary = await scan();
    expect(summary).toMatchObject({ duplicate: 1, imported: 0 });
    expect(await count(account.id)).toBe(5);
    expect(names("alice", "processed")).toHaveLength(2);
    expect(await getDB().select().from(inboxFiles)).toHaveLength(1);
  });

  it("imports a file again after its import was undone", async () => {
    const { user, account } = await setup();
    drop("alice", "one.xml", fixture("camt053/overlap-a.xml"));
    await scan();
    const [done] = await listRecentImports(user.id);
    await undoImport(user.id, done!.id);
    expect(await count(account.id)).toBe(0);
    drop("alice", "one.xml", fixture("camt053/overlap-a.xml"));
    expect(await scan()).toMatchObject({ imported: 1, duplicate: 0 });
    expect(await count(account.id)).toBe(5);
    const entries = await listInboxEntries(user.id);
    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({ status: "imported", newCount: 5 });
  });

  it("imports a file it once skipped as already imported after that import was undone", async () => {
    const { user, account } = await setup();
    const uploaded = await confirmImport(
      user.id,
      await uploadFixture(user.id, account.id, "camt053/overlap-a.xml"),
    );
    drop("alice", "one.xml", fixture("camt053/overlap-a.xml"));
    expect(await scan()).toMatchObject({ duplicate: 1, imported: 0 });
    await undoImport(user.id, uploaded.importId);
    drop("alice", "one.xml", fixture("camt053/overlap-a.xml"));
    expect(await scan()).toMatchObject({ imported: 1, duplicate: 0 });
    expect(await count(account.id)).toBe(5);
    expect((await listInboxEntries(user.id))[0]).toMatchObject({
      status: "imported",
    });
  });

  it("skips files that are still being written", async () => {
    const { account } = await setup();
    const path = drop(
      "alice",
      "growing.xml",
      fixture("camt053/overlap-a.xml"),
      undefined,
      2_000,
    );
    expect(await scan()).toMatchObject({ skipped: 1, imported: 0 });
    expect(existsSync(path)).toBe(true);
    expect(await count(account.id)).toBe(0);
    const t = new Date(NOW - 60_000);
    utimesSync(path, t, t);
    expect(await scan()).toMatchObject({ imported: 1 });
    expect(existsSync(path)).toBe(false);
  });

  it("ignores partial-download names and unsupported extensions", async () => {
    await setup();
    drop("alice", "x.xml.part", fixture("camt053/overlap-a.xml"));
    drop("alice", ".hidden.xml", fixture("camt053/overlap-a.xml"));
    drop("alice", "notes.pdf", new Uint8Array([1, 2, 3]));
    expect(await scan()).toMatchObject({
      imported: 0,
      failed: 0,
      skipped: 0,
    });
  });

  it("imports overlapping statements without duplicating transactions", async () => {
    const { account } = await setup();
    drop("alice", "a.xml", fixture("camt053/overlap-a.xml"));
    await scan();
    drop("alice", "b.xml", fixture("camt053/overlap-b.xml"));
    const summary = await scan();
    // Either imported cleanly or held back for review because of balance
    // warnings; in both cases no transaction exists twice.
    expect(summary.imported + summary.review).toBe(1);
    const rows = await getDB()
      .select({ id: transactions.externalId })
      .from(transactions)
      .where(eq(transactions.accountId, account.id));
    expect(new Set(rows.map((r) => r.id)).size).toBe(rows.length);
  });

  it("holds back a file whose preview has warnings instead of importing it", async () => {
    const { account } = await setup();
    drop(
      "alice",
      "first.xml",
      buildCamt({
        iban: EXAMPLE_IBAN,
        opening: { amount: "100.00", date: "2024-07-01" },
        closing: { amount: "110.00", date: "2024-07-05" },
        entries: [
          { date: "2024-07-02", amount: "10.00", sign: "CRDT", ref: "R1" },
        ],
      }),
    );
    await scan();
    drop(
      "alice",
      "gap.xml",
      buildCamt({
        iban: EXAMPLE_IBAN,
        opening: { amount: "500.00", date: "2024-08-01" },
        closing: { amount: "510.00", date: "2024-08-05" },
        entries: [
          { date: "2024-08-02", amount: "10.00", sign: "CRDT", ref: "R2" },
        ],
      }),
    );
    expect(await scan()).toMatchObject({ review: 1, imported: 0 });
    expect(await count(account.id)).toBe(1);
    expect(names("alice", "review")).toHaveLength(1);
  });

  it("leaves a file in place for the next scan when the account changed after the preview", async () => {
    const { account } = await setup();
    drop("alice", "stmt.xml", fixture("camt053/overlap-a.xml"));
    afterPreview = {
      skip: 1,
      run: async () => {
        await getDB()
          .update(accounts)
          .set({ currency: "EUR" })
          .where(eq(accounts.id, account.id));
      },
    };
    expect(await scan()).toMatchObject({ skipped: 1, failed: 0, imported: 0 });
    expect(names("alice", "failed")).toEqual([]);
    expect(readdirSync(join(config.dir, "alice"))).toContain("stmt.xml");
    expect(await count(account.id)).toBe(0);
  });

  it("moves a file to failed when trades move cash on the account", async () => {
    const { account } = await setup();
    await getDB()
      .update(accounts)
      .set({ tradesMoveCash: true })
      .where(eq(accounts.id, account.id));
    drop("alice", "stmt.xml", fixture("camt053/overlap-a.xml"));
    expect(await scan()).toMatchObject({ failed: 1, imported: 0 });
    expect(names("alice", "failed").length).toBeGreaterThan(0);
    expect(await count(account.id)).toBe(0);
  });

  it("only looks at the folder of each user", async () => {
    await setup();
    const bob = await createTestUser({ username: "bob" });
    const bobAccount = await seedAccount(bob.id, {
      name: "Bob",
      iban: EXAMPLE_IBAN,
    });
    drop("bob", "stmt.xml", fixture("camt053/overlap-a.xml"));
    await scan();
    expect(await count(bobAccount.id)).toBe(5);
    expect(names("alice", "processed")).toHaveLength(0);
  });
});

describe("one file for several accounts", () => {
  const entry = (ref: string) => ({
    date: "2024-07-02",
    amount: "10.00",
    sign: "CRDT" as const,
    ref,
  });
  const both = () =>
    buildCamtMulti([
      { iban: EXAMPLE_IBAN, entries: [entry("A1")] },
      { iban: EXAMPLE_IBAN_THIRD, entries: [entry("B1"), entry("B2")] },
    ]);

  async function twoAccounts() {
    const { user, account: main } = await setup();
    const savings = await seedAccount(user.id, {
      name: "Savings",
      iban: EXAMPLE_IBAN_THIRD,
    });
    return { user, main, savings };
  }

  async function saveCsvProfiles(userId: string, ...accountIds: string[]) {
    for (const id of accountIds) {
      await saveCsvProfile(userId, id, "Simple", SIMPLE_CSV_PROFILE);
    }
  }

  const reviewEntry = async (userId: string) => {
    const [entry, ...others] = await listInboxEntries(userId);
    expect(others).toEqual([]);
    return entry!;
  };

  it("imports it into each account whose folder it is dropped into", async () => {
    const { main, savings } = await twoAccounts();
    drop("alice", "all.xml", both(), "Main");
    expect(await scan()).toMatchObject({ imported: 1 });
    drop("alice", "all.xml", both(), "Savings");
    expect(await scan()).toMatchObject({ imported: 1, duplicate: 0 });
    expect(await count(main.id)).toBe(1);
    expect(await count(savings.id)).toBe(2);

    drop("alice", "all.xml", both(), "Main");
    drop("alice", "all.xml", both(), "Savings");
    expect(await scan()).toMatchObject({ duplicate: 2, imported: 0 });
    expect(await count(main.id)).toBe(1);
    expect(await count(savings.id)).toBe(2);
  });

  it("imports into one account again after that import was undone", async () => {
    const { user, main, savings } = await twoAccounts();
    drop("alice", "all.xml", both(), "Main");
    await scan();
    drop("alice", "all.xml", both(), "Savings");
    await scan();
    const mine = (await listRecentImports(user.id)).find(
      (i) => i.accountId === main.id,
    )!;
    await undoImport(user.id, mine.id);
    drop("alice", "all.xml", both(), "Main");
    expect(await scan()).toMatchObject({ imported: 1, duplicate: 0 });
    expect(await count(main.id)).toBe(1);
    expect(await count(savings.id)).toBe(2);
  });

  it("says so when the folder of a repeat matches no account", async () => {
    const { main } = await twoAccounts();
    drop("alice", "all.xml", both(), "Main");
    await scan();
    drop("alice", "all.xml", both(), "Savngs");
    expect(await scan()).toMatchObject({ failed: 1, duplicate: 0 });
    expect(await count(main.id)).toBe(1);
  });

  /** The statement for Savings does not follow on from its last known balance. */
  const withGap = () =>
    buildCamtMulti([
      { iban: EXAMPLE_IBAN, entries: [entry("A1")] },
      {
        iban: EXAMPLE_IBAN_THIRD,
        opening: { amount: "500.00", date: "2024-07-01" },
        closing: { amount: "510.00", date: "2024-07-05" },
        entries: [entry("B1")],
      },
    ]);

  const importSavingsBefore = async () => {
    drop(
      "alice",
      "first.xml",
      buildCamt({
        iban: EXAMPLE_IBAN_THIRD,
        opening: { amount: "100.00", date: "2024-06-01" },
        closing: { amount: "110.00", date: "2024-06-05" },
        entries: [{ ...entry("B0"), date: "2024-06-02" }],
      }),
    );
    expect(await scan()).toMatchObject({ imported: 1 });
    await getDB().delete(inboxFiles);
  };

  it("imports for one account without losing the other's pending review", async () => {
    const { user, main, savings } = await twoAccounts();
    await importSavingsBefore();
    drop("alice", "a.xml", withGap(), "Savings");
    expect(await scan()).toMatchObject({ review: 1 });
    drop("alice", "a.xml", withGap(), "Main");
    expect(await scan()).toMatchObject({ imported: 1, duplicate: 0 });
    expect(await count(main.id)).toBe(1);
    await scan();
    expect(await reviewEntry(user.id)).toMatchObject({
      status: "review",
      accountName: "Savings",
    });
    expect(names("alice", "review")).toHaveLength(1);

    drop("alice", "a.xml", withGap(), "Main");
    expect(await scan()).toMatchObject({ duplicate: 1 });
    expect((await reviewEntry(user.id)).status).toBe("review");

    const target = await startInboxReview(
      config,
      user,
      (await reviewEntry(user.id)).id,
    );
    await confirmImport(user.id, target.split("/")[2]!);
    await scan();
    expect((await reviewEntry(user.id)).status).toBe("imported");
    expect(names("alice", "review")).toEqual([]);
    expect(await count(savings.id)).toBe(2);
  });

  it("does not import a file that names no account into a second one", async () => {
    const { user, main, savings } = await twoAccounts();
    await saveCsvProfiles(user.id, main.id, savings.id);
    drop("alice", "a.csv", fixture("csv/overlap-a.csv"), "Main");
    expect(await scan()).toMatchObject({ imported: 1 });
    drop("alice", "a.csv", fixture("csv/overlap-a.csv"), "Savings");
    expect(await scan()).toMatchObject({ duplicate: 1, imported: 0 });
    expect(await count(savings.id)).toBe(0);
  });

  it("moves the review of a file that names no account to the folder it is dropped into next", async () => {
    const { user } = await twoAccounts();
    drop("alice", "a.csv", fixture("csv/overlap-a.csv"), "Savings");
    await scan();
    const second = drop("alice", "a.csv", fixture("csv/overlap-a.csv"), "Main");
    expect(await scan()).toMatchObject({ review: 1, skipped: 0 });
    expect(existsSync(second)).toBe(false);
    expect((await reviewEntry(user.id)).accountName).toBe("Main");
    expect(names("alice", "review")).toHaveLength(1);
  });

  it("does not wait for a review that can no longer be done", async () => {
    const { user, main } = await twoAccounts();
    await importSavingsBefore();
    drop("alice", "a.xml", withGap(), "Savings");
    await scan();
    for (const file of names("alice", "review")) {
      rmSync(join(config.dir, "alice", "review", file));
    }
    drop("alice", "a.xml", withGap(), "Main");
    expect(await scan()).toMatchObject({ imported: 1, skipped: 0 });
    expect(await reviewEntry(user.id)).toMatchObject({
      status: "imported",
      accountName: "Main",
    });
    expect(await count(main.id)).toBe(1);
  });
});
