import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import { listChanges, revertChange, revertChanges } from "$lib/server/audit";
import { deleteUser } from "$lib/server/auth/users";
import {
  balanceSnapshots,
  getDB,
  pensionCertificates,
  pensionEarlyValues,
  pensionProfiles,
  transaction,
} from "$lib/server/db";
import {
  createSnapshot,
  deleteAccount,
  deleteSnapshot,
  listAccounts,
  updateAccount,
} from "$lib/server/ledger";
import { createTestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import { seedAccount } from "$lib/testing/ledger";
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

useTestDB();

const TAKEN = "This account already has a certificate of this date.";
const early = [
  { age: 60, capital: minor(30_000_000), yearlyPension: minor(1_400_000) },
  { age: 63, capital: minor(35_000_000), yearlyPension: minor(1_700_000) },
];

const balances = async () =>
  (await getDB().select().from(balanceSnapshots)).map((s) => [
    s.date,
    s.amount,
  ]);

async function setup() {
  const user = await createTestUser();
  const account = await seedPensionAccount(user.id);
  return { userId: user.id, accountId: account.id };
}

const list = async (userId: string) => await listCertificates(userId, null);

describe("saveCertificate", () => {
  it("stores the certificate with its early values and records the balance", async () => {
    const { userId, accountId } = await setup();
    const saved = await saveCertificate(
      userId,
      certificateInput(accountId, { early, maxBuyIn: minor(0) }),
    );
    expect(saved).toEqual({
      certificateId: saved.certificateId,
      accountId,
      balanceKept: false,
    });
    expect(await list(userId)).toEqual([
      {
        id: saved.certificateId,
        accountId,
        accountName: "Pension Fund",
        asOf: "2026-01-01",
        savings: 10_000_000,
        projected: 40_000_000,
        interestBps: 125,
        yearlyPension: 2_000_000,
        maxBuyIn: 0,
        homeWithdrawal: null,
        early,
        problem: null,
      },
    ]);
    expect(await balances()).toEqual([["2026-01-01", 10_000_000]]);
  });

  it("keeps a different balance of that day and says so", async () => {
    const { userId, accountId } = await setup();
    await createSnapshot(userId, accountId, {
      date: "2026-01-01",
      amount: minor(9_000_000),
      note: null,
    });
    const saved = await saveCertificate(userId, certificateInput(accountId));
    expect(saved.balanceKept).toBe(true);
    expect(await balances()).toEqual([["2026-01-01", 9_000_000]]);
  });

  it("adds nothing when the balance of that day is the same", async () => {
    const { userId, accountId } = await setup();
    await createSnapshot(userId, accountId, {
      date: "2026-01-01",
      amount: minor(10_000_000),
      note: null,
    });
    const saved = await saveCertificate(userId, certificateInput(accountId));
    expect(saved.balanceKept).toBe(false);
    expect(await balances()).toHaveLength(1);
  });

  it("creates the pension account it was given a name for", async () => {
    const user = await createTestUser();
    const saved = await saveCertificate(user.id, {
      ...certificateInput(""),
      accountId: null,
      accountName: "Second Fund",
    });
    const [account] = await listAccounts(user.id, "2026-02-01");
    expect(account).toMatchObject({
      id: saved.accountId,
      name: "Second Fund",
      type: "pension",
      currency: "CHF",
      balance: 10_000_000,
    });
  });

  it("creates no account when the certificate is refused", async () => {
    const user = await createTestUser();
    await expect(
      saveCertificate(user.id, {
        ...certificateInput(""),
        accountId: null,
        accountName: "Second Fund",
        projected: minor(5_000_000),
      }),
    ).rejects.toMatchObject({ field: "projected" });
    expect(await listAccounts(user.id, "2026-02-01")).toEqual([]);
  });

  it("refuses a second certificate of the same account and day", async () => {
    const { userId, accountId } = await setup();
    await saveCertificate(userId, certificateInput(accountId));
    await expect(
      saveCertificate(userId, certificateInput(accountId)),
    ).rejects.toMatchObject({ message: TAKEN, field: "asOf" });

    const later = await saveCertificate(
      userId,
      certificateInput(accountId, { asOf: "2026-02-01" }),
    );
    await expect(
      saveCertificate(
        userId,
        certificateInput(accountId, { id: later.certificateId }),
      ),
    ).rejects.toMatchObject({ message: TAKEN, field: "asOf" });
    expect(await list(userId)).toHaveLength(2);
  });

  it("lets only one of two saves at once have the day", async () => {
    const { userId, accountId } = await setup();
    const results = await Promise.allSettled([
      saveCertificate(userId, certificateInput(accountId)),
      saveCertificate(userId, certificateInput(accountId)),
    ]);
    expect(results.map((r) => r.status).sort()).toEqual([
      "fulfilled",
      "rejected",
    ]);
    expect(results.find((r) => r.status === "rejected")).toMatchObject({
      reason: { message: TAKEN },
    });
  });

  it("replaces the early values on update", async () => {
    const { userId, accountId } = await setup();
    const { certificateId } = await saveCertificate(
      userId,
      certificateInput(accountId, { early }),
    );
    const next = [{ age: 62, capital: minor(33_000_000), yearlyPension: null }];
    await saveCertificate(
      userId,
      certificateInput(accountId, {
        id: certificateId,
        yearlyPension: null,
        early: next,
      }),
    );
    const [certificate] = await list(userId);
    expect(certificate!.early).toEqual(next);
    expect(await getDB().select().from(pensionEarlyValues)).toHaveLength(1);
  });

  it.each([
    [{ projected: minor(10_000_000) }, "projected", /lower than today/],
    [{ asOf: "2051-01-01" }, "asOf", /after your 65th birthday/],
    [
      {
        early: [{ ...early[0]!, capital: minor(50_000_000) }],
      },
      "earlyCapital",
      /cannot be higher at an earlier age/,
    ],
  ])("refuses numbers that do not fit: %o", async (over, field, message) => {
    const { userId, accountId } = await setup();
    await saveProfile(userId, profileInput());
    await expect(
      saveCertificate(userId, certificateInput(accountId, over)),
    ).rejects.toMatchObject({
      field,
      message: expect.stringMatching(message),
    });
    expect(await list(userId)).toEqual([]);
    expect(await balances()).toEqual([]);
  });

  it("checks what needs the birth month once it is known", async () => {
    const { userId, accountId } = await setup();
    await saveCertificate(
      userId,
      certificateInput(accountId, { projected: minor(10_500_000) }),
    );
    expect((await listCertificates(userId, null))[0]!.problem).toBeNull();
    expect((await listCertificates(userId, "1985-04"))[0]!.problem).toBe(
      "projected_too_low",
    );
  });

  it("refuses accounts that are not a CHF pension account of the user", async () => {
    const { userId, accountId } = await setup();
    const other = await createTestUser();
    await expect(
      saveCertificate(other.id, certificateInput(accountId)),
    ).rejects.toMatchObject({ code: "not_found" });

    const current = await seedAccount(userId, { name: "Current" });
    const euros = await seedPensionAccount(userId, {
      name: "Abroad",
      currency: "EUR",
    });
    for (const id of [current.id, euros.id]) {
      await expect(
        saveCertificate(userId, certificateInput(id)),
      ).rejects.toMatchObject({
        field: "accountId",
        message: "Choose a pension account in CHF.",
      });
    }
    expect(await getDB().select().from(pensionCertificates)).toEqual([]);
  });

  it("refuses another user's certificate and hides it", async () => {
    const { userId, accountId } = await setup();
    const { certificateId } = await saveCertificate(
      userId,
      certificateInput(accountId, { early }),
    );
    const other = await createTestUser();
    const theirs = await seedPensionAccount(other.id);
    await expect(
      saveCertificate(
        other.id,
        certificateInput(theirs.id, { id: certificateId }),
      ),
    ).rejects.toMatchObject({ code: "not_found" });
    await expect(
      deleteCertificate(other.id, certificateId),
    ).rejects.toMatchObject({ code: "not_found" });
    expect(await list(other.id)).toEqual([]);
    expect(await list(userId)).toHaveLength(1);
  });
});

describe("correcting a certificate", () => {
  const OURS = "From the pension certificate";

  const recorded = async () =>
    (await getDB().select().from(balanceSnapshots))
      .map((s) => [s.accountId, s.date, s.amount, s.note])
      .sort((a, b) => String(a[1]).localeCompare(String(b[1])));

  const actions = async (userId: string) =>
    (await listChanges(userId, { limit: 50 })).items.map((e) => e.action);

  async function saved() {
    const { userId, accountId } = await setup();
    const { certificateId } = await saveCertificate(
      userId,
      certificateInput(accountId),
    );
    const before = (await actions(userId)).length;
    const correct = (over: Parameters<typeof certificateInput>[1]) =>
      saveCertificate(
        userId,
        certificateInput(accountId, { id: certificateId, ...over }),
      );
    const added = async () => {
      const all = await actions(userId);
      return all.slice(0, all.length - before);
    };
    return { userId, accountId, correct, added };
  }

  /** The user replaces what the certificate recorded with a balance of their own. */
  async function retype(
    userId: string,
    accountId: string,
    amount: number,
    note: string | null,
  ) {
    const [ours] = await getDB().select().from(balanceSnapshots);
    await deleteSnapshot(userId, ours!.id);
    await createSnapshot(userId, accountId, {
      date: ours!.date,
      amount: minor(amount),
      note,
    });
  }

  it("moves the balance it recorded to a corrected amount", async () => {
    const { accountId, correct, added } = await saved();
    const result = await correct({ savings: minor(11_000_000) });
    expect(result.balanceKept).toBe(false);
    expect(await recorded()).toEqual([
      [accountId, "2026-01-01", 11_000_000, OURS],
    ]);
    expect(await added()).toEqual([
      "pension_certificate.update",
      "snapshot.create",
      "snapshot.delete",
    ]);
  });

  it("moves it to a corrected date", async () => {
    const { accountId, correct } = await saved();
    const result = await correct({ asOf: "2025-12-31" });
    expect(result.balanceKept).toBe(false);
    expect(await recorded()).toEqual([
      [accountId, "2025-12-31", 10_000_000, OURS],
    ]);
  });

  it("moves it to another account", async () => {
    const { userId, correct } = await saved();
    const other = await seedPensionAccount(userId, { name: "Other Fund" });
    const result = await correct({ accountId: other.id });
    expect(result.balanceKept).toBe(false);
    expect(await recorded()).toEqual([
      [other.id, "2026-01-01", 10_000_000, OURS],
    ]);
  });

  it.each([
    [9_000_000, true],
    [10_000_000, false],
  ])(
    "leaves the balance of a taken day (%i) and removes its own",
    async (amount, balanceKept) => {
      const { userId, accountId, correct } = await saved();
      await createSnapshot(userId, accountId, {
        date: "2025-12-31",
        amount: minor(amount),
        note: null,
      });
      const result = await correct({ asOf: "2025-12-31" });
      expect(result.balanceKept).toBe(balanceKept);
      expect(await recorded()).toEqual([
        [accountId, "2025-12-31", amount, null],
      ]);
    },
  );

  it.each([
    [9_500_000, null],
    [10_000_000, null],
    [10_000_000, "Checked myself"],
    [9_500_000, OURS],
  ])(
    "never touches a balance the user typed (%i, %s)",
    async (amount, note) => {
      const { userId, accountId, correct } = await saved();
      await retype(userId, accountId, amount, note);

      const same = await correct({ savings: minor(11_000_000) });
      expect(same.balanceKept).toBe(true);
      expect(await recorded()).toEqual([
        [accountId, "2026-01-01", amount, note],
      ]);

      const moved = await correct({
        asOf: "2026-02-01",
        savings: minor(11_000_000),
      });
      expect(moved.balanceKept).toBe(false);
      expect(await recorded()).toEqual([
        [accountId, "2026-01-01", amount, note],
        [accountId, "2026-02-01", 11_000_000, OURS],
      ]);
    },
  );

  it("moves nothing when the correction is not saved", async () => {
    const { userId, correct, added } = await saved();
    const before = await recorded();
    await expect(
      transaction(async () => {
        await correct({ savings: minor(11_000_000) });
        throw new Error("later step failed");
      }),
    ).rejects.toThrow("later step failed");
    expect(await recorded()).toEqual(before);
    expect((await list(userId))[0]!.savings).toBe(10_000_000);
    expect(await added()).toEqual([]);
  });

  it("leaves the balance alone when something else changes", async () => {
    const { correct, added } = await saved();
    const before = await getDB().select().from(balanceSnapshots);
    expect((await correct({ maxBuyIn: minor(100) })).balanceKept).toBe(false);
    expect(await getDB().select().from(balanceSnapshots)).toEqual(before);
    expect(await added()).toEqual(["pension_certificate.update"]);
  });

  it("can be undone, the certificate and the balance", async () => {
    const { userId, accountId, correct } = await saved();
    await correct({ savings: minor(11_000_000), asOf: "2025-12-31" });
    const [update, create, remove] = (await listChanges(userId, { limit: 3 }))
      .items;

    await revertChange(userId, update!.id);
    expect((await list(userId))[0]).toMatchObject({
      asOf: "2026-01-01",
      savings: 10_000_000,
    });
    expect(await recorded()).toEqual([
      [accountId, "2025-12-31", 11_000_000, OURS],
    ]);

    await revertChange(userId, create!.id);
    expect(await recorded()).toEqual([]);
    await revertChange(userId, remove!.id);
    expect(await recorded()).toEqual([
      [accountId, "2026-01-01", 10_000_000, OURS],
    ]);
  });

  it("can be undone in one go when only the amount was wrong", async () => {
    const { userId, accountId, correct } = await saved();
    await correct({ savings: minor(11_000_000) });
    const entries = (await listChanges(userId, { limit: 3 })).items;
    const result = await revertChanges(
      userId,
      entries.map((e) => e.id),
    );
    expect(result.stoppedAt).toBeNull();
    expect((await list(userId))[0]!.savings).toBe(10_000_000);
    expect(await recorded()).toEqual([
      [accountId, "2026-01-01", 10_000_000, OURS],
    ]);
  });
});

describe("removing", () => {
  async function stored() {
    const { userId, accountId } = await setup();
    const { certificateId } = await saveCertificate(
      userId,
      certificateInput(accountId, { early }),
    );
    return { userId, accountId, certificateId };
  }

  const rows = async () => [
    (await getDB().select().from(pensionCertificates)).length,
    (await getDB().select().from(pensionEarlyValues)).length,
  ];

  it("deletes a certificate with its early values and keeps the balance", async () => {
    const { userId, certificateId } = await stored();
    await deleteCertificate(userId, certificateId);
    expect(await rows()).toEqual([0, 0]);
    expect(await balances()).toEqual([["2026-01-01", 10_000_000]]);
  });

  it("goes with its account", async () => {
    const { userId, accountId } = await stored();
    await deleteAccount(userId, accountId);
    expect(await rows()).toEqual([0, 0]);
  });

  it("goes with its user", async () => {
    const admin = await createTestUser({ role: "admin" });
    const { userId } = await stored();
    await saveProfile(userId, profileInput());
    await deleteUser(admin.id, userId);
    expect(await rows()).toEqual([0, 0]);
    expect(await getDB().select().from(pensionProfiles)).toEqual([]);
    expect(await getProfile(admin.id)).toMatchObject({ birthMonth: null });
  });

  it.each([
    [{ type: "savings" as const }, "type"],
    [{ currency: "EUR" }, "currency"],
  ])("keeps the account a pension account in CHF: %o", async (over, field) => {
    const { userId, accountId } = await stored();
    await getDB().delete(balanceSnapshots);
    const [account] = await listAccounts(userId, "2026-02-01");
    const input = {
      institutionId: null,
      name: account!.name,
      type: account!.type,
      currency: account!.currency,
      iban: null,
      contractNumber: null,
      depositIban: null,
      openingBalance: account!.openingBalance,
      openingDate: null,
      noticeMonths: null,
      freeWithdrawal: null,
      freeWithdrawalPeriod: null,
      shareBps: 10_000,
      sharedWith: null,
      sortOrder: null,
      fillFromTransfers: false,
      tradesMoveCash: false,
    };
    await expect(
      updateAccount(userId, accountId, { ...input, ...over }),
    ).rejects.toMatchObject({
      field,
      message: `The ${field} cannot change while the account has pension certificates.`,
    });
    await updateAccount(userId, accountId, { ...input, name: "Renamed" });
  });
});

describe("saveProfile", () => {
  it("is one row per user and invisible to others", async () => {
    const user = await createTestUser();
    await saveProfile(user.id, profileInput());
    await saveProfile(user.id, profileInput({ birthMonth: "1970-01" }));
    expect(await getDB().select().from(pensionProfiles)).toHaveLength(1);
    expect(await getProfile(user.id)).toEqual(
      profileInput({ birthMonth: "1970-01" }),
    );
    const other = await createTestUser();
    expect(await getProfile(other.id)).toEqual({
      birthMonth: null,
      ahvSource: null,
      ahvMonthly: null,
      ahvIncome: null,
      ahvMissingYears: 0,
      monthlySpending: null,
    });
  });
});
