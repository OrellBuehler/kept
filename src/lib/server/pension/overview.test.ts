import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import { ahvYear, estimateAhvMonthly } from "$lib/pension";
import { archiveAccount } from "$lib/server/ledger";
import { createSnapshot } from "$lib/server/ledger/snapshots";
import { addManualContribution, setValues } from "$lib/server/pillar3a";
import { createTestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import { seedAccount, seedImportedTransaction } from "$lib/testing/ledger";
import {
  certificateInput,
  profileInput,
  seedPensionAccount,
} from "$lib/testing/pension";
import { seedPillar3aAccount, seedPortfolio } from "$lib/testing/pillar3a";
import { saveCertificate } from "./certificates";
import { pensionOverview } from "./overview";
import { saveProfile } from "./profile";
import type { PensionQuery } from "./schemas";

useTestDB();

const TODAY = "2027-03-01";
const query = (over: Partial<PensionQuery> = {}): PensionQuery => ({
  age: null,
  lumpBps: 0,
  buyIn: minor(0),
  ...over,
});
const overview = async (userId: string, over: Partial<PensionQuery> = {}) =>
  await pensionOverview(userId, TODAY, query(over));

const newUser = async () => (await createTestUser()).id;

async function fund(
  userId: string,
  name: string,
  over: Parameters<typeof certificateInput>[1] = {},
) {
  const account = await seedPensionAccount(userId, { name });
  const saved = await saveCertificate(
    userId,
    certificateInput(account.id, over),
  );
  return { accountId: account.id, certificateId: saved.certificateId };
}

async function spend(
  userId: string,
  accountId: string,
  bookingDate: string,
  amount: number,
) {
  await seedImportedTransaction(userId, accountId, {
    bookingDate,
    amount: minor(amount),
  });
}

describe("missing", () => {
  it("lists what is not there, in this order", async () => {
    const userId = await newUser();
    expect(await overview(userId)).toEqual({
      today: TODAY,
      profile: {
        birthMonth: null,
        ahvSource: null,
        ahvMonthly: null,
        ahvIncome: null,
        ahvMissingYears: 0,
        monthlySpending: null,
      },
      accounts: [],
      certificates: [],
      current: [],
      uncounted: [],
      spending: null,
      pillar3a: { value: 0, yearly: 0 },
      ahv: null,
      ages: [],
      input: null,
      scenario: {
        age: 65,
        lumpBps: 0,
        buyIn: 0,
        maxBuyIn: null,
        buyInAccountId: null,
      },
      projection: null,
      missing: ["certificate", "birthMonth", "ahv"],
    });

    await saveProfile(
      userId,
      profileInput({ ahvSource: null, ahvMonthly: null }),
    );
    expect((await overview(userId)).missing).toEqual(["certificate", "ahv"]);
  });

  it("projects AHV and 3a before there is a certificate", async () => {
    const userId = await newUser();
    await saveProfile(userId, profileInput());
    const data = await overview(userId);
    expect(data.missing).toEqual(["certificate"]);
    expect(data.ages).toEqual([65]);
    expect(data.input?.funds).toEqual([]);
    expect(data.projection?.phases.at(-1)).toMatchObject({
      ahv: expect.any(Number),
      pensionFund: 0,
    });
  });

  it("shows the certificates while the birth month is missing", async () => {
    const userId = await newUser();
    const { certificateId } = await fund(userId, "Pension Fund");
    const data = await overview(userId);
    expect(data.current).toEqual([certificateId]);
    expect(data.input).toBeNull();
    expect(data.projection).toBeNull();
    expect(data.missing).toEqual(["birthMonth", "ahv"]);
  });
});

describe("funds", () => {
  it("counts the newest certificate of every account that is not archived", async () => {
    const userId = await newUser();
    await saveProfile(userId, profileInput());
    const first = await fund(userId, "Fund A", { asOf: "2025-01-01" });
    const newer = await saveCertificate(
      userId,
      certificateInput(first.accountId, { asOf: "2027-01-01" }),
    );
    const second = await fund(userId, "Fund B");
    const gone = await fund(userId, "Fund C");
    await archiveAccount(userId, gone.accountId);
    await seedPensionAccount(userId, { name: "Fund D" });
    await seedAccount(userId, { name: "Current" });

    const data = await overview(userId);
    expect(data.accounts.map((a) => [a.name, a.archived])).toEqual([
      ["Fund A", false],
      ["Fund B", false],
      ["Fund C", true],
      ["Fund D", false],
    ]);
    expect(data.certificates.map((c) => [c.asOf, c.accountName])).toEqual([
      ["2027-01-01", "Fund A"],
      ["2026-01-01", "Fund B"],
      ["2026-01-01", "Fund C"],
      ["2025-01-01", "Fund A"],
    ]);
    expect(data.current).toEqual([newer.certificateId, second.certificateId]);
    expect(data.input?.funds.map((f) => f.accountId)).toEqual([
      first.accountId,
      second.accountId,
    ]);
    expect(data.uncounted).toEqual([]);
    expect(data.missing).toEqual([]);
  });

  it("does not count a fund whose balance is zero since, and says so", async () => {
    const userId = await newUser();
    await saveProfile(userId, profileInput());
    const old = await fund(userId, "Old fund", { asOf: "2025-01-01" });
    const now = await fund(userId, "New fund");
    expect((await overview(userId)).current).toHaveLength(2);

    await createSnapshot(userId, old.accountId, {
      date: "2026-06-30",
      amount: minor(0),
      note: null,
    });
    const data = await overview(userId);
    expect(data.current).toEqual([now.certificateId]);
    expect(data.input?.funds.map((f) => f.accountId)).toEqual([now.accountId]);
    expect(data.uncounted).toEqual([
      { accountId: old.accountId, name: "Old fund", reason: "empty" },
    ]);
  });

  it("counts a certificate that starts later, before its balance does", async () => {
    const userId = await newUser();
    const { certificateId } = await fund(userId, "Pension Fund", {
      asOf: "2027-04-01",
    });
    const data = await overview(userId);
    expect(data.current).toEqual([certificateId]);
    expect(data.uncounted).toEqual([]);
  });

  it("counts a new fund that has no savings yet", async () => {
    const userId = await newUser();
    const { certificateId } = await fund(userId, "Pension Fund", {
      savings: minor(0),
    });
    expect((await overview(userId)).current).toEqual([certificateId]);
  });

  it("names the accounts with money but no certificate", async () => {
    const userId = await newUser();
    await fund(userId, "Pension Fund");
    const vested = await seedPensionAccount(userId, {
      name: "Vested benefits",
    });
    await createSnapshot(userId, vested.id, {
      date: "2026-01-01",
      amount: minor(5_000_000),
      note: null,
    });
    const names = async () => (await overview(userId)).uncounted;
    expect(await names()).toEqual([
      {
        accountId: vested.id,
        name: "Vested benefits",
        reason: "no_certificate",
      },
    ]);
    await archiveAccount(userId, vested.id);
    expect(await names()).toEqual([]);
  });

  it("offers the ages every certificate covers and falls back to 65", async () => {
    const userId = await newUser();
    await saveProfile(userId, profileInput());
    const early = (age: number) => ({
      age,
      capital: minor(30_000_000),
      yearlyPension: minor(1_400_000),
    });
    await fund(userId, "Fund A", { early: [early(60), early(63)] });
    expect((await overview(userId)).ages).toEqual([60, 61, 62, 63, 64, 65]);
    await fund(userId, "Fund B", { early: [early(62)] });
    expect((await overview(userId)).ages).toEqual([62, 63, 64, 65]);

    const chosen = await overview(userId, { age: 63 });
    expect(chosen.scenario.age).toBe(63);
    expect(chosen.projection?.warnings).toContain("ahv_until_65");
    expect(chosen.input?.retirementAge).toBe(65);
    expect((await overview(userId, { age: 61 })).scenario.age).toBe(65);
  });

  it("puts the buy-in where the most is allowed, up to that amount", async () => {
    const userId = await newUser();
    await saveProfile(userId, profileInput({ birthMonth: "1964-06" }));
    await fund(userId, "Fund A", {
      maxBuyIn: minor(1_000_000),
      homeWithdrawal: minor(2_000_000),
    });
    const larger = await fund(userId, "Fund B", {
      maxBuyIn: minor(3_000_000),
    });

    const plain = await overview(userId);
    expect(plain.scenario).toMatchObject({
      buyIn: 0,
      maxBuyIn: 3_000_000,
      buyInAccountId: larger.accountId,
    });
    expect(plain.projection?.warnings).toEqual(["ahv_women_born_1961_1969"]);

    const tried = await overview(userId, {
      buyIn: minor(9_000_000),
      lumpBps: 2_500,
    });
    expect(tried.scenario).toMatchObject({ buyIn: 3_000_000, lumpBps: 2_500 });
    expect(tried.projection?.warnings).toEqual([
      "buy_in_lump_sum",
      "home_withdrawal_first",
      "lump_sum_consent",
      "ahv_women_born_1961_1969",
    ]);
    expect(tried.projection!.lumpSum).toBeGreaterThan(0);
    expect(tried.input?.lumpSumBps).toBe(0);
    expect(tried.input?.funds.every((f) => f.buyIn === 0)).toBe(true);
  });

  it("shows nothing of another user", async () => {
    const userId = await newUser();
    await saveProfile(userId, profileInput());
    await fund(userId, "Fund A");
    const data = await overview(await newUser());
    expect(data.accounts).toEqual([]);
    expect(data.certificates).toEqual([]);
    expect(data.current).toEqual([]);
    expect(data.profile.birthMonth).toBeNull();
  });
});

describe("AHV", () => {
  it.each([
    [profileInput(), 200_000],
    [profileInput({ ahvSource: "none", ahvMonthly: null }), 0],
  ])("takes the typed amount or none: %o", async (profile, monthly) => {
    const userId = await newUser();
    await saveProfile(userId, profile);
    expect((await overview(userId)).ahv).toEqual({
      monthly,
      unconfirmed: false,
    });
  });

  it("estimates it from the income", async () => {
    const userId = await newUser();
    const income = minor(8_800_000);
    await saveProfile(
      userId,
      profileInput({
        ahvSource: "estimate",
        ahvMonthly: null,
        ahvIncome: income,
        ahvMissingYears: 2,
      }),
    );
    expect((await overview(userId)).ahv).toEqual({
      monthly: estimateAhvMonthly(income, 2, 2027),
      unconfirmed: ahvYear(2027).unconfirmed,
    });
  });
});

describe("spending", () => {
  async function history(userId: string) {
    const account = await seedAccount(userId);
    await spend(userId, account.id, "2026-11-02", -300_000);
    await spend(userId, account.id, "2026-12-05", -400_000);
    await spend(userId, account.id, "2027-01-10", -500_000);
    await spend(userId, account.id, "2027-02-10", -600_000);
    await spend(userId, account.id, "2027-03-01", -9_000_000);
    return account.id;
  }

  it("averages the full months of the last year", async () => {
    const userId = await newUser();
    await history(userId);
    await history(await newUser());
    expect((await overview(userId)).spending).toEqual({
      monthly: 450_000,
      own: false,
    });
  });

  it("leaves out a first month that began late", async () => {
    const userId = await newUser();
    const account = await seedAccount(userId);
    await spend(userId, account.id, "2026-11-20", -100_000);
    await spend(userId, account.id, "2026-12-05", -400_000);
    await spend(userId, account.id, "2027-01-10", -500_000);
    await spend(userId, account.id, "2027-02-10", -600_000);
    expect((await overview(userId)).spending?.monthly).toBe(500_000);
  });

  it("is unknown with less than three months", async () => {
    const userId = await newUser();
    const account = await seedAccount(userId);
    await spend(userId, account.id, "2027-01-01", -500_000);
    await spend(userId, account.id, "2027-02-10", -600_000);
    expect((await overview(userId)).spending).toBeNull();
  });

  it("is what the user typed, when they did", async () => {
    const userId = await newUser();
    await history(userId);
    await saveProfile(
      userId,
      profileInput({ monthlySpending: minor(380_000) }),
    );
    expect((await overview(userId)).spending).toEqual({
      monthly: 380_000,
      own: true,
    });
  });
});

describe("pillar 3a", () => {
  async function paid(userId: string, payments: [string, number][]) {
    const account = await seedPillar3aAccount(userId);
    const portfolio = await seedPortfolio(userId, account.id);
    for (const [date, amount] of payments) {
      await addManualContribution(
        userId,
        {
          portfolioId: portfolio.id,
          date,
          amount: minor(amount),
          kind: "ordinary",
          gapYears: [],
          note: null,
        },
        TODAY,
      );
    }
    await setValues(userId, account.id, "2027-02-01", [
      { portfolioId: portfolio.id, amount: minor(2_500_000) },
    ]);
  }

  it("takes the value and the average of the last three years", async () => {
    const userId = await newUser();
    await paid(userId, [
      ["2023-05-01", 100_000],
      ["2024-05-01", 300_000],
      ["2025-05-01", 600_000],
      ["2026-05-01", 600_000],
      ["2027-01-10", 700_000],
    ]);
    expect((await overview(userId)).pillar3a).toEqual({
      value: 2_500_000,
      yearly: 500_000,
    });
  });

  it("counts from the first year that had a payment", async () => {
    const userId = await newUser();
    await paid(userId, [["2026-05-01", 600_000]]);
    expect((await overview(userId)).pillar3a.yearly).toBe(600_000);
  });
});
