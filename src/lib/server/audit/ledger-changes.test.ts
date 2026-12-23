import { describe, expect, it, vi } from "vitest";
import { minor } from "$lib/money";
import { revertChange } from "$lib/server/audit";
import { eq } from "drizzle-orm";
import {
  accounts,
  balanceSnapshots,
  csvProfiles,
  getDB,
  institutions,
  transactions,
  transfers,
} from "$lib/server/db";
import { saveCsvProfile } from "$lib/server/imports/profiles";
import {
  removeInstitutionLogo,
  setInstitutionLogo,
} from "$lib/server/ledger/logos";
import { deleteAccount } from "$lib/server/ledger/accounts";
import { createSnapshot, deleteSnapshot } from "$lib/server/ledger/snapshots";
import { linkTransfers } from "$lib/server/transfers";
import { linkManually, unlink } from "$lib/server/transfers/manual";
import { createTestUser } from "$lib/testing/auth";
import {
  asWeb,
  describeChanges,
  entriesOf,
  shownRows,
  type ChangeCase,
} from "$lib/testing/change-log";
import { useTestDB } from "$lib/testing/db";
import {
  EXAMPLE_IBAN,
  EXAMPLE_IBAN_OTHER,
} from "$lib/testing/fixtures/bill-identifiers";
import { SIMPLE_CSV_PROFILE } from "$lib/testing/imports";
import {
  seedAccount,
  seedImportedTransaction,
  seedInstitution,
} from "$lib/testing/ledger";

const logFails = vi.hoisted(() => ({ on: false }));
vi.mock("$lib/server/audit/record", async (original) => {
  const real = await original<typeof import("$lib/server/audit/record")>();
  const check = () => {
    if (logFails.on) throw new Error("log failed");
  };
  return {
    ...real,
    recordChange: async (...args: Parameters<typeof real.recordChange>) => {
      check();
      return await real.recordChange(...args);
    },
    recordUpdate: async (...args: Parameters<typeof real.recordUpdate>) => {
      check();
      return await real.recordUpdate(...args);
    },
  };
});

useTestDB();

const logo = (variant: number) =>
  new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, variant]);

async function payments(userId: string) {
  const from = await seedAccount(userId, { name: "Everyday" });
  const to = await seedAccount(userId, { name: "Savings" });
  const out = await seedImportedTransaction(userId, from.id, {
    amount: minor(-5_000),
  });
  const into = await seedImportedTransaction(userId, to.id, {
    amount: minor(5_000),
  });
  return { from, to, out, into };
}

const linkFields = ({
  from,
  to,
  out,
  into,
}: Awaited<ReturnType<typeof payments>>) => ({
  outTransactionId: out.id,
  inTransactionId: into.id,
  fromAccountId: from.id,
  toAccountId: to.id,
  status: "linked",
  method: "manual",
});

const cases: ChangeCase[] = [
  {
    action: "transfer.create",
    async arrange(userId) {
      const p = await payments(userId);
      return {
        act: () => linkManually(userId, p.out.id, p.into.id),
        expected: (id: string) => ({
          entityId: id,
          summary: "Everyday → Savings",
          before: null,
          after: linkFields(p),
        }),
      };
    },
  },
  {
    action: "transfer.delete",
    async arrange(userId) {
      const p = await payments(userId);
      const id = await linkManually(userId, p.out.id, p.into.id);
      return {
        act: () => unlink(userId, id),
        expected: () => ({
          entityId: id,
          before: linkFields(p),
          after: null,
        }),
      };
    },
  },
  {
    action: "csv_profile.create",
    async arrange(userId) {
      const account = await seedAccount(userId);
      return {
        act: () =>
          saveCsvProfile(userId, account.id, "Mine", SIMPLE_CSV_PROFILE),
        expected: () => ({
          summary: "Mine",
          after: {
            accountId: account.id,
            name: "Mine",
            profile: expect.any(String),
          },
        }),
      };
    },
  },
  {
    action: "csv_profile.update",
    async arrange(userId) {
      const account = await seedAccount(userId);
      await saveCsvProfile(userId, account.id, "Mine", SIMPLE_CSV_PROFILE);
      return {
        act: () =>
          saveCsvProfile(userId, account.id, "Renamed", SIMPLE_CSV_PROFILE),
        expected: () => ({
          summary: "Renamed",
          before: { name: "Mine" },
          after: { name: "Renamed" },
        }),
      };
    },
  },
  {
    action: "institution.update",
    async arrange(userId) {
      const bank = await seedInstitution(userId, "Example Bank");
      return {
        act: () => setInstitutionLogo(userId, bank.id, logo(1)),
        expected: (version: string) => ({
          entityId: bank.id,
          summary: "Example Bank",
          before: { logoVersion: null },
          after: { logoVersion: version },
        }),
      };
    },
  },
  {
    action: "institution.update",
    async arrange(userId) {
      const bank = await seedInstitution(userId, "Example Bank");
      const version = await setInstitutionLogo(userId, bank.id, logo(1));
      return {
        act: () => removeInstitutionLogo(userId, bank.id),
        expected: () => ({
          before: { logoVersion: version },
          after: { logoVersion: null },
        }),
      };
    },
  },
];

describeChanges(cases, {
  dump: async () => [
    await getDB().select().from(transfers),
    await getDB().select().from(transactions),
    await getDB().select().from(csvProfiles),
    await getDB().select().from(institutions),
  ],
  failLog: (on) => {
    logFails.on = on;
  },
});

const newest = async (userId: string) => (await entriesOf(userId))[0]!;

describe("what stays out of the log", () => {
  it("records nothing when a save changes nothing", async () => {
    const user = await createTestUser();
    const account = await seedAccount(user.id);
    const bank = await seedInstitution(user.id, "Example Bank");
    const save = async () => {
      await saveCsvProfile(user.id, account.id, "Mine", SIMPLE_CSV_PROFILE);
      await setInstitutionLogo(user.id, bank.id, logo(1));
    };
    await asWeb(user, save);
    const before = (await entriesOf(user.id)).length;
    await asWeb(user, save);
    expect(await entriesOf(user.id)).toHaveLength(before);
  });
});

describe("undo", () => {
  const row = async () => (await getDB().select().from(transfers))[0]!;

  it("unlinks an undone manual link and links an undone unlink again", async () => {
    const user = await createTestUser();
    const p = await payments(user.id);
    const id = await asWeb(user, () =>
      linkManually(user.id, p.out.id, p.into.id),
    );
    await revertChange(user.id, (await newest(user.id)).id);
    expect(await row()).toMatchObject({ id, status: "dismissed" });

    await asWeb(user, () => linkManually(user.id, p.out.id, p.into.id));
    const linked = await row();
    await asWeb(user, () => unlink(user.id, linked.id));
    await revertChange(user.id, (await newest(user.id)).id);
    expect(await row()).toMatchObject(linkFields(p));
    expect(await newest(user.id)).toMatchObject({ action: "transfer.create" });
  });

  it("refuses to undo a link that was unlinked since", async () => {
    const user = await createTestUser();
    const p = await payments(user.id);
    const id = await asWeb(user, () =>
      linkManually(user.id, p.out.id, p.into.id),
    );
    const created = await newest(user.id);
    await asWeb(user, () => unlink(user.id, id));
    await expect(revertChange(user.id, created.id)).rejects.toMatchObject({
      reason: "conflict",
    });
  });

  it("cannot restore a link whose copied payment was deleted", async () => {
    const user = await createTestUser();
    const from = await seedAccount(user.id, { iban: EXAMPLE_IBAN });
    await seedAccount(user.id, {
      name: "Filled",
      iban: EXAMPLE_IBAN_OTHER,
      fillFromTransfers: true,
    });
    await seedImportedTransaction(user.id, from.id, {
      amount: minor(-5_000),
      counterpartyIban: EXAMPLE_IBAN_OTHER,
    });
    await linkTransfers(user.id);
    const linked = await row();
    await asWeb(user, () => unlink(user.id, linked.id));
    const entry = (await entriesOf(user.id)).find(
      (e) => e.action === "transfer.delete",
    )!;
    await expect(revertChange(user.id, entry.id)).rejects.toMatchObject({
      reason: "not_revertible",
    });
  });

  it("removes an undone CSV mapping and restores a changed one", async () => {
    const user = await createTestUser();
    const account = await seedAccount(user.id);
    const stored = () => getDB().select().from(csvProfiles);
    await asWeb(user, () =>
      saveCsvProfile(user.id, account.id, "Mine", SIMPLE_CSV_PROFILE),
    );
    const created = await newest(user.id);
    await asWeb(user, () =>
      saveCsvProfile(user.id, account.id, "Other", {
        ...SIMPLE_CSV_PROFILE,
        dateFormat: "DD.MM.YYYY",
      }),
    );
    const [first] = await stored();
    await revertChange(user.id, (await newest(user.id)).id);
    const [restored] = await stored();
    expect(restored!.name).toBe("Mine");
    expect(restored!.profile).not.toBe(first!.profile);
    await revertChange(user.id, created.id);
    expect(await stored()).toEqual([]);
  });

  describe("balances", () => {
    const stored = async () =>
      (await getDB().select().from(balanceSnapshots)).map((s) => [
        s.id,
        s.date,
        s.amount,
        s.note,
      ]);

    async function balance(currency = "CHF") {
      const user = await createTestUser();
      const account = await seedAccount(user.id, { currency });
      const add = () =>
        asWeb(user, () =>
          createSnapshot(user.id, account.id, {
            date: "2026-01-31",
            amount: minor(1234),
            note: "Counted",
          }),
        );
      const snapshot = await add();
      return { user, account, snapshot, add };
    }

    it("removes an undone one and restores a deleted one", async () => {
      const { user, snapshot } = await balance();
      const row = [snapshot.id, "2026-01-31", 1234, "Counted"];
      await asWeb(user, () => deleteSnapshot(user.id, snapshot.id));
      await revertChange(user.id, (await newest(user.id)).id);
      expect(await stored()).toEqual([row]);

      const created = (await entriesOf(user.id)).find(
        (e) => e.action === "snapshot.create" && e.revertOfEntryId === null,
      )!;
      await revertChange(user.id, created.id);
      expect(await stored()).toEqual([]);
    });

    it("refuses when the day has a balance again", async () => {
      const { user, snapshot, add } = await balance();
      await asWeb(user, () => deleteSnapshot(user.id, snapshot.id));
      const removed = await newest(user.id);
      await add();
      await expect(revertChange(user.id, removed.id)).rejects.toMatchObject({
        reason: "conflict",
        message: "A balance is already recorded for this date.",
      });
      expect(await stored()).toHaveLength(1);
    });

    it("refuses to remove one that is gone", async () => {
      const { user, snapshot } = await balance();
      const created = await newest(user.id);
      await deleteSnapshot(user.id, snapshot.id);
      await expect(revertChange(user.id, created.id)).rejects.toMatchObject({
        reason: "conflict",
        message: "The balance no longer exists.",
      });
    });

    it("refuses to restore into another currency or no account", async () => {
      const { user, account, snapshot } = await balance("EUR");
      await asWeb(user, () => deleteSnapshot(user.id, snapshot.id));
      const removed = await newest(user.id);
      expect(removed.before).toMatchObject({ currency: "EUR" });
      await getDB()
        .update(accounts)
        .set({ currency: "CHF" })
        .where(eq(accounts.id, account.id));
      await expect(revertChange(user.id, removed.id)).rejects.toMatchObject({
        reason: "conflict",
        message: "The account has another currency now.",
      });
      await deleteAccount(user.id, account.id);
      await expect(revertChange(user.id, removed.id)).rejects.toMatchObject({
        reason: "conflict",
        message: "The account of this balance no longer exists.",
      });
    });
  });

  it("is not offered for logos, and reads plainly", async () => {
    const user = await createTestUser();
    const bank = await seedInstitution(user.id, "Example Bank");
    await asWeb(user, () => setInstitutionLogo(user.id, bank.id, logo(1)));
    const logoEntry = await newest(user.id);
    await expect(revertChange(user.id, logoEntry.id)).rejects.toMatchObject({
      reason: "not_revertible",
    });
    expect(JSON.stringify(await shownRows(user.id, logoEntry))).toContain(
      "Image",
    );
  });
});
