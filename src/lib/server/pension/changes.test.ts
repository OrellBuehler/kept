import { describe, expect, it, vi } from "vitest";
import { minor } from "$lib/money";
import {
  listChanges,
  revertChange,
  type ChangeAction,
} from "$lib/server/audit";
import {
  accounts,
  balanceSnapshots,
  getDB,
  pensionCertificates,
  pensionEarlyValues,
  pensionProfiles,
} from "$lib/server/db";
import { createSnapshot, deleteAccount } from "$lib/server/ledger";
import { createTestUser } from "$lib/testing/auth";
import {
  asWeb,
  describeChanges,
  type ChangeCase,
} from "$lib/testing/change-log";
import { useTestDB } from "$lib/testing/db";
import {
  certificateInput,
  profileInput,
  seedPensionAccount,
} from "$lib/testing/pension";
import {
  deleteCertificate,
  listCertificates,
  saveCertificate,
} from "./certificates";
import { getProfile, saveProfile } from "./profile";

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

const early = [
  { age: 63, capital: minor(35_000_000), yearlyPension: minor(1_700_000) },
];

const fields = (accountId: string) => ({
  accountId,
  asOf: "2026-01-01",
  savings: 10_000_000,
  projected: 40_000_000,
  interestBps: 125,
  yearlyPension: 2_000_000,
  maxBuyIn: null,
  homeWithdrawal: null,
  early,
});

/** A pension account whose balance of the certificate's day exists already. */
async function account(userId: string) {
  const { id } = await seedPensionAccount(userId);
  await createSnapshot(userId, id, {
    date: "2026-01-01",
    amount: minor(10_000_000),
    note: null,
  });
  return id;
}

async function certificate(userId: string) {
  const accountId = await account(userId);
  const { certificateId } = await saveCertificate(
    userId,
    certificateInput(accountId, { early }),
  );
  return { accountId, certificateId };
}

const dated = "Pension Fund, 2026-01-01";

const cases: ChangeCase[] = [
  {
    action: "pension_certificate.create",
    async arrange(userId) {
      const accountId = await account(userId);
      return {
        act: () =>
          saveCertificate(userId, certificateInput(accountId, { early })),
        expected: (r: { certificateId: string }) => ({
          entityId: r.certificateId,
          summary: dated,
          before: null,
          after: fields(accountId),
        }),
      };
    },
  },
  {
    action: "pension_certificate.update",
    async arrange(userId) {
      const { accountId, certificateId } = await certificate(userId);
      return {
        act: () =>
          saveCertificate(
            userId,
            certificateInput(accountId, {
              id: certificateId,
              maxBuyIn: minor(500_000),
              early: [],
            }),
          ),
        expected: () => ({
          entityId: certificateId,
          summary: dated,
          before: { maxBuyIn: null, early },
          after: { maxBuyIn: 500_000, early: [] },
        }),
      };
    },
  },
  {
    action: "pension_certificate.delete",
    async arrange(userId) {
      const { accountId, certificateId } = await certificate(userId);
      return {
        act: () => deleteCertificate(userId, certificateId),
        expected: () => ({
          entityId: certificateId,
          summary: dated,
          before: { ...fields(accountId), createdAt: expect.any(Number) },
          after: null,
        }),
      };
    },
  },
  {
    action: "pension_profile.update",
    async arrange(userId) {
      await saveProfile(userId, profileInput());
      return {
        act: () =>
          saveProfile(
            userId,
            profileInput({ monthlySpending: minor(450_000) }),
          ),
        expected: () => ({
          before: { monthlySpending: null },
          after: { monthlySpending: 450_000 },
        }),
      };
    },
  },
];

describeChanges(cases, {
  failLog: (on) => (logFails.on = on),
  dump: async () => [
    await getDB().select().from(accounts),
    await getDB().select().from(balanceSnapshots),
    await getDB().select().from(pensionCertificates),
    await getDB().select().from(pensionEarlyValues),
    await getDB().select().from(pensionProfiles),
  ],
});

describe("undo", () => {
  const entry = async (userId: string, action: ChangeAction) =>
    (await listChanges(userId, { limit: 50 })).items.find(
      (e) => e.action === action,
    )!;
  const undo = async (user: { id: string }, action: ChangeAction) =>
    await asWeb(user, async () =>
      revertChange(user.id, (await entry(user.id, action)).id),
    );
  const stored = async (userId: string) => await listCertificates(userId, null);

  it("removes a new certificate and leaves its balance", async () => {
    const user = await createTestUser();
    const { id: accountId } = await seedPensionAccount(user.id);
    await asWeb(user, () =>
      saveCertificate(user.id, certificateInput(accountId, { early })),
    );
    await undo(user, "pension_certificate.create");
    expect(await stored(user.id)).toEqual([]);
    expect(await getDB().select().from(pensionEarlyValues)).toEqual([]);
    expect(await getDB().select().from(balanceSnapshots)).toHaveLength(1);
  });

  it("does not remove a certificate that was edited since", async () => {
    const user = await createTestUser();
    const { accountId, certificateId } = await asWeb(user, () =>
      certificate(user.id),
    );
    await saveCertificate(
      user.id,
      certificateInput(accountId, {
        id: certificateId,
        early: [{ ...early[0]!, capital: minor(36_000_000) }],
      }),
    );
    await expect(
      undo(user, "pension_certificate.create"),
    ).rejects.toMatchObject({ reason: "conflict" });
    expect(await stored(user.id)).toHaveLength(1);
  });

  it("restores the values and early values of an edit", async () => {
    const user = await createTestUser();
    const { accountId, certificateId } = await certificate(user.id);
    await asWeb(user, () =>
      saveCertificate(
        user.id,
        certificateInput(accountId, {
          id: certificateId,
          projected: minor(42_000_000),
          early: [],
        }),
      ),
    );
    await undo(user, "pension_certificate.update");
    expect((await stored(user.id))[0]).toMatchObject({
      projected: 40_000_000,
      early,
    });
  });

  it("brings a deleted certificate back, unless its day is taken", async () => {
    const user = await createTestUser();
    const { accountId, certificateId } = await certificate(user.id);
    await asWeb(user, () => deleteCertificate(user.id, certificateId));
    await undo(user, "pension_certificate.delete");
    expect(await stored(user.id)).toMatchObject([{ id: certificateId, early }]);

    await asWeb(user, () => deleteCertificate(user.id, certificateId));
    await saveCertificate(user.id, certificateInput(accountId));
    await expect(
      undo(user, "pension_certificate.delete"),
    ).rejects.toMatchObject({
      reason: "conflict",
      message: "This account already has a certificate of this date.",
    });
    expect(await stored(user.id)).toHaveLength(1);
  });

  it("cannot bring a certificate back without its account", async () => {
    const user = await createTestUser();
    const { accountId, certificateId } = await certificate(user.id);
    await asWeb(user, () => deleteCertificate(user.id, certificateId));
    await deleteAccount(user.id, accountId);
    await expect(
      undo(user, "pension_certificate.delete"),
    ).rejects.toMatchObject({ reason: "conflict" });
  });

  it("restores the pension details", async () => {
    const user = await createTestUser();
    await asWeb(user, () => saveProfile(user.id, profileInput()));
    await undo(user, "pension_profile.update");
    expect(await getProfile(user.id)).toMatchObject({
      birthMonth: null,
      ahvSource: null,
      ahvMonthly: null,
    });
  });

  it("does not restore pension details that were changed since", async () => {
    const user = await createTestUser();
    await asWeb(user, () => saveProfile(user.id, profileInput()));
    await saveProfile(user.id, profileInput({ birthMonth: "1990-01" }));
    const first = (await listChanges(user.id, { limit: 50 })).items.at(-1)!;
    await expect(
      asWeb(user, () => revertChange(user.id, first.id)),
    ).rejects.toMatchObject({ reason: "conflict" });
    expect(await getProfile(user.id)).toMatchObject({
      birthMonth: "1990-01",
    });
  });
});
