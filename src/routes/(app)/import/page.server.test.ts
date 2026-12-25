import { useTestStore } from "$lib/testing/store";
import { describe, expect, it } from "vitest";
import { createTestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import { createTestEvent, outcome } from "$lib/testing/event";
import {
  EXAMPLE_IBAN,
  EXAMPLE_IBAN_OTHER,
  FOREIGN_IBANS,
} from "$lib/testing/fixtures/bill-identifiers";
import { fixture } from "$lib/testing/fixtures";
import { SIMPLE_CSV_PROFILE } from "$lib/testing/imports";
import { seedAccount, seedInstitution } from "$lib/testing/ledger";
import {
  confirmImport,
  getPendingMeta,
  saveCsvProfile,
} from "$lib/server/imports";
import { getDB, pendingImports } from "$lib/server/db";
import { archiveAccount } from "$lib/server/ledger/accounts";
import { uploadFixture } from "$lib/testing/imports";
import { actions, load } from "./+page.server";

useTestDB();
useTestStore();

type User = Awaited<ReturnType<typeof createTestUser>>;

const upload = (user: User, form: Record<string, string | File>) =>
  outcome(() => actions.upload(createTestEvent({ user, form }) as never));
const file = (name: string, bytes: Uint8Array) =>
  new File([new Uint8Array(bytes)], name);
const loadAs = (user: User, query = "") =>
  outcome(() =>
    load(
      createTestEvent({
        user,
        url: `http://localhost/import${query}`,
      }) as never,
    ),
  );

async function setup() {
  const user = await createTestUser();
  const institution = await seedInstitution(user.id, "Example Bank");
  const account = await seedAccount(user.id, {
    iban: EXAMPLE_IBAN,
    institutionId: institution.id,
  });
  return { user, account };
}

describe("/import load", () => {
  it("lists active accounts only, recent imports and the selected account", async () => {
    const { user, account } = await setup();
    const archived = await seedAccount(user.id, { name: "Old", iban: null });
    await archiveAccount(user.id, archived.id);
    await confirmImport(
      user.id,
      await uploadFixture(user.id, account.id, "camt053/overlap-a.xml"),
    );
    const r = await loadAs(user, `?account=${account.id}`);
    expect(r.type).toBe("return");
    const data = (r as { value: Record<string, unknown> }).value as {
      accounts: unknown[];
      recentImports: { accountId: string }[];
      selectedAccountId: string | null;
    };
    expect(data.accounts).toEqual([
      {
        id: account.id,
        name: account.name,
        currency: "CHF",
        institutionName: "Example Bank",
        institution: expect.objectContaining({ name: "Example Bank" }),
      },
    ]);
    expect(data.recentImports).toHaveLength(1);
    expect(data.selectedAccountId).toBe(account.id);
  });

  it("ignores a selected account that is archived, unknown or someone else's", async () => {
    const { user, account } = await setup();
    const other = await createTestUser();
    const theirs = await seedAccount(other.id, { iban: null });
    for (const id of [theirs.id, "nope"]) {
      const r = await loadAs(user, `?account=${id}`);
      expect(
        (r as { value: { selectedAccountId: unknown } }).value
          .selectedAccountId,
      ).toBeNull();
    }
    expect(account.id).toBeTruthy();
  });

  it("does not show another user's accounts or imports", async () => {
    const { user, account } = await setup();
    const other = await createTestUser();
    await confirmImport(
      user.id,
      await uploadFixture(user.id, account.id, "camt053/overlap-a.xml"),
    );
    const r = await loadAs(other);
    const data = (
      r as { value: { accounts: unknown[]; recentImports: unknown[] } }
    ).value;
    expect(data.accounts).toEqual([]);
    expect(data.recentImports).toEqual([]);
  });
});

describe("/import upload", () => {
  it("camt goes straight to the preview", async () => {
    const { user, account } = await setup();
    const r = await upload(user, {
      accountId: account.id,
      file: file("statement.xml", fixture("camt053/v04-basic.xml")),
    });
    expect(r).toMatchObject({ type: "redirect", status: 303 });
    expect((r as { location: string }).location).toMatch(
      /^\/import\/[A-Za-z0-9_-]{32}$/,
    );
  });

  it("csv without a saved profile goes to the mapping page, with one to the preview", async () => {
    const { user, account } = await setup();
    const csv = file("s.csv", fixture("csv/overlap-a.csv"));
    const first = await upload(user, { accountId: account.id, file: csv });
    expect((first as { location: string }).location).toMatch(
      /^\/import\/[A-Za-z0-9_-]{32}\/mapping$/,
    );
    await saveCsvProfile(user.id, account.id, "Mine", SIMPLE_CSV_PROFILE);
    const second = await upload(user, { accountId: account.id, file: csv });
    expect((second as { location: string }).location).toMatch(
      /^\/import\/[A-Za-z0-9_-]{32}$/,
    );
  });

  it("xlsx is detected by content even with a .csv name", async () => {
    const { user, account } = await setup();
    const r = await upload(user, {
      accountId: account.id,
      file: file("data.csv", fixture("xlsx/statement.xlsx")),
    });
    expect((r as { location: string }).location).toMatch(/\/mapping$/);
  });

  it("fails with 400 for missing fields, empty files, unsupported XML", async () => {
    const { user, account } = await setup();
    const missing = await upload(user, {});
    expect(missing).toMatchObject({
      type: "fail",
      status: 400,
      data: { errors: { file: expect.any(Array) } },
    });
    expect(missing).not.toHaveProperty("data.errors.accountId");
    expect(
      await upload(user, {
        accountId: account.id,
        file: file("e.csv", new Uint8Array()),
      }),
    ).toMatchObject({
      type: "fail",
      status: 400,
      data: { errors: { file: expect.any(Array) } },
    });
    const pain = new TextEncoder().encode(
      '<?xml version="1.0"?><Document xmlns="urn:iso:std:iso:20022:tech:xsd:pain.001.001.03"/>',
    );
    const r = await upload(user, {
      accountId: account.id,
      file: file("p.xml", pain),
    });
    expect(r).toMatchObject({
      type: "fail",
      status: 400,
      data: {
        errors: { file: [expect.stringMatching(/camt\.053/)] },
        values: { accountId: account.id },
      },
    });
  });

  it("rejects files over 20 MB", async () => {
    const { user, account } = await setup();
    const big = file("big.csv", new Uint8Array(20 * 1024 * 1024 + 1).fill(97));
    expect(
      await upload(user, { accountId: account.id, file: big }),
    ).toMatchObject({
      type: "fail",
      status: 400,
      data: { errors: { file: [expect.stringMatching(/20 MB/)] } },
    });
  });

  it("rejects archived accounts", async () => {
    const { user } = await setup();
    const old = await seedAccount(user.id, { name: "Old", iban: null });
    await archiveAccount(user.id, old.id);
    expect(
      await upload(user, {
        accountId: old.id,
        file: file("a.csv", new TextEncoder().encode("a\n1\n")),
      }),
    ).toMatchObject({
      type: "fail",
      status: 400,
      data: { errors: { accountId: expect.any(Array) } },
    });
  });

  it("another user cannot upload into my account", async () => {
    const { account } = await setup();
    const intruder = await createTestUser();
    const r = await upload(intruder, {
      accountId: account.id,
      file: file("a.xml", fixture("camt053/v04-basic.xml")),
    });
    expect(r).toEqual({ type: "error", status: 404 });
  });
});

describe("/import upload without an account", () => {
  const send = (user: User, path: string) =>
    upload(user, {
      file: file(path.split("/").pop()!, fixture(path)),
    });
  const pendingAccount = async (user: User, r: unknown) => {
    const { location } = r as { location: string };
    return (await getPendingMeta(user.id, location.split("/")[2]!)).accountId;
  };
  const needsAccount = async (r: unknown, message: RegExp) => {
    expect(r).toMatchObject({
      type: "fail",
      status: 400,
      data: {
        action: "upload",
        errors: { accountId: [expect.stringMatching(message)] },
        values: { accountId: "" },
        needsAccount: true,
      },
    });
    expect(await getDB().select().from(pendingImports)).toHaveLength(0);
  };

  async function twoAccounts() {
    const user = await createTestUser();
    const first = await seedAccount(user.id, { name: "A", iban: null });
    const second = await seedAccount(user.id, {
      name: "B",
      iban: EXAMPLE_IBAN_OTHER,
    });
    return { user, first, second };
  }

  it.each([
    ["camt053/v04-basic.xml", EXAMPLE_IBAN],
    ["camt054/v04-basic.xml", EXAMPLE_IBAN],
    ["mt940/basic.sta", FOREIGN_IBANS[0]!],
  ])("finds the account of %s by its IBAN", async (path, iban) => {
    const { user } = await twoAccounts();
    const account = await seedAccount(user.id, { name: "C", iban });
    const r = await send(user, path);
    expect(r).toMatchObject({ type: "redirect", status: 303 });
    expect(await pendingAccount(user, r)).toBe(account.id);
  });

  it("does not match the IBAN of an archived account", async () => {
    const { user } = await twoAccounts();
    const old = await seedAccount(user.id, { name: "C", iban: EXAMPLE_IBAN });
    await archiveAccount(user.id, old.id);
    await needsAccount(
      await send(user, "camt053/v04-basic.xml"),
      /^Choose the account this file belongs to\.$/,
    );
  });

  it("does not match or reveal another user's account", async () => {
    const { user } = await twoAccounts();
    const other = await createTestUser();
    const theirs = await seedAccount(other.id, { iban: EXAMPLE_IBAN });
    const r = await send(user, "camt053/v04-basic.xml");
    await needsAccount(r, /^Choose the account/);
    expect(JSON.stringify(r)).not.toContain(theirs.id);
    expect(JSON.stringify(r)).not.toContain(EXAMPLE_IBAN);
  });

  it("uses the only active account when nothing matches", async () => {
    const user = await createTestUser();
    const account = await seedAccount(user.id, { iban: null });
    const old = await seedAccount(user.id, { name: "Old", iban: null });
    await archiveAccount(user.id, old.id);
    for (const path of ["camt053/v04-basic.xml", "csv/overlap-a.csv"]) {
      const r = await send(user, path);
      expect(await pendingAccount(user, r)).toBe(account.id);
    }
  });

  it("asks when there is no account at all", async () => {
    const user = await createTestUser();
    await needsAccount(
      await send(user, "camt053/v04-basic.xml"),
      /^Choose the account/,
    );
  });

  it("asks which one when the file names several accounts", async () => {
    const user = await createTestUser();
    await seedAccount(user.id, { name: "A", iban: EXAMPLE_IBAN });
    await seedAccount(user.id, { name: "B", iban: FOREIGN_IBANS[0]! });
    await needsAccount(
      await send(user, "camt053/multi-account.xml"),
      /^This file has statements for several accounts\. Choose the one to import\.$/,
    );
  });

  it.each(["csv/overlap-a.csv", "xlsx/statement.xlsx"])(
    "uses the one saved mapping that fits %s",
    async (path) => {
      const { user, second } = await twoAccounts();
      await saveCsvProfile(user.id, second.id, "Mine", SIMPLE_CSV_PROFILE);
      const r = await send(user, path);
      expect((r as { location: string }).location).toMatch(
        /^\/import\/[A-Za-z0-9_-]{32}$/,
      );
      expect(await pendingAccount(user, r)).toBe(second.id);
    },
  );

  it("asks when two mappings fit, or none", async () => {
    const { user, first, second } = await twoAccounts();
    await saveCsvProfile(user.id, first.id, "One", {
      ...SIMPLE_CSV_PROFILE,
      columns: { ...SIMPLE_CSV_PROFILE.columns, description: "Nope" },
    });
    await needsAccount(
      await send(user, "csv/overlap-a.csv"),
      /^Choose the account/,
    );
    await saveCsvProfile(user.id, first.id, "One", SIMPLE_CSV_PROFILE);
    await saveCsvProfile(user.id, second.id, "Two", SIMPLE_CSV_PROFILE);
    await needsAccount(
      await send(user, "csv/overlap-a.csv"),
      /^Choose the account/,
    );
  });

  it("never counts a mapping by column position as fitting", async () => {
    const { user, first } = await twoAccounts();
    await saveCsvProfile(user.id, first.id, "One", {
      ...SIMPLE_CSV_PROFILE,
      columns: { bookingDate: 0, amount: 3, currency: 4 },
    });
    await needsAccount(
      await send(user, "csv/overlap-a.csv"),
      /^Choose the account/,
    );
  });

  it("does not use another user's mapping", async () => {
    const { user } = await twoAccounts();
    const other = await createTestUser();
    const theirs = await seedAccount(other.id, { iban: null });
    await saveCsvProfile(other.id, theirs.id, "Mine", SIMPLE_CSV_PROFILE);
    await needsAccount(
      await send(user, "csv/overlap-a.csv"),
      /^Choose the account/,
    );
  });

  it.each([
    [
      "broken camt",
      '<?xml version="1.0"?><Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.04"><BkToCstmrStmt>',
    ],
    ["other XML", "<nothing"],
    ["unterminated csv quote", 'Date,Amount\n"2024-01-01,1\n'],
    ["broken xlsx", "PK\u0003\u0004broken"],
  ])("reports %s on the file", async (_, content) => {
    const { user } = await twoAccounts();
    const r = await upload(user, {
      file: file("f.xml", new TextEncoder().encode(content)),
    });
    expect(r).toMatchObject({
      type: "fail",
      status: 400,
      data: { errors: { file: [expect.any(String)] } },
    });
    expect(r).not.toHaveProperty("data.needsAccount");
    expect(await getDB().select().from(pendingImports)).toHaveLength(0);
  });

  it("checks the size first", async () => {
    const { user } = await twoAccounts();
    const big = file("big.csv", new Uint8Array(20 * 1024 * 1024 + 1).fill(97));
    expect(await upload(user, { file: big })).toMatchObject({
      type: "fail",
      data: { errors: { file: [expect.stringMatching(/20 MB/)] } },
    });
  });
});
