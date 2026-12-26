import {
  copyFileSync,
  mkdirSync,
  mkdtempSync,
  readdirSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { basename, join, relative } from "node:path";
import { gzipSync } from "node:zlib";
import type { z } from "zod";
import { afterAll, beforeAll, describe, expect, it, vi } from "vitest";
import { minor } from "$lib/money";
import { handleAppApi } from "$lib/server/app-api/gate";
import {
  approveAppSignIn,
  createAppSignIn,
  createPendingLogin,
} from "$lib/server/auth/challenges";
import {
  closeDatabase,
  migrateDatabase,
  openDatabase,
  setDB,
  withExclusiveClient,
  type DB,
} from "$lib/server/db";
import { drainDetached } from "$lib/server/detached";
import { getLastScan, scanInbox, setLastScan } from "$lib/server/inbox";
import {
  setMarketDataEnabled,
  setQuoteProvider,
} from "$lib/server/investments";
import { updateAccount, updateInstitution } from "$lib/server/ledger";
import { saveSettings } from "$lib/server/notifications/store";
import { linkTransfers } from "$lib/server/transfers";
import { MemoryBlobStore, setStore } from "$lib/server/storage";
import { addDays, monthOf, seedContractData } from "$lib/testing/app-contract";
import {
  createTestUser,
  enableTotp,
  loginTestUser,
  TEST_PASSWORD,
} from "$lib/testing/auth";
import { createTestEvent } from "$lib/testing/event";
import { fixture } from "$lib/testing/fixtures";
import {
  EXAMPLE_IBAN_OTHER,
  FOREIGN_IBANS,
} from "$lib/testing/fixtures/bill-identifiers";
import released from "$lib/testing/fixtures/app-compat/requests.json";
import {
  seedAccount,
  seedImportedTransaction,
  seedInstitution,
} from "$lib/testing/ledger";
import { seedPortfolio } from "$lib/testing/pillar3a";

/*
 * Requests the released apps send, replayed against this server: the page
 * queries, the forms with the fields each version knows, and the endpoints
 * (src/lib/testing/fixtures/app-compat/README.md). Each one runs on its own
 * copy of the same synthetic database. SQLite only: the copy is a file copy,
 * and what a request may look like does not depend on the database.
 */

/** The names of query parameters and form fields the server asked for. */
const { read, watched, watching } = vi.hoisted(() => {
  const read = new Set<string>();
  const watched = <T extends object>(values: T): T =>
    new Proxy(values, {
      get(target, name) {
        if (typeof name === "string") read.add(name);
        return Reflect.get(target, name) as unknown;
      },
    });
  const watching = <S extends z.ZodType>(schema: S): S =>
    Object.assign(Object.create(schema) as S, {
      safeParse: (values: object) => schema.safeParse(watched(values)),
    });
  return { read, watched, watching };
});

vi.mock("$lib/server/forms", async (original) => {
  const actual = await original<typeof import("$lib/server/forms")>();
  return {
    ...actual,
    formToObject: (form) => watched(actual.formToObject(form)),
    parseForm: (schema, form) => actual.parseForm(watching(schema), form),
  } satisfies typeof actual;
});

vi.mock("$lib/server/app-api/reminders", async (original) => {
  const actual =
    await original<typeof import("$lib/server/app-api/reminders")>();
  return {
    ...actual,
    reminderQuerySchema: watching(actual.reminderQuerySchema),
  } satisfies typeof actual;
});

for (const { prototype } of [FormData, URLSearchParams]) {
  for (const method of ["get", "getAll", "has"] as const) {
    const original = prototype[method] as (name: string) => never;
    vi.spyOn(prototype, method).mockImplementation(function (
      this: FormData & URLSearchParams,
      name: string,
    ) {
      read.add(name);
      return original.call(this, name);
    });
  }
}

type Json = null | boolean | number | string | Json[] | { [key: string]: Json };
type Row = Record<string, Json>;

interface AppRequest {
  /** The first version of the apps that sends this. */
  app: string;
  request: string;
  body?: Row;
  as?: string;
  answers?: Row;
  type?: string;
  redirect?: string;
  edits?: { entity: string; changes: string[] };
}

const requests = released as unknown as AppRequest[];

type Handler = (event: never) => Promise<Response>;
const handlers = import.meta.glob<Partial<Record<"GET" | "POST", Handler>>>(
  "./**/+server.ts",
  { eager: true },
);

const root = mkdtempSync(join(tmpdir(), "kept-app-requests-"));
const inbox = join(root, "inbox");
const seeded = join(root, "seeded.db");

const blobs: [string, Uint8Array][] = [];
let names: Record<string, string> = {};
let tokens: Record<string, string> = {};
let open: DB | null = null;
let copies = 0;

async function call(
  request: string,
  body?: Row,
  as = "alice",
): Promise<Response> {
  const [method, target] = request.split(" ") as ["GET" | "POST", string];
  const url = `http://localhost/api/app/v1/${target}`;
  const path = decodeURIComponent(new URL(url).pathname).replace(
    "/api/app/v1/",
    "",
  );
  const bridge = /^(pages|endpoints)\/(.+)$/.exec(path);
  const file = bridge ? `${bridge[1]}/[...path]` : path;
  const handler = handlers[`./${file}/+server.ts`]?.[method];
  if (!handler) throw new Error(`${method} ${path} has no handler`);
  const event = createTestEvent({
    url,
    method,
    params: bridge ? { path: bridge[2]! } : {},
    body: method === "POST" ? JSON.stringify(body ?? {}) : undefined,
    headers: {
      authorization: `Bearer ${tokens[as]}`,
      "content-type": "application/json",
    },
  });
  return handleAppApi(event as never, () => handler(event as never));
}

async function page(path: string, as?: string): Promise<Row> {
  const res = await call(`GET pages/${path}`, undefined, as);
  const body = (await res.json()) as { data?: Row };
  if (!body.data) throw new Error(`${path} answered ${JSON.stringify(body)}`);
  return body.data;
}

/** `transactions.items.<id>`: a list is entered by an id (or another value) of its element. */
function at(data: Json, path: string): Json {
  return path.split(".").reduce<Json>((value, key) => {
    const next = Array.isArray(value)
      ? value.find((v) =>
          Object.values(v as Row)
            .map(String)
            .includes(key),
        )
      : (value as Row | null)?.[key];
    if (next === undefined) throw new Error(`${path} is not on the page`);
    return next;
  }, data);
}

function fill<T extends Json>(value: T): T {
  if (typeof value === "string") {
    if (value.startsWith("file:")) {
      const file = value.slice("file:".length);
      return {
        $file: {
          name: basename(file),
          type: file.endsWith(".pdf") ? "application/pdf" : "application/xml",
          base64: Buffer.from(fixture(file)).toString("base64"),
        },
      } as unknown as T;
    }
    return value.replace(/<(\w+)>/g, (_, name: string) => {
      if (names[name] === undefined) throw new Error(`<${name}> has no value`);
      return names[name];
    }) as T;
  }
  if (Array.isArray(value)) return value.map((v) => fill(v)) as T;
  if (value !== null && typeof value === "object") {
    return Object.fromEntries(
      Object.entries(value).map(([k, v]) => [fill(k), fill(v)]),
    ) as T;
  }
  return value;
}

async function openSeeded(path: string): Promise<void> {
  open = openDatabase(path);
  setDB(open);
  const store = new MemoryBlobStore();
  for (const [key, bytes] of blobs) await store.put(key, bytes);
  setStore(store);
}

async function close(): Promise<void> {
  await drainDetached();
  if (open) await closeDatabase(open);
  open = null;
  setDB(null);
  setStore(null);
}

/** Query parameters and form fields; `value:<id>` is matched by its prefix, so it is left to `edits`. */
function namesOf(request: string, body: Row = {}): string[] {
  const query = new URL(request.split(" ")[1]!, "http://localhost")
    .searchParams;
  return [
    ...query.keys(),
    ...(request.startsWith("POST pages/") ? Object.keys(body) : []),
  ].filter((name) => !name.includes(":"));
}

/** The first row with these values, or just the first one. */
function find(rows: Json | undefined, values: Row = {}): Row {
  const row = (rows as Row[]).find((candidate) =>
    Object.entries(values).every(([key, v]) => candidate[key] === v),
  );
  if (!row) throw new Error(`the dataset has no ${JSON.stringify(values)}`);
  return row;
}

async function seed(): Promise<void> {
  open = openDatabase(seeded);
  await migrateDatabase(open);
  setDB(open);
  const store = new MemoryBlobStore();
  setStore(store);

  const alice = await createTestUser({ username: "alice", role: "admin" });
  const dora = await createTestUser({ username: "dora" });
  await createTestUser({ username: "carol" });
  tokens = {
    alice: (await loginTestUser(alice)).token,
    dora: (await loginTestUser(dora)).token,
  };
  const ids = await seedContractData(alice.id);
  const { accounts: a, bills: b, today } = ids;

  // Values a form of an older app does not show, so that losing one is noticed.
  await updateInstitution(alice.id, ids.institutions.bank, {
    name: "Example Bank",
    bic: "EXAMCHZZ",
    color: "#1a73e8",
    websiteUrl: "https://bank.example.org",
  });
  const before = (await page(`accounts/${a.checking}`)).account as Row;
  await updateAccount(alice.id, a.checking, {
    ...(before as unknown as Parameters<typeof updateAccount>[2]),
    institutionId: ids.institutions.bank,
    depositIban: EXAMPLE_IBAN_OTHER,
    websiteUrl: "https://checking.example.org",
  });
  await saveSettings(alice.id, {
    billDueEnabled: true,
    billDueDays: 5,
    billOverdueEnabled: true,
    budgetEnabled: true,
    budgetPercent: 90,
    staleImportEnabled: false,
    staleImportDays: 21,
    lowBalanceEnabled: true,
    pillar3aEnabled: true,
  });
  await setMarketDataEnabled(alice.id, true);

  // A transfer whose amount in the other currency nothing on the euro account suggests.
  await seedImportedTransaction(alice.id, a.checking, {
    bookingDate: addDays(today, -75),
    amount: minor(-7_500),
    counterpartyIban: FOREIGN_IBANS[0],
    description: "Pocket money",
  });
  await linkTransfers(alice.id, {});

  // Things to delete and to link that nothing else depends on.
  const unusedInstitution = await seedInstitution(alice.id, "Example Unused");
  const emptyAccount = await seedAccount(alice.id, { name: "Example Empty" });
  const unusedPortfolio = await seedPortfolio(alice.id, a.pillar3a, {
    name: "Example Portfolio Unused",
    openedOn: today,
  });
  const out = await seedImportedTransaction(alice.id, a.wallet, {
    bookingDate: addDays(today, -2),
    amount: minor(-6_000),
    description: "Paid in",
  });
  const back = await seedImportedTransaction(alice.id, a.joint, {
    bookingDate: addDays(today, -2),
    amount: minor(6_000),
    description: "Paid in",
  });

  const folder = join(inbox, "alice", "Example Wallet");
  mkdirSync(folder, { recursive: true });
  writeFileSync(join(folder, "statement.csv"), fixture("csv/overlap-b.csv"));
  setLastScan(
    await scanInbox(
      { dir: inbox, intervalSeconds: 60 },
      { now: Date.now() + 3_600_000 },
    ),
  );

  const [recoveryCode] = await enableTotp(dora);
  const pending = await createPendingLogin(dora.id);
  const signIn = await createAppSignIn();
  const browserCode = await approveAppSignIn(signIn.request, alice.id);

  const checking = await page(`accounts/${a.checking}`);
  const savings = await page(`accounts/${a.savings}`);
  const investment = await page(`accounts/${a.investment}`);
  const pillar3a = await page(`accounts/${a.pillar3a}`);
  const euro = await page(`accounts/${a.euro}`);
  const imports = await page(`accounts/${a.creditCard}/imports`);
  const openBill = await page(`bills/${b.open}`);
  const partialBill = await page(`bills/${b.partial}`);
  const budgets = await page(`budgets?month=${ids.budgetMonth}`);
  const forecast = await page("forecast");
  const goals = await page("goals");
  const payBills = await page("bills/pay");
  const calendar = await page("settings/calendar");
  const inboxPage = await page("import");
  const investments = await page(`investments?prices=${ids.securities.etf}`);
  const pension = await page("pension");
  const contributions = await page("pillar-3a");
  const recurring = await page("recurring");
  const taxes = await page(`taxes/${ids.taxYear}`);
  const categories = await page("settings/categories");

  const items = at(checking, "transactions.items") as Row[];
  const imported = find(items, { note: "Paid with the loyalty card" });
  const manual = find(items, { note: "Cash from relatives" });
  const needsAmount = at(euro, "transfers.needsAmount");
  const portfolio = find(pillar3a.portfolios, { name: "Example Portfolio A" });
  const closed = find(pillar3a.portfolios, { name: "Example Portfolio B" });
  const value = find(
    at(pillar3a, `portfolioValues.${portfolio.id as string}`),
    { date: portfolio.latestValueDate! },
  );
  const trade = find(investment.trades, { securityId: ids.securities.stock });
  const category = (name: string) => find(categories.categories, { name }).id!;
  const contribution = (values: Row) =>
    find(contributions.contributions, values);
  const certificate = find(pension.certificates);
  const planned = find(forecast.planned, { label: "Car service" });
  const goal = find(goals.goals, { name: "Example Holiday" });
  const budget = find(at(budgets, "report.currencies"), { currency: "CHF" });
  const outside3a = contribution({ source: "manual" });
  const detected3a = contribution({ source: "detected", id: null });
  // The first payment to the tax office and the line that counts it.
  const matched = find(at(taxes, "reconciliation.rows"), { kind: "matched" });

  names = Object.fromEntries(
    Object.entries({
      ...a,
      ...ids.institutions,
      ...ids.securities,
      today,
      soon: addDays(today, 14),
      month: ids.budgetMonth,
      monthStart: `${monthOf(today, 1)}-01`,
      taxYear: ids.taxYear,
      thisYear: ids.taxYear + 1,
      password: TEST_PASSWORD,
      pendingToken: pending.token,
      recoveryCode,
      browserRequest: signIn.request,
      browserSecret: signIn.secret,
      browserCode,
      unusedInstitution: unusedInstitution.id,
      emptyAccount: emptyAccount.id,
      unusedPortfolio: unusedPortfolio.id,
      unlinkedTx: out.id,
      unlinkedPeer: back.id,
      openBill: b.open,
      partialBill: b.partial,
      cancelledBill: b.cancelled,
      document: ids.documentId,
      statement: ids.pending.statement,
      csv: ids.pending.csv,
      payment: ids.focusTransactionId,
      importedTx: imported.id,
      receipt: find(at(checking, `receipts.${imported.id as string}`)).id,
      manualTx: manual.id,
      manualTxDate: manual.bookingDate,
      uncategorizedTx: find(items, { categoryId: null, transfer: null }).id,
      linkedTx: items.find((row) => row.transfer !== null)?.id,
      openTransfer: find(needsAmount, { description: "Top up euros" })
        .transferId,
      openTransferAlone: find(needsAmount, { description: "Pocket money" })
        .transferId,
      openTransferPeer: find(at(euro, "transactions.items"), {
        description: "Incoming transfer",
      }).id,
      savingsOpening: at(savings, "account.openingDate"),
      snapshot: find(savings.snapshots).id,
      trade: trade.id,
      tradeDate: trade.date,
      portfolio: portfolio.id,
      closedPortfolio: closed.id,
      closedPortfolioOpened: closed.openedOn,
      portfolioValue: value.id,
      portfolioValueDate: value.date,
      import: find(imports.imports).id,
      allocation: find(partialBill.allocations).id,
      partialBillIssued: at(partialBill, "bill.issueDate"),
      partialBillDue: at(partialBill, "bill.dueDate"),
      dismissedPayment: find(openBill.dismissed).id,
      budget: find(budget.rows, { categoryId: category("Groceries") }).budgetId,
      goal: goal.id,
      goalDate: goal.targetDate,
      paymentFile: find(payBills.recentFiles).id,
      openBillIban: at(openBill, "bill.creditorIban"),
      calendarLink: find(calendar.links).id,
      planned: planned.id,
      plannedDate: planned.date,
      price: find(at(investments, "priceHistory.prices"), { source: "manual" })
        .id,
      certificate: certificate.id,
      certificateDate: certificate.asOf,
      certificateInterest: String((certificate.interestBps as number) / 100),
      contribution: outside3a.id,
      contributionDate: outside3a.date,
      contributionKey: outside3a.key,
      detectedContribution: detected3a.transactionId,
      detectedContributionDate: detected3a.date,
      annotatedContribution: contribution({ note: "Paid from checking" })
        .transactionId,
      series: find(recurring.series, { name: "Example Property Management AG" })
        .id,
      dismissedSeries: find(recurring.series, { status: "dismissed" }).id,
      credit: at(matched, "office.id"),
      creditDate: at(matched, "office.date"),
      birthMonth: at(pension, "profile.birthMonth"),
      taxPayment: at(matched, "mine.transactionId"),
      deduction: find(
        (at(taxes, "deductions.totals") as Row[]).flatMap(
          (t) => t.lines as Row[],
        ),
        { source: "category" },
      ).transactionId,
      excludedDeduction: find(at(taxes, "deductions.excluded")).transactionId,
      rule: find(categories.rules, { counterpartyContains: "Grocer" }).id,
      groceries: category("Groceries"),
      food: category("Food"),
      health: category("Health"),
      insurance: category("Insurance"),
      inboxEntry: find(at(inboxPage, "inbox.entries"), { status: "review" }).id,
    }).map(([name, v]) => {
      if (v === undefined || v === null) {
        throw new Error(`the dataset has no <${name}>`);
      }
      return [name, String(v)];
    }),
  );

  for await (const { key } of store.list("")) {
    blobs.push([key, (await store.get(key))!]);
  }
}

/** What the requests run on, for their replay against the Go server (server/parity). */
function keepDataset(dir: string): void {
  const base64 = (bytes: Uint8Array) => Buffer.from(bytes).toString("base64");
  const files = readdirSync(inbox, { recursive: true, withFileTypes: true })
    .filter((e) => e.isFile())
    .map((e) => join(e.parentPath, e.name));
  const data = {
    now: Date.now(),
    names,
    tokens,
    lastScan: getLastScan(),
    database: base64(readFileSync(seeded)),
    blobs: Object.fromEntries(blobs.map(([k, v]) => [k, base64(v)])),
    inbox: Object.fromEntries(
      files.map((f) => [relative(inbox, f), base64(readFileSync(f))]),
    ),
  };
  writeFileSync(
    join(dir, "app-requests.jsonl.gz"),
    gzipSync(JSON.stringify({ kind: "blob", id: "app-requests", data })),
  );
}

describe("requests of the released apps", () => {
  beforeAll(async () => {
    vi.stubEnv("KEPT_INBOX_DIR", inbox);
    vi.stubGlobal("fetch", async () => new Response("ok"));
    setQuoteProvider({
      history: async () => ({ currency: "CHF", points: [] }),
      fx: async () => [],
      search: async () => [],
    });
    await seed();
    // The migrator leaves statements open, so closing may keep rows in the WAL, which is not copied.
    await withExclusiveClient((client) =>
      client.exec("PRAGMA wal_checkpoint(TRUNCATE)"),
    );
    await close();
    if (process.env.KEPT_PARITY_OUT) keepDataset(process.env.KEPT_PARITY_OUT);
  }, 120_000);

  afterAll(() => {
    setQuoteProvider(null);
    setLastScan(null);
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
    rmSync(root, { recursive: true, force: true });
  });

  it.each(
    requests.map((r) => {
      const fields = Object.keys(r.body ?? {}).join(" ");
      return [`${r.app}: ${r.request} ${fields}`, r] as const;
    }),
  )("%s", async (_, r) => {
    const copy = join(root, `${++copies}.db`);
    copyFileSync(seeded, copy);
    await openSeeded(copy);
    try {
      const request = fill(r.request);
      const pagePath = /pages\/([^?]+)/.exec(request)?.[1] ?? "";
      const entity = r.edits && fill(r.edits.entity);
      const before = entity ? at(await page(pagePath, r.as), entity) : null;

      const sent = r.body && fill(r.body);
      read.clear();
      const res = await call(request, sent, r.as);
      expect(
        namesOf(request, sent).filter((name) => !read.has(name)),
        "the server no longer reads what the app sends",
      ).toEqual([]);
      const type = res.headers.get("content-type") ?? "";
      if (r.type) {
        expect(res.status).toBe(200);
        expect(type).toContain(r.type);
        expect((await res.arrayBuffer()).byteLength).toBeGreaterThan(0);
        return;
      }
      const text = await res.text();
      expect(res.status, text.slice(0, 500)).toBe(200);
      const body = JSON.parse(text) as Row;
      if (request.startsWith("GET pages/")) {
        expect(Object.keys(body), text.slice(0, 200)).toEqual(["data"]);
      }
      if (request.startsWith("POST pages/")) {
        expect(body, text.slice(0, 500)).toMatchObject({ ok: true });
      }
      if (r.redirect) {
        const start = fill(r.redirect);
        expect(String(body.redirect).slice(0, start.length)).toBe(start);
      }
      if (r.answers) {
        expect(pagePath ? body.data : body).toMatchObject(fill(r.answers));
      }
      if (entity) {
        const after = at(await page(pagePath, r.as), entity) as Row;
        const changed = Object.keys(after).filter(
          (key) =>
            key !== "updatedAt" &&
            JSON.stringify(after[key]) !== JSON.stringify((before as Row)[key]),
        );
        expect(changed.sort()).toEqual([...r.edits!.changes].sort());
      }
    } finally {
      await close();
      rmSync(copy, { force: true });
    }
  });
});
