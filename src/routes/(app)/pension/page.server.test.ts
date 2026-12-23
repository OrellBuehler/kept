import { describe, expect, it } from "vitest";
import { listCertificates } from "$lib/server/pension";
import { createTestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import { createTestEvent, outcome } from "$lib/testing/event";
import { seedPensionAccount } from "$lib/testing/pension";
import { actions, load } from "./+page.server";

type User = Awaited<ReturnType<typeof createTestUser>>;
type LoadData = Exclude<Awaited<ReturnType<typeof load>>, void>;
type Form = Record<string, string | string[]>;

const run = (name: keyof typeof actions, user: User, form: Form) =>
  outcome(() => actions[name]!(createTestEvent({ user, form }) as never));
const loadAs = async (user: User, query = "") => {
  const event = createTestEvent({
    user,
    url: `http://localhost/pension${query}`,
  });
  const result = await outcome(() => load(event as never));
  expect(result.type).toBe("return");
  return (result as { value: LoadData }).value;
};

const certificate = (over: Form = {}): Form => ({
  accountName: "Pension Fund",
  asOf: "2026-01-01",
  savings: "100000.00",
  projected: "400000.00",
  interest: "1.25",
  yearlyPension: "20000",
  maxBuyIn: "30000",
  homeWithdrawal: "",
  earlyAge: ["63", ""],
  earlyCapital: ["350000", ""],
  earlyPension: ["17000", ""],
  ...over,
});

const profile = (over: Form = {}): Form => ({
  birthMonth: "1985-04",
  ahvSource: "amount",
  ahvMonthly: "2000",
  ahvIncome: "",
  ahvMissingYears: "",
  monthlySpending: "",
  ...over,
});

async function setup() {
  const user = await createTestUser();
  const saved = await run("saveCertificate", user, certificate());
  const { value } = saved as {
    value: { certificateId: string; accountId: string };
  };
  return { user, ...value };
}

describe("pension page", () => {
  useTestDB();

  it("loads an empty page with every key", async () => {
    const data = await loadAs(await createTestUser());
    expect(Object.keys(data).sort()).toEqual([
      "accounts",
      "ages",
      "ahv",
      "certificates",
      "current",
      "input",
      "missing",
      "pillar3a",
      "profile",
      "projection",
      "scenario",
      "spending",
      "today",
      "uncounted",
    ]);
    expect(data.missing).toEqual(["certificate", "birthMonth", "ahv"]);
  });

  it("saves a certificate with a new account, then edits it", async () => {
    const user = await createTestUser();
    const saved = await run("saveCertificate", user, certificate());
    expect(saved).toMatchObject({
      type: "return",
      value: {
        success: true,
        action: "saveCertificate",
        certificateId: expect.any(String),
        accountId: expect.any(String),
        balanceKept: false,
      },
    });
    const { certificateId, accountId } = (
      saved as { value: { certificateId: string; accountId: string } }
    ).value;

    const edited = await run(
      "saveCertificate",
      user,
      certificate({
        id: certificateId,
        accountId,
        accountName: "",
        savings: "101000",
      }),
    );
    // The balance the certificate recorded follows the correction.
    expect(edited).toMatchObject({ value: { balanceKept: false } });
    const data = await loadAs(user);
    expect(data.current).toEqual([certificateId]);
    expect(data.certificates).toMatchObject([
      {
        savings: 10_100_000,
        maxBuyIn: 3_000_000,
        early: [{ age: 63, capital: 35_000_000, yearlyPension: 1_700_000 }],
      },
    ]);
  });

  it("answers field errors and keeps what was typed", async () => {
    const { user, accountId } = await setup();
    expect(
      await run("saveCertificate", user, certificate({ accountId })),
    ).toMatchObject({
      type: "fail",
      status: 400,
      data: {
        action: "saveCertificate",
        errors: {
          asOf: ["This account already has a certificate of this date."],
        },
        values: { accountId, savings: "100000.00" },
      },
    });
    expect(
      await run("saveCertificate", user, certificate({ savings: "lots" })),
    ).toMatchObject({
      type: "fail",
      data: { errors: { savings: ["Enter a valid amount, e.g. 12.50."] } },
    });
    expect(
      await run(
        "saveCertificate",
        user,
        certificate({ accountId, asOf: "2026-02-01", projected: "1" }),
      ),
    ).toMatchObject({
      type: "fail",
      data: {
        errors: {
          projected: [
            "The projected savings are lower than today's savings with interest. Check the two numbers.",
          ],
        },
      },
    });
  });

  it("saves the profile and projects with the query's choice", async () => {
    const { user } = await setup();
    expect(await run("saveProfile", user, profile())).toEqual({
      type: "return",
      value: { success: true, action: "saveProfile" },
    });
    const data = await loadAs(user, "?age=63&lump=25&buyIn=5000");
    expect(data.scenario).toMatchObject({
      age: 63,
      lumpBps: 2_500,
      buyIn: 500_000,
    });
    expect(data.projection?.phases).toHaveLength(2);
    expect(data.missing).toEqual([]);

    const fallback = await loadAs(user, "?age=12&lump=x&buyIn=-1");
    expect(fallback.scenario).toMatchObject({
      age: 65,
      lumpBps: 0,
      buyIn: 0,
    });
  });

  it("refuses a profile without the amount its source needs", async () => {
    const user = await createTestUser();
    expect(
      await run("saveProfile", user, profile({ ahvMonthly: "" })),
    ).toMatchObject({
      type: "fail",
      data: {
        action: "saveProfile",
        errors: { ahvMonthly: ["Enter your monthly AHV pension."] },
        values: { ahvSource: "amount" },
      },
    });
  });

  it("answers 404 for another user's certificate and account", async () => {
    const { user, certificateId, accountId } = await setup();
    const other = await createTestUser();
    const own = await seedPensionAccount(other.id);
    for (const [name, form] of [
      ["deleteCertificate", { id: certificateId }],
      [
        "saveCertificate",
        certificate({ id: certificateId, accountId: own.id }),
      ],
      ["saveCertificate", certificate({ accountId, asOf: "2026-02-01" })],
    ] as const) {
      expect(await run(name, other, form)).toEqual({
        type: "error",
        status: 404,
      });
    }
    expect(await listCertificates(user.id, null)).toHaveLength(1);
    expect((await loadAs(other)).certificates).toEqual([]);
  });

  it("deletes a certificate", async () => {
    const { user, certificateId } = await setup();
    expect(await run("deleteCertificate", user, { id: certificateId })).toEqual(
      {
        type: "return",
        value: { success: true, action: "deleteCertificate" },
      },
    );
    expect((await loadAs(user)).certificates).toEqual([]);
    expect(await run("deleteCertificate", user, {})).toMatchObject({
      type: "fail",
      status: 400,
    });
  });
});
