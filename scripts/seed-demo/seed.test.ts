import { describe, expect, it } from "vitest";
import type { z } from "zod";
import { parseAmount } from "../../src/lib/money";
import { ApiError, type ActionResult, type Fields } from "./client";
import {
  ACCOUNTS,
  CLOSED_PORTFOLIO,
  DEDUCTION_MAPPINGS,
  INSTITUTIONS,
  PENSION,
  TAX_YEARS,
} from "./dataset";
import { buildPrices, buildTrades } from "./investing";
import { buildLedger } from "./ledger";
import {
  matchBills,
  seedAccounts,
  seedArchive,
  seedBills,
  seedDeductions,
  seedForecast,
  seedInstitutions,
  seedInvesting,
  seedPension,
  seedPillar3a,
  seedRecurring,
  seedSnapshot,
  seedStatements,
  seedTaxes,
  Interrupted,
  seed,
  type Api,
  type Context,
} from "./seed";

interface Call {
  path: string;
  action: string;
  fields: Fields;
}

class Fake implements Api {
  pages = new Map<string, unknown>();
  calls: Call[] = [];
  results = new Map<string, (fields: Fields) => ActionResult>();
  lines: string[] = [];

  async page<S extends z.ZodType>(
    path: string,
    schema: S,
    query: Record<string, string> = {},
  ): Promise<z.output<S>> {
    const qs = new URLSearchParams(query).toString();
    const key = qs ? `${path}?${qs}` : path;
    if (!this.pages.has(key)) throw new ApiError(`no page ${key}`, 404);
    return schema.parse(this.pages.get(key));
  }

  async action(
    path: string,
    action: string,
    fields: Fields = {},
  ): Promise<ActionResult> {
    this.calls.push({ path, action, fields });
    const answer = this.results.get(`${path}#${action}`);
    return answer ? answer(fields) : { data: {}, redirect: null };
  }

  of(action: string) {
    return this.calls.filter((c) => c.action === action);
  }

  context(today = "2026-11-24"): Context {
    return { api: this, today, log: (line) => this.lines.push(line) };
  }
}

describe("institutions and accounts", () => {
  it("creates only the institutions that are missing", async () => {
    const fake = new Fake();
    fake.pages.set("accounts", {
      institutions: [{ id: "i-bank", name: "Example Bank" }],
      accounts: [],
    });
    let n = 0;
    fake.results.set("accounts#createInstitution", () => ({
      data: { id: `i-${++n}` },
      redirect: null,
    }));
    const ids = await seedInstitutions(fake.context());
    expect(fake.of("createInstitution").map((c) => c.fields.name)).toEqual(
      INSTITUTIONS.filter((i) => i.name !== "Example Bank").map((i) => i.name),
    );
    expect(fake.of("createInstitution")[0]!.fields).toMatchObject({
      websiteUrl: expect.stringMatching(/^https:\/\/example\.org\//),
      color: expect.stringMatching(/^#[0-9a-f]{6}$/),
    });
    expect(ids.get("Example Bank")).toBe("i-bank");
    expect(ids.size).toBe(INSTITUTIONS.length);
    expect(fake.lines).toEqual(["institutions: 1 present, 2 created"]);
  });

  it("creates nothing when everything is there", async () => {
    const fake = new Fake();
    fake.pages.set("accounts", {
      institutions: INSTITUTIONS.map((i) => ({ id: i.name, name: i.name })),
      accounts: ACCOUNTS.map((a) => ({
        id: a.key,
        name: a.name,
        iban: a.iban,
        lastImportAt: null,
        archived: false,
      })),
    });
    const institutions = await seedInstitutions(fake.context());
    const accounts = await seedAccounts(fake.context(), institutions);
    expect(fake.calls).toEqual([]);
    expect([...accounts.keys()]).toEqual(ACCOUNTS.map((a) => a.key));
  });

  it("opens each missing account with the settings its type needs", async () => {
    const fake = new Fake();
    fake.pages.set("accounts", {
      institutions: [],
      accounts: [
        {
          id: "a-checking",
          name: "Everyday account",
          iban: null,
          lastImportAt: null,
          archived: false,
        },
      ],
    });
    fake.results.set("accounts#createAccount", (f) => ({
      data: { id: `a-${f.name}` },
      redirect: null,
    }));
    const institutions = new Map(
      INSTITUTIONS.map((i) => [i.name, `i-${i.name}`]),
    );
    const ids = await seedAccounts(fake.context(), institutions);
    const byName = new Map(
      fake.of("createAccount").map((c) => [c.fields.name, c.fields]),
    );
    expect(byName.has("Everyday account")).toBe(false);
    expect(ids.get("checking")).toBe("a-checking");
    expect(byName.get("Investment account")).toMatchObject({
      type: "investment",
      fillFromTransfers: "on",
      tradesMoveCash: "on",
    });
    expect(byName.get("Pillar 3a")).toMatchObject({
      type: "pillar_3a",
      iban: "",
      depositIbanField: "1",
      contractNumber: expect.any(String),
    });
    expect(byName.get("Rainy-day savings")).toMatchObject({
      noticeMonths: "3",
      freeWithdrawalPeriod: "year",
    });
    expect(byName.get("Joint household account")).toMatchObject({
      share: "50",
      sharedWith: "Example Partner",
    });
    expect(byName.get("Everyday account")).toBeUndefined();
    expect(byName.get("Prepaid card")).not.toHaveProperty("share");
    expect(byName.get("Prepaid card")).toMatchObject({
      openingBalance: "300.00",
    });
    for (const fields of byName.values()) {
      expect(fields.currency).toBe("CHF");
      expect(fields.openingDate).toBe("2026-01-01");
    }
  });
});

const billList = (
  items: {
    id: string;
    creditorName: string;
    invoiceNumber: string;
    documentId: string | null;
  }[],
  pageCount = 1,
) => ({
  list: { items, pageCount },
  suggestions: [],
});

describe("bills", () => {
  it("creates the missing ones and attaches a document where there is none", async () => {
    const { bills } = buildLedger("2026-11-24");
    const known = bills.slice(0, 3);
    const fake = new Fake();
    fake.pages.set(
      "bills?status=all",
      billList(
        known.map((b, i) => ({
          id: `b${i}`,
          creditorName: b.creditor,
          invoiceNumber: b.invoiceNumber,
          documentId: b.document ? null : "d",
        })),
        2,
      ),
    );
    fake.pages.set(
      "bills?status=all&page=2",
      billList(
        bills.slice(3, 5).map((b, i) => ({
          id: `c${i}`,
          creditorName: b.creditor,
          invoiceNumber: b.invoiceNumber,
          documentId: "d",
        })),
      ),
    );
    let n = 0;
    fake.results.set("bills/new#create", () => ({
      data: {},
      redirect: `/bills/new-${++n}`,
    }));
    await seedBills(fake.context(), bills, "a-checking");
    expect(fake.of("create")).toHaveLength(bills.length - 5);
    const first = fake.of("create")[0]!.fields;
    expect(first).toMatchObject({
      kind: "invoice",
      currency: "CHF",
      referenceType: "SCOR",
      expectedAccountId: "a-checking",
    });
    expect(first.amount).toMatch(/^\d+\.\d{2}$/);
    const attached = fake.of("attachDocument");
    expect(attached.length).toBeGreaterThan(0);
    for (const call of attached) {
      expect(call.fields.file).toMatchObject({
        $file: {
          type: "application/pdf",
          base64: expect.stringMatching(/^JVBER/),
        },
      });
    }
    expect(attached.filter((c) => c.path.startsWith("bills/b")).length).toBe(
      known.filter((b) => b.document).length,
    );
    expect(fake.lines[0]).toBe(`bills: 5 present, ${bills.length - 5} created`);
  });

  it("creates a credit note as one, and everything else as an invoice", async () => {
    const { bills } = buildLedger("2026-11-24");
    const fake = new Fake();
    fake.pages.set("bills?status=all", billList([]));
    fake.results.set("bills/new#create", () => ({
      data: {},
      redirect: "/bills/new-1",
    }));
    await seedBills(fake.context(), bills, "a-checking");
    const kinds = new Map(
      fake.of("create").map((c) => [c.fields.invoiceNumber, c.fields.kind]),
    );
    expect(kinds.get("CN-2026-11")).toBe("credit_note");
    expect(kinds.get("GAR-2026-11")).toBe("invoice");
    expect([...kinds.values()].filter((k) => k === "credit_note")).toHaveLength(
      1,
    );
  });

  it("does nothing a second time", async () => {
    const { bills } = buildLedger("2026-11-24");
    const fake = new Fake();
    fake.pages.set(
      "bills?status=all",
      billList(
        bills.map((b, i) => ({
          id: `b${i}`,
          creditorName: b.creditor,
          invoiceNumber: b.invoiceNumber,
          documentId: "d",
        })),
      ),
    );
    await seedBills(fake.context(), bills, "a-checking");
    expect(fake.calls).toEqual([]);
  });

  it("does not take another creditor's invoice with the same number for its own", async () => {
    const { bills } = buildLedger("2026-11-24");
    const fake = new Fake();
    fake.pages.set(
      "bills?status=all",
      billList(
        bills.map((b, i) => ({
          id: `b${i}`,
          creditorName: i === 0 ? "Somebody else" : b.creditor,
          invoiceNumber: b.invoiceNumber,
          documentId: "d",
        })),
      ),
    );
    fake.results.set("bills/new#create", () => ({
      data: {},
      redirect: "/bills/new-1",
    }));
    await seedBills(fake.context(), bills, "a-checking");
    expect(fake.of("create").map((c) => c.fields.invoiceNumber)).toEqual([
      bills[0]!.invoiceNumber,
    ]);
  });

  it("confirms a part payment of its own bills, and nothing else", async () => {
    const fake = new Fake();
    const suggestion = (id: string, invoice: string, ambiguous: boolean) => ({
      bill: { invoiceNumber: invoice },
      billId: `bill-${id}`,
      transactionId: `tx-${id}`,
      amount: 60_000,
      ambiguous,
    });
    let asked = 0;
    fake.pages.set("bills", {
      get suggestions() {
        return asked++ === 0
          ? [
              suggestion("1", "GAR-2026-11", false),
              suggestion("2", "GAR-2026-11", true),
              suggestion("3", "SOMEONE-ELSES-1", false),
            ]
          : [suggestion("2", "GAR-2026-11", true), suggestion("3", "X", false)];
      },
    });
    fake.results.set("bills#matchNow", () => ({
      data: { matched: 2 },
      redirect: null,
    }));
    await matchBills(fake.context(), buildLedger("2026-11-24").bills);
    expect(fake.of("confirmSuggestion")).toEqual([
      {
        path: "bills",
        action: "confirmSuggestion",
        fields: { billId: "bill-1", transactionId: "tx-1", amount: "600.00" },
      },
    ]);
    expect(fake.lines).toEqual([
      "bill matching: 2 matched, 1 part payments confirmed, 2 waiting",
    ]);
  });

  it("leaves the part payment of a bill marked for it as a suggestion", async () => {
    const fake = new Fake();
    const suggestion = (id: string, invoice: string) => ({
      bill: { invoiceNumber: invoice },
      billId: `bill-${id}`,
      transactionId: `tx-${id}`,
      amount: 12_000,
      ambiguous: false,
    });
    fake.pages.set("bills", {
      suggestions: [
        suggestion("1", "GAR-2026-11"),
        suggestion("2", "PHY-2026-11"),
      ],
    });
    fake.results.set("bills#matchNow", () => ({
      data: { matched: 0 },
      redirect: null,
    }));
    await matchBills(fake.context(), buildLedger("2026-11-24").bills);
    expect(fake.of("confirmSuggestion").map((c) => c.fields.billId)).toEqual([
      "bill-1",
    ]);
  });
});

describe("statements", () => {
  const accounts = new Map([
    ["checking", "a1"],
    ["savings", "a2"],
    ["wallet", "a3"],
    ["joint", "a4"],
    ["closed", "a5"],
  ] as const) as never;
  const pending = "p".repeat(32);

  const accountsOf = (archived: string[] = []) => ({
    institutions: [],
    accounts: ["a1", "a2", "a3", "a4", "a5"].map((id) => ({
      id,
      name: id,
      iban: null,
      lastImportAt: null,
      archived: archived.includes(id),
    })),
  });

  function importer(
    counts: { new: number; duplicate: number },
    errors: string[] = [],
  ) {
    const fake = new Fake();
    fake.pages.set("accounts", accountsOf());
    fake.results.set("import#upload", () => ({
      data: {},
      redirect: `/import/${pending}`,
    }));
    fake.pages.set(`import/${pending}`, {
      counts,
      errors,
      warnings: [],
      balanceWarnings: [],
    });
    return fake;
  }

  it("cancels files that hold nothing new", async () => {
    const fake = importer({ new: 0, duplicate: 50 });
    await seedStatements(fake.context(), accounts, buildLedger("2026-11-24"));
    expect(fake.of("upload")).toHaveLength(18);
    expect(fake.of("cancel")).toHaveLength(18);
    expect(fake.of("confirm")).toEqual([]);
    expect(fake.lines[0]).toBe(
      "statements checking: 4 files, 0 imported, 0 new transactions",
    );
  });

  it("confirms files with new bookings and uploads XML for the chosen account", async () => {
    const fake = importer({ new: 5, duplicate: 0 });
    await seedStatements(fake.context(), accounts, buildLedger("2026-11-24"));
    expect(fake.of("confirm")).toHaveLength(18);
    expect(fake.of("cancel")).toEqual([]);
    const first = fake.of("upload")[0]!.fields;
    expect(first.accountId).toBe("a1");
    const file = (first.file as { $file: { name: string; base64: string } })
      .$file;
    expect(file.name).toBe("checking-2026-q1.xml");
    expect(Buffer.from(file.base64, "base64").toString()).toContain("camt.053");
  });

  it("uploads to the shared account and skips the archived one", async () => {
    const fake = importer({ new: 5, duplicate: 0 });
    fake.pages.set("accounts", accountsOf(["a5"]));
    await seedStatements(fake.context(), accounts, buildLedger("2026-11-24"));
    const targets = new Set(fake.of("upload").map((c) => c.fields.accountId));
    expect(targets).toEqual(new Set(["a1", "a2", "a3", "a4"]));
    expect(fake.of("upload")).toHaveLength(16);
    expect(fake.lines).toContain(
      "statements closed: account is archived, skipped",
    );
  });

  it("withdraws the upload when confirming it fails", async () => {
    const fake = importer({ new: 5, duplicate: 0 });
    fake.results.set(`import/${pending}#confirm`, () => {
      throw new ApiError("POST confirm failed (409)", 409);
    });
    await expect(
      seedStatements(fake.context(), accounts, buildLedger("2026-11-24")),
    ).rejects.toThrow(/409/);
    expect(fake.of("cancel")).toHaveLength(1);
  });

  it("stops on a preview with errors, after withdrawing the upload", async () => {
    const fake = importer({ new: 0, duplicate: 0 }, [
      "The statement is for a different IBAN.",
    ]);
    await expect(
      seedStatements(fake.context(), accounts, buildLedger("2026-11-24")),
    ).rejects.toThrow(/different IBAN/);
    expect(fake.of("cancel")).toHaveLength(1);
    expect(fake.of("confirm")).toEqual([]);
  });
});

describe("forecast", () => {
  const page = (
    planned: { id: string; label: string; date: string }[],
    settings: unknown[] = [],
    lowest = 2_500_000,
  ) => ({
    planned,
    settings,
    forecast: {
      accounts: [
        { accountId: "a1", hasBalance: true, lowest: { balance: lowest } },
      ],
    },
  });

  it("plans the months ahead once and keeps what is already ahead", async () => {
    const fake = new Fake();
    fake.pages.set(
      "forecast",
      page(
        [{ id: "p1", label: "Holiday deposit", date: "2026-12-03" }],
        [{ accountId: "a1", threshold: 2_700_000, defaultPayment: true }],
      ),
    );
    await seedForecast(fake.context(), "a1", "a3");
    expect(fake.of("createPlanned").map((c) => c.fields.label)).toEqual([
      "Car insurance renewal",
      "Expected tax refund",
      "Annual travel pass renewal",
    ]);
    expect(fake.of("deletePlanned")).toEqual([]);
    expect(fake.of("saveSettings")).toEqual([]);
    expect(fake.lines).toEqual([
      "planned items: 1 present, 3 created",
      "forecast settings: present",
    ]);
  });

  it("puts the prepaid card's payment on the card and the others on the everyday account", async () => {
    const fake = new Fake();
    fake.pages.set("forecast", page([]));
    await seedForecast(fake.context(), "a1", "a3");
    expect(
      fake
        .of("createPlanned")
        .map((c) => [c.fields.label, c.fields.accountId, c.fields.date]),
    ).toEqual([
      ["Holiday deposit", "a1", "2026-12-03"],
      ["Car insurance renewal", "a1", "2026-12-15"],
      ["Expected tax refund", "a1", "2027-01-20"],
      ["Annual travel pass renewal", "a3", "2026-12-04"],
    ]);
  });

  it("replaces its own planned items once their day has passed, and nothing else", async () => {
    const fake = new Fake();
    fake.pages.set(
      "forecast",
      page([
        { id: "old", label: "Holiday deposit", date: "2026-12-03" },
        { id: "mine", label: "Something I added", date: "2026-11-01" },
        { id: "ahead", label: "Expected tax refund", date: "2027-01-20" },
        { id: "card", label: "Annual travel pass renewal", date: "2026-12-04" },
      ]),
    );
    await seedForecast(fake.context("2026-12-24"), "a1", "a3");
    expect(fake.of("deletePlanned").map((c) => c.fields.id)).toEqual([
      "old",
      "card",
    ]);
    expect(
      fake.of("createPlanned").map((c) => [c.fields.label, c.fields.date]),
    ).toEqual([
      ["Holiday deposit", "2027-01-03"],
      ["Car insurance renewal", "2027-01-15"],
      ["Annual travel pass renewal", "2027-01-03"],
    ]);
    expect(fake.of("saveSettings")).toHaveLength(1);
  });

  it("sets the threshold above the projected low point, rounded up to a thousand", async () => {
    const fake = new Fake();
    fake.pages.set("forecast", page([], [], 2_234_567));
    await seedForecast(fake.context(), "a1", "a3");
    expect(fake.of("saveSettings")).toEqual([
      {
        path: "forecast",
        action: "saveSettings",
        fields: {
          accountId: "a1",
          threshold: "25000.00",
          defaultPayment: "on",
        },
      },
    ]);
  });

  it("raises a threshold the projection no longer falls below, and keeps one it does", async () => {
    const fake = new Fake();
    fake.pages.set(
      "forecast",
      page(
        [],
        [{ accountId: "a1", threshold: 100_000, defaultPayment: true }],
        2_000_000,
      ),
    );
    await seedForecast(fake.context(), "a1", "a3");
    expect(fake.of("saveSettings")).toHaveLength(1);
    expect(fake.of("saveSettings")[0]!.fields.threshold).toBe("22000.00");
  });

  it("saves again when the default payment account is not set", async () => {
    const fake = new Fake();
    fake.pages.set(
      "forecast",
      page(
        [],
        [{ accountId: "a1", threshold: 2_700_000, defaultPayment: false }],
      ),
    );
    await seedForecast(fake.context(), "a1", "a3");
    expect(fake.of("saveSettings")).toHaveLength(1);
  });
});

describe("recurring payments", () => {
  it("confirms what it detected, dismisses transfers, and leaves decisions alone", async () => {
    const fake = new Fake();
    fake.pages.set("recurring", {
      series: [
        { id: "s1", name: "Example Property Management", status: "suggested" },
        { id: "s2", name: "Everyday account", status: "suggested" },
        { id: "s3", name: "Example Pay", status: "suggested" },
        { id: "s4", name: "Example Fitness", status: "dismissed" },
        { id: "s5", name: "Example Rail", status: "confirmed" },
      ],
    });
    await seedRecurring(fake.context());
    expect(fake.calls.map((c) => [c.action, c.fields.id])).toEqual([
      ["confirm", "s1"],
      ["dismiss", "s2"],
      ["dismiss", "s3"],
    ]);
  });

  it("leaves the partner's contribution as a suggestion to review", async () => {
    const fake = new Fake();
    fake.pages.set("recurring", {
      series: [
        { id: "s1", name: "Example Property Management", status: "suggested" },
        { id: "s2", name: "Example Partner", status: "suggested" },
      ],
    });
    await seedRecurring(fake.context());
    expect(fake.calls.map((c) => [c.action, c.fields.id])).toEqual([
      ["confirm", "s1"],
    ]);
    expect(fake.lines).toEqual([
      "recurring: 2 detected, 1 newly confirmed, 0 transfers dismissed, 1 left to review",
    ]);
  });

  it("does nothing on a second run", async () => {
    const fake = new Fake();
    fake.pages.set("recurring", {
      series: [
        { id: "s1", name: "Example Property Management", status: "confirmed" },
        { id: "s2", name: "Example Partner", status: "suggested" },
        { id: "s3", name: "Example Pay", status: "dismissed" },
      ],
    });
    await seedRecurring(fake.context());
    expect(fake.calls).toEqual([]);
  });
});

describe("archived accounts", () => {
  const accountsOf = (archivedKeys: string[]) => ({
    institutions: [],
    accounts: ACCOUNTS.map((a) => ({
      id: a.key,
      name: a.name,
      iban: a.iban,
      lastImportAt: null,
      archived: archivedKeys.includes(a.key),
    })),
  });
  const ids = new Map(ACCOUNTS.map((a) => [a.key, a.key]));

  it("archives the closed account after its statements are in, and only that one", async () => {
    const fake = new Fake();
    fake.pages.set("accounts", accountsOf([]));
    await seedArchive(fake.context(), ids);
    expect(fake.calls).toEqual([
      { path: "accounts/closed", action: "archive", fields: {} },
    ]);
  });

  it("does nothing once it is archived", async () => {
    const fake = new Fake();
    fake.pages.set("accounts", accountsOf(["closed"]));
    await seedArchive(fake.context(), ids);
    expect(fake.calls).toEqual([]);
    expect(fake.lines).toEqual(["archived accounts: 0 archived now"]);
  });
});

describe("balance snapshot", () => {
  const ledger = buildLedger("2026-11-24");

  it("records the savings balance at the end of last month, as the ledger holds it", async () => {
    const fake = new Fake();
    fake.pages.set("accounts/a2", {
      snapshots: [{ source: "import", date: "2026-09-30" }],
    });
    await seedSnapshot(fake.context(), "a2", ledger);
    const [call] = fake.of("addSnapshot");
    expect(call!.path).toBe("accounts/a2");
    expect(call!.fields.date).toBe("2026-10-31");
    const expected =
      2_150_000 +
      ledger.savings
        .filter((e) => e.date <= "2026-10-31")
        .reduce((t, e) => t + e.amount, 0);
    expect(parseAmount(String(call!.fields.amount))).toBe(expected);
    expect(String(call!.fields.note).length).toBeGreaterThan(0);
  });

  it("adds nothing when a manual balance exists, whatever its date", async () => {
    const fake = new Fake();
    fake.pages.set("accounts/a2", {
      snapshots: [{ source: "manual", date: "2026-05-31" }],
    });
    await seedSnapshot(fake.context(), "a2", ledger);
    expect(fake.calls).toEqual([]);
  });

  it("waits for a full month of history", async () => {
    const fake = new Fake();
    fake.pages.set("accounts/a2", { snapshots: [] });
    await seedSnapshot(
      fake.context("2026-01-20"),
      "a2",
      buildLedger("2026-01-20"),
    );
    expect(fake.calls).toEqual([]);
  });
});

describe("deduction mappings", () => {
  const categories = new Map([
    ["Health", "c-health"],
    ["Transport", "c-transport"],
  ]);

  it("maps the categories that are not mapped yet, on the latest tax year's page", async () => {
    const fake = new Fake();
    fake.pages.set("taxes/2026", {
      deductionMappings: [
        { categoryId: "c-health", own: null },
        { categoryId: "c-transport", own: "other" },
      ],
    });
    await seedDeductions(fake.context(), categories);
    expect(fake.calls).toEqual([
      {
        path: "taxes/2026",
        action: "setDeduction",
        fields: { categoryId: "c-health", deductionType: "medical" },
      },
      {
        path: "taxes/2026",
        action: "setDeduction",
        fields: { categoryId: "c-transport", deductionType: "commuting" },
      },
    ]);
  });

  it("does nothing when they are mapped", async () => {
    const fake = new Fake();
    fake.pages.set("taxes/2026", {
      deductionMappings: DEDUCTION_MAPPINGS.map((m) => ({
        categoryId: categories.get(m.category)!,
        own: m.type,
      })),
    });
    await seedDeductions(fake.context(), categories);
    expect(fake.calls).toEqual([]);
    expect(fake.lines).toEqual(["deduction mappings: 2 present, 0 created"]);
  });
});

describe("investments", () => {
  const SECURITY_NAMES = [
    "Example World Equity ETF",
    "Example Swiss Bond Fund",
    "Example Holding AG",
  ];

  function broker(existingTrades: unknown[]) {
    const fake = new Fake();
    const known = (prices: unknown[]) => ({
      securities: SECURITY_NAMES.map((name) => ({ id: `s-${name}`, name })),
      priceHistory: { prices },
    });
    fake.pages.set("investments", known([]));
    for (const name of SECURITY_NAMES) {
      fake.pages.set(
        `investments?${new URLSearchParams({ prices: `s-${name}`, all: "1" })}`,
        known(buildPrices("2026-11-24").map((p) => ({ date: p.date }))),
      );
    }
    fake.pages.set("accounts/b1", { trades: existingTrades });
    return fake;
  }

  it("adds the sale next to the purchases, with the proceeds net of fees", async () => {
    const fake = broker([]);
    await seedInvesting(fake.context(), "b1");
    const sells = fake.of("addTrade").filter((c) => c.fields.side === "sell");
    expect(sells).toHaveLength(1);
    expect(sells[0]!.fields).toMatchObject({
      securityId: "s-Example Holding AG",
      date: "2026-10-20",
      quantity: "3.0000",
      fees: "4.90",
    });
    expect(
      fake.of("addTrade").filter((c) => c.fields.side === "buy").length,
    ).toBe(buildTrades("2026-11-24").length - 1);
  });

  it("does not add a trade it finds again, a buy and a sale of the same day apart", async () => {
    const trades = buildTrades("2026-11-24");
    const fake = broker(
      trades.map((t) => ({
        securityId: `s-${t.security}`,
        date: t.date,
        side: t.side,
      })),
    );
    await seedInvesting(fake.context(), "b1");
    expect(fake.of("addTrade")).toEqual([]);
  });

  it("adds a sale although a purchase of that security exists on its day", async () => {
    const sale = buildTrades("2026-11-24").find((t) => t.side === "sell")!;
    const fake = broker([
      { securityId: `s-${sale.security}`, date: sale.date, side: "buy" },
    ]);
    await seedInvesting(fake.context(), "b1");
    expect(
      fake.of("addTrade").filter((c) => c.fields.side === "sell"),
    ).toHaveLength(1);
  });
});

describe("pillar 3a portfolios", () => {
  const main = { id: "pf1", name: "Growth portfolio", closedOn: null };
  const closed = (closedOn: string | null) => ({
    id: "pf2",
    name: CLOSED_PORTFOLIO.name,
    closedOn,
  });

  function provider(
    portfolios: unknown[],
    values: Record<string, { date: string }[]> = {},
    contributions: unknown[] = [],
  ) {
    const fake = new Fake();
    fake.pages.set("accounts/p3", { portfolios, portfolioValues: values });
    fake.pages.set("pillar-3a", { contributions });
    fake.results.set("accounts/p3#addPortfolio", (f) => ({
      data: { id: f.name === CLOSED_PORTFOLIO.name ? "pf2" : "pf1" },
      redirect: null,
    }));
    return fake;
  }

  const funded = (id: string, date: string) => ({
    source: "manual",
    portfolioId: id,
    date,
  });
  const fundedBoth = [
    funded("pf1", "2025-02-10"),
    funded("pf2", CLOSED_PORTFOLIO.contribution.date),
  ];

  it("opens, funds, values and then closes a portfolio that moved to another provider", async () => {
    const fake = provider([main]);
    await seedPillar3a(fake.context("2026-01-10"), "p3");
    const order = fake.calls
      .filter((c) => c.fields.portfolioId === "pf2" || c.fields["value:pf2"])
      .map((c) => c.action);
    expect(order).toEqual([
      "addContribution",
      "setPortfolioValues",
      "closePortfolio",
    ]);
    const added = fake
      .of("addPortfolio")
      .find((c) => c.fields.name === CLOSED_PORTFOLIO.name)!;
    expect(added.fields).toMatchObject({
      number: "PF-0871",
      openedOn: "2024-03-04",
    });
    expect(fake.of("closePortfolio")).toEqual([
      {
        path: "accounts/p3",
        action: "closePortfolio",
        fields: {
          portfolioId: "pf2",
          closedOn: "2025-12-15",
          closeReason: "transfer",
        },
      },
    ]);
    const values = fake
      .of("setPortfolioValues")
      .find((c) => "value:pf2" in c.fields)!;
    expect(values.fields).toMatchObject({
      date: "2025-11-30",
      "value:pf2": "7480.00",
      "gain:pf2": "680.00",
    });
    // The value goes in before the closing date: a closed portfolio takes none on or after it.
    expect(String(values.fields.date) < CLOSED_PORTFOLIO.closedOn).toBe(true);
  });

  it("adds nothing once it is closed, funded and valued", async () => {
    const fake = provider(
      [main, closed("2025-12-15")],
      { pf2: [{ date: CLOSED_PORTFOLIO.value.date }] },
      fundedBoth,
    );
    await seedPillar3a(fake.context("2026-01-10"), "p3");
    expect(
      fake.calls.filter(
        (c) =>
          c.fields.portfolioId === "pf2" ||
          c.fields.name === CLOSED_PORTFOLIO.name ||
          "value:pf2" in c.fields,
      ),
    ).toEqual([]);
  });

  it("finishes closing a portfolio an interrupted run left open, without repeating its value", async () => {
    const fake = provider(
      [main, closed(null)],
      { pf2: [{ date: CLOSED_PORTFOLIO.value.date }] },
      fundedBoth,
    );
    await seedPillar3a(fake.context("2026-01-10"), "p3");
    expect(fake.of("closePortfolio")).toHaveLength(1);
    expect(
      fake.of("setPortfolioValues").filter((c) => "value:pf2" in c.fields),
    ).toEqual([]);
    expect(fake.of("addContribution")).toEqual([]);
  });
});

describe("taxes", () => {
  const rows = (office: { date: string; reference: string | null }[]) => ({
    reconciliation: {
      year: { id: "t" },
      rows: office.map((o) => ({ office: o })),
    },
  });

  it("creates years that have no row yet, also when only bills mention them", async () => {
    const { bills } = buildLedger("2026-11-24");
    const fake = new Fake();
    fake.pages.set("taxes/2025", {
      reconciliation: { year: { id: null }, rows: [] },
    });
    fake.pages.set("taxes/2026", rows([]));
    await seedTaxes(fake.context(), bills);
    expect(fake.of("create").map((c) => c.fields.year)).toEqual(["2025"]);
    expect(fake.of("create")[0]!.fields).toMatchObject({
      authority: TAX_YEARS[0]!.authority,
      assessedTotal: "",
    });
    expect(fake.of("addCredit")).toHaveLength(4);
  });

  it("creates a year the server does not know at all, and skips known credits", async () => {
    const { bills } = buildLedger("2026-11-24");
    const fake = new Fake();
    const known = bills.find((b) => b.invoiceNumber === "TAX-2026-1")!;
    fake.pages.set(
      "taxes/2026",
      rows([{ date: "2026-03-21", reference: known.reference }]),
    );
    await seedTaxes(fake.context(), bills);
    expect(fake.of("create").map((c) => c.fields.year)).toEqual(["2025"]);
    const credited = fake
      .of("addCredit")
      .filter((c) => c.path === "taxes/2026");
    expect(credited).toHaveLength(2);
    expect(credited.map((c) => c.fields.reference)).not.toContain(
      known.reference,
    );
  });

  it("rethrows errors other than a missing year", async () => {
    const fake = new Fake();
    fake.page = async () => {
      throw new ApiError("GET failed (500)", 500);
    };
    await expect(seedTaxes(fake.context(), [])).rejects.toThrow(/500/);
  });
});

describe("pension", () => {
  it("adds the certificate with its account and the details once", async () => {
    const fake = new Fake();
    fake.pages.set("pension", {
      profile: { ahvSource: null },
      accounts: [],
      certificates: [],
    });
    await seedPension(fake.context());
    expect(fake.of("saveCertificate")[0]!.fields).toMatchObject({
      accountName: PENSION.accountName,
      asOf: "2025-12-31",
      savings: "152300.00",
    });
    expect(fake.of("saveProfile")).toHaveLength(1);

    const again = new Fake();
    again.pages.set("pension", {
      profile: { ahvSource: "estimate" },
      accounts: [{ id: "a-1", name: PENSION.accountName }],
      certificates: [{ accountId: "a-1" }],
    });
    await seedPension(again.context());
    expect(again.calls).toEqual([]);
  });

  it("puts the certificate on the account that is there already", async () => {
    const fake = new Fake();
    fake.pages.set("pension", {
      profile: { ahvSource: "none" },
      accounts: [{ id: "a-1", name: PENSION.accountName }],
      certificates: [],
    });
    await seedPension(fake.context());
    expect(fake.of("saveCertificate")[0]!.fields).toMatchObject({
      accountId: "a-1",
    });
    expect(fake.of("saveCertificate")[0]!.fields).not.toHaveProperty(
      "accountName",
    );
  });
});

describe("seed", () => {
  it("stops before the next step once asked to", async () => {
    const fake = new Fake();
    fake.pages.set("accounts", { institutions: [], accounts: [] });
    fake.results.set("accounts#createInstitution", (f) => ({
      data: { id: String(f.name) },
      redirect: null,
    }));
    let calls = 0;
    const ctx = fake.context();
    ctx.stopped = () => ++calls > 1;
    await expect(seed(ctx)).rejects.toBeInstanceOf(Interrupted);
    expect(fake.of("createInstitution")).toHaveLength(INSTITUTIONS.length);
    expect(fake.of("createAccount")).toEqual([]);
  });
});
