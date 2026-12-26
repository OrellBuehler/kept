import { afterEach, describe, expect, it } from "vitest";
import { API_SCOPES, HIDDEN_FIELDS, type HiddenField } from "$lib/api-tokens";
import {
  assignCategory,
  createCategory,
  createRule,
} from "$lib/server/categories";
import { ruleInputSchema } from "$lib/server/categories";
import { createBill } from "$lib/server/bills/bills";
import { listChanges } from "$lib/server/audit";
import { runAsActor } from "$lib/server/audit/context";
import { apiAuthFailureLimiter } from "$lib/server/external-api/gate";
import { mcpTokenLimiter } from "$lib/server/mcp/gate";
import { TOOLS } from "$lib/server/mcp/tools/index";
import { API_REDACTIONS, MCP_REDACTIONS } from "$lib/server/redaction";
import { billInput } from "$lib/testing/bills";
import { useTestDB } from "$lib/testing/db";
import { callApi, seedToken } from "$lib/testing/external-api";
import {
  buildLeakWorld,
  LEAK_VALUES,
  type LeakWorld,
} from "$lib/testing/leak-world";
import { callTool, listToolNames } from "$lib/testing/mcp";
import { EXAMPLE_IBAN_THIRD } from "$lib/testing/fixtures/bill-identifiers";
import { minor } from "$lib/money";

afterEach(() => {
  mcpTokenLimiter.reset();
  apiAuthFailureLimiter.reset();
});

/** Every scope a credential can hold; conflicting ones are dropped at request time, which is part of what is tested. */
const ALL = API_SCOPES.filter((s) => s !== "links:write");

/** Hide each group alone, then all of them. */
const CONFIGS: HiddenField[][] = [
  ...HIDDEN_FIELDS.map((g) => [g]),
  [...HIDDEN_FIELDS],
];

/**
 * Values of the world that no tool or endpoint ever returns, so that the
 * positive control (an unrestricted credential does see them) skips them. A
 * hidden-field search must still not find them (see the search tests).
 */
const NEVER_RETURNED = new Set<string>([
  ...LEAK_VALUES.account_numbers.filter((v) => v !== "RE-7731-ZQ"),
  "Mitteilung Jupiterlicht",
]);

const NOT_IN_REST = new Set([
  "Notiz Kolibri",
  "Steueramt Zinnoberstadt",
  "Veranlagung Sonnenfinsternis",
  "5555555",
  "5133907",
  "8450731",
]);

const forbidden = (hidden: readonly HiddenField[]) =>
  hidden.flatMap((g) => LEAK_VALUES[g]);

function expectNoLeak(
  where: string,
  text: string,
  hidden: readonly HiddenField[],
) {
  for (const value of forbidden(hidden)) {
    expect(
      text,
      `${where} leaks "${value}" with ${hidden.join("+")} hidden`,
    ).not.toContain(value);
  }
}

type Args = Record<string, unknown>;

/** One entry per tool: the call that exercises its output. A new tool fails the coverage test until it has one. */
function toolCalls(
  w: LeakWorld,
  spares: { category: string; rule: string; changes: string[] },
) {
  const calls: Record<string, Args[]> = {
    whoami: [{}],
    list_bills: [{}, { q: "Nachtigall" }],
    get_bill: [{ billId: w.bill.id }],
    create_bill: [{ creditorName: "Neu AG", amount: "12.00", notes: "x" }],
    update_bill: [{ billId: w.spare.id, notes: "y" }],
    set_bill_cancelled: [{ billId: w.spare.id, cancelled: false }],
    delete_bill: [{ billId: w.spare.id }],
    list_match_suggestions: [{}],
    list_payment_candidates: [
      { billId: w.bill.id },
      { billId: w.bill.id, q: "Heliotrop" },
    ],
    allocate_payment: [
      { billId: w.spare.id, paymentId: w.t3.id, amount: "10.00" },
    ],
    remove_allocation: [{ allocationId: w.allocation.id }],
    dismiss_suggestion: [{ billId: w.bill.id, paymentId: w.t3.id }],
    run_auto_match: [{}],
    list_transactions: [{}, { q: "Heliotrop" }, { sort: "date", order: "asc" }],
    get_transaction: [{ paymentId: w.t1.id }, { paymentId: w.t2.id }],
    update_transaction: [{ paymentId: w.t1.id, categoryId: w.food.id }],
    update_transactions: [
      { changes: [{ paymentId: w.t2.id, categoryId: w.food.id }] },
    ],
    list_accounts: [{}],
    get_balances: [{}],
    get_net_worth: [{}],
    list_categories: [{}],
    list_category_rules: [{}],
    create_category: [{ name: "Neu", kind: "expense" }],
    update_category: [{ categoryId: w.extra.id, color: "#112233" }],
    delete_category: [{ categoryId: spares.category }],
    create_category_rule: [
      { categoryId: w.extra.id, counterpartyContains: "zzz" },
    ],
    update_category_rule: [{ ruleId: w.rule.id, priority: 7 }],
    delete_category_rule: [{ ruleId: spares.rule }],
    apply_category_rules: [{}],
    get_budgets: [{ month: "2026-03" }],
    list_recurring_payments: [{}],
    get_forecast: [{ days: 90 }],
    list_upcoming_payments: [{ days: 60 }],
    list_planned_items: [{}],
    list_savings_goals: [{}],
    get_investments: [{}],
    get_pillar3a: [{}],
    list_tax_years: [{}],
    get_tax_year: [{ year: 2025 }],
    list_changes: [{}],
    revert_change: [{ changeId: spares.changes[0] }],
    revert_changes: [{ changeIds: spares.changes.slice(1) }],
  };
  return calls;
}

/** Change-log entries made by the credential before its owner hid anything: their summaries name a creditor. */
async function seedChanges(w: LeakWorld, credentialId: string) {
  const actor = {
    kind: "mcp" as const,
    userId: w.user.id,
    tokenId: credentialId,
    label: "leak token",
  };
  await runAsActor(actor, async () => {
    await createBill(
      w.user.id,
      billInput({ creditorName: "Vantablack Treuhand", amount: minor(100) }),
    );
    await createBill(
      w.user.id,
      billInput({
        creditorName: null,
        creditorIban: EXAMPLE_IBAN_THIRD,
        invoiceNumber: "RE-7731-ZQ",
        amount: minor(100),
      }),
    );
    await assignCategory(w.user.id, w.t2.id, w.extra.id);
  });
  const log = (await listChanges(w.user.id, { tokenId: credentialId })).items;
  return log.map((e) => e.id);
}

async function spares(w: LeakWorld, credentialId: string) {
  const category = await createCategory(w.user.id, {
    name: "Spare",
    kind: "expense",
    parentId: null,
    color: null,
    icon: null,
  });
  const rule = await createRule(
    w.user.id,
    ruleInputSchema.parse({
      categoryId: category.id,
      priority: "",
      counterpartyContains: "Nobody",
      descriptionContains: "",
      counterpartyIban: "",
      amountSign: "",
    }),
  );
  return {
    category: category.id,
    rule: rule.id,
    changes: await seedChanges(w, credentialId),
  };
}

describe("hidden fields: the MCP server leaks none of a hidden group", () => {
  useTestDB();

  it("shows the seeded values to an unrestricted credential (the control)", async () => {
    const w = await buildLeakWorld();
    const { token, info } = await seedToken(w.user.id, ALL);
    const extra = await spares(w, info.id);
    // The tools that pair data are only meaningful when the world gives them something.
    for (const name of ["list_match_suggestions", "list_payment_candidates"]) {
      const r = await callTool(token, name, { billId: w.bill.id });
      expect((r.data.items as unknown[]).length, name).toBeGreaterThan(0);
    }
    let all = "";
    for (const [name, argSets] of Object.entries(toolCalls(w, extra))) {
      for (const args of argSets) {
        if (name.startsWith("revert") || name.startsWith("delete")) continue;
        all += (await callTool(token, name, args)).text;
      }
    }
    for (const group of HIDDEN_FIELDS) {
      for (const value of LEAK_VALUES[group]) {
        if (NEVER_RETURNED.has(value)) continue;
        // The MCP server speaks decimal strings, never minor units.
        if (group === "amounts" && /^\d+$/.test(value)) continue;
        expect(all, `the world never shows ${value}`).toContain(value);
      }
    }
  });

  for (const hidden of CONFIGS) {
    it(`hiding ${hidden.join(" + ")}: no tool result or error contains it`, async () => {
      const w = await buildLeakWorld();
      const { token, info } = await seedToken(w.user.id, ALL, {
        hiddenFields: hidden,
      });
      const extra = await spares(w, info.id);
      const calls = toolCalls(w, extra);
      const available = new Set(await listToolNames(token));
      expect(available.has("whoami")).toBe(true);

      const order = [...TOOLS].sort(
        (a, b) =>
          Number(a.annotations.readOnlyHint === false) -
          Number(b.annotations.readOnlyHint === false),
      );
      let answered = 0;
      for (const tool of order) {
        const argSets = calls[tool.name];
        expect(argSets, `no call for ${tool.name}`).toBeDefined();
        for (const args of argSets!) {
          const r = await callTool(token, tool.name, args);
          expectNoLeak(tool.name, r.text, hidden);
          expectNoLeak(tool.name, JSON.stringify(r.data), hidden);
          if (!available.has(tool.name)) {
            expect(r.isError, `${tool.name} is not offered`).toBe(true);
            continue;
          }
          if (r.isError) continue;
          answered++;
          expect(r.data.hidden, `${tool.name} names what is hidden`).toEqual(
            HIDDEN_FIELDS.filter((g) => hidden.includes(g)),
          );
        }
      }
      expect(answered).toBeGreaterThan(5);
    });
  }

  it("withholds the change-log summaries that name a creditor, an invoice number or a counterparty", async () => {
    const w = await buildLeakWorld();
    const { token, info } = await seedToken(w.user.id, [
      "changes:read",
      "bills:read",
      "transactions:read",
    ]);
    await seedChanges(w, info.id);
    const open = await callTool(token, "list_changes");
    expect(JSON.stringify(open.data)).toContain("Vantablack Treuhand");
    expect(JSON.stringify(open.data)).toContain("RE-7731-ZQ");
    for (const group of ["counterparties", "account_numbers"] as const) {
      const { token: hiding, info: hidingInfo } = await seedToken(
        w.user.id,
        ["changes:read", "bills:read", "transactions:read"],
        {
          hiddenFields: [group],
        },
      );
      await seedChanges(w, hidingInfo.id);
      const r = await callTool(hiding, "list_changes");
      const items = r.data.items as { summary?: string; action: string }[];
      expect(items.length).toBeGreaterThanOrEqual(2);
      for (const item of items) expect(item).not.toHaveProperty("summary");
      expect(r.data.hidden).toEqual([group]);
    }
  });

  it("tells a model what is withheld: in whoami, the server instructions and the tool descriptions", async () => {
    const w = await buildLeakWorld();
    const { token } = await seedToken(w.user.id, ["transactions:read"], {
      hiddenFields: ["amounts", "notes"],
    });
    const me = await callTool(token, "whoami");
    expect(me.data.connection).toMatchObject({
      hiddenFields: ["amounts", "notes"],
    });
    const { rpc, initialize } = await import("$lib/testing/mcp");
    const init = await initialize(token);
    expect(JSON.stringify(init.json.result)).toMatch(/hidden/);
    const listed = await rpc(token, "tools/list", {});
    const tools = listed.json.result!.tools as {
      name: string;
      description: string;
    }[];
    const list = tools.find((t) => t.name === "list_transactions")!;
    expect(list.description).toMatch(/hides amounts, notes/);
  });
});

describe("hidden fields: what is refused instead of redacted (MCP)", () => {
  useTestDB();

  const withHidden = async (...hidden: HiddenField[]) => {
    const w = await buildLeakWorld();
    const { token } = await seedToken(
      w.user.id,
      ["transactions:read", "bills:read", "accounts:read"],
      { hiddenFields: hidden },
    );
    return { w, token };
  };

  it("refuses sorting by a hidden column, and nothing else about sorting", async () => {
    const amounts = await withHidden("amounts");
    const byAmount = await callTool(amounts.token, "list_transactions", {
      sort: "amount",
    });
    expect(byAmount.isError).toBe(true);
    expect(byAmount.text).toMatch(/amount/i);
    expect(
      (
        await callTool(amounts.token, "list_transactions", {
          sort: "counterparty",
        })
      ).isError,
    ).toBe(false);
    expect(
      (await callTool(amounts.token, "list_transactions", { sort: "account" }))
        .isError,
    ).toBe(false);

    const names = await withHidden("counterparties");
    expect(
      (
        await callTool(names.token, "list_transactions", {
          sort: "counterparty",
        })
      ).isError,
    ).toBe(true);
    expect(
      (await callTool(names.token, "list_transactions", { sort: "amount" }))
        .isError,
    ).toBe(false);
  });

  it("searches only the fields that are visible, and refuses when none is", async () => {
    const descriptions = await withHidden("descriptions");
    const byText = async (t: string, q: string) =>
      (await callTool(t, "list_transactions", { q })).data.items as unknown[];
    expect(await byText(descriptions.token, "Heliotrop")).toEqual([]);
    expect(await byText(descriptions.token, "Quasar")).toHaveLength(1);

    const counterparties = await withHidden("counterparties");
    expect(await byText(counterparties.token, "Quasar")).toEqual([]);
    expect(await byText(counterparties.token, "Heliotrop")).toHaveLength(1);

    const both = await withHidden("counterparties", "descriptions");
    const refused = await callTool(both.token, "list_transactions", {
      q: "Quasar",
    });
    expect(refused.isError).toBe(true);
    expect(refused.text).toMatch(/search/i);
    expect((await callTool(both.token, "list_transactions", {})).isError).toBe(
      false,
    );
  });

  it("does not let a bill search confirm a hidden creditor, number, note or amount", async () => {
    const hits = async (token: string, q: string) =>
      ((await callTool(token, "list_bills", { q })).data.items as unknown[])
        .length;
    const open = await withHidden();
    expect(await hits(open.token, "Vantablack")).toBe(1);
    expect(await hits(open.token, "RE-7731")).toBe(1);
    expect(await hits(open.token, "Nachtigall")).toBe(1);
    expect(await hits(open.token, "62041.17")).toBe(1);

    expect(
      await hits((await withHidden("counterparties")).token, "Vantablack"),
    ).toBe(0);
    expect(
      await hits((await withHidden("account_numbers")).token, "RE-7731"),
    ).toBe(0);
    expect(await hits((await withHidden("notes")).token, "Nachtigall")).toBe(0);
    expect(await hits((await withHidden("amounts")).token, "62041.17")).toBe(0);
    // A hidden group does not hide the others from the search.
    expect(await hits((await withHidden("notes")).token, "Vantablack")).toBe(1);

    const none = await withHidden(
      "amounts",
      "counterparties",
      "account_numbers",
      "notes",
    );
    expect((await callTool(none.token, "list_bills", { q: "x" })).isError).toBe(
      true,
    );
  }, 120_000);

  it("does not offer the tools that cannot work without a hidden group", async () => {
    const w = await buildLeakWorld();
    const names = async (...hidden: HiddenField[]) =>
      listToolNames(
        (await seedToken(w.user.id, ALL, { hiddenFields: hidden })).token,
      );
    const open = await names();
    for (const tool of [
      "get_balances",
      "get_budgets",
      "list_match_suggestions",
      "list_payment_candidates",
      "create_bill",
      "allocate_payment",
      "update_transaction",
      "create_category_rule",
    ]) {
      expect(open, tool).toContain(tool);
    }
    const amounts = await names("amounts");
    for (const tool of [
      "get_balances",
      "get_net_worth",
      "get_budgets",
      "get_forecast",
      "list_upcoming_payments",
      "list_planned_items",
      "get_investments",
      "get_pillar3a",
      "list_tax_years",
      "get_tax_year",
      "list_recurring_payments",
      "create_bill",
      "update_bill",
      "allocate_payment",
      "run_auto_match",
      "list_match_suggestions",
      "list_payment_candidates",
    ]) {
      expect(amounts, tool).not.toContain(tool);
    }
    expect(amounts).toContain("list_transactions");
    expect(amounts).toContain("update_transaction");
    expect(amounts).not.toContain("create_category_rule");
    expect(amounts).not.toContain("apply_category_rules");

    const notes = await names("notes");
    expect(notes).not.toContain("update_transaction");
    expect(notes).not.toContain("create_bill");
    expect(notes).toContain("get_balances");

    const accountNumbers = await names("account_numbers");
    expect(accountNumbers).not.toContain("list_match_suggestions");
    expect(accountNumbers).not.toContain("run_auto_match");
    expect(accountNumbers).not.toContain("create_category_rule");
    expect(accountNumbers).toContain("list_payment_candidates");

    const counterparties = await names("counterparties");
    expect(counterparties).not.toContain("list_recurring_payments");
    expect(counterparties).not.toContain("apply_category_rules");
    expect(counterparties).toContain("get_forecast");
    const descriptions = await names("descriptions");
    expect(descriptions).not.toContain("list_recurring_payments");
    expect(descriptions).not.toContain("update_category_rule");
  });
});

describe("hidden fields: the external API leaks none of a hidden group", () => {
  useTestDB();

  const GETS = (w: LeakWorld) => [
    "/api/external/v1/me",
    "/api/external/v1/accounts",
    "/api/external/v1/categories",
    "/api/external/v1/bills",
    `/api/external/v1/bills/${w.bill.id}`,
    `/api/external/v1/bills/${w.bill.id}/links`,
    "/api/external/v1/transactions",
    "/api/external/v1/transactions?sort=date&order=asc",
    "/api/external/v1/transactions?q=Heliotrop",
    `/api/external/v1/transactions/${w.t1.id}`,
    `/api/external/v1/transactions/${w.t2.id}`,
    `/api/external/v1/transactions/${w.t1.id}/links`,
    "/api/external/v1/recurring-series",
    "/api/external/v1/payments/upcoming?days=60",
    "/api/external/v1/nothing-here",
  ];

  it("shows the seeded values to an unrestricted token (the control)", async () => {
    const w = await buildLeakWorld();
    const { token } = await seedToken(w.user.id, API_SCOPES);
    let all = "";
    for (const path of GETS(w))
      all += await (await callApi(token, path)).text();
    for (const group of HIDDEN_FIELDS) {
      for (const value of LEAK_VALUES[group]) {
        if (NEVER_RETURNED.has(value)) continue;
        // The REST shape has minor units only, no notes on payments, no budgets and no taxes.
        if (group === "amounts" && value.includes(".")) continue;
        if (NOT_IN_REST.has(value)) continue;
        expect(all, `the API never shows ${value}`).toContain(value);
      }
    }
  });

  for (const hidden of CONFIGS) {
    it(`hiding ${hidden.join(" + ")}: no endpoint answer contains it`, async () => {
      const w = await buildLeakWorld();
      const { token } = await seedToken(w.user.id, API_SCOPES, {
        hiddenFields: hidden,
      });
      let objects = 0;
      for (const path of GETS(w)) {
        const res = await callApi(token, path);
        const text = await res.text();
        expectNoLeak(path, text, hidden);
        if (res.status === 200) {
          const body = JSON.parse(text) as Record<string, unknown>;
          if (path.endsWith("/me")) {
            expect(
              (body.token as { hiddenFields: string[] }).hiddenFields,
            ).toEqual(HIDDEN_FIELDS.filter((g) => hidden.includes(g)));
          }
          expect(body.hidden, `${path} names what is hidden`).toEqual(
            HIDDEN_FIELDS.filter((g) => hidden.includes(g)),
          );
          objects++;
        }
      }
      expect(objects).toBeGreaterThan(5);
    });
  }

  it("answers 403 for what a hidden group makes impossible, and 200 for the rest", async () => {
    const w = await buildLeakWorld();
    const status = async (hidden: HiddenField[], path: string) =>
      (
        await callApi(
          (await seedToken(w.user.id, API_SCOPES, { hiddenFields: hidden }))
            .token,
          path,
        )
      ).status;
    expect(
      await status(["amounts"], "/api/external/v1/transactions?sort=amount"),
    ).toBe(403);
    expect(
      await status(
        ["amounts"],
        "/api/external/v1/transactions?sort=counterparty",
      ),
    ).toBe(200);
    expect(
      await status(
        ["counterparties"],
        "/api/external/v1/transactions?sort=counterparty",
      ),
    ).toBe(403);
    expect(
      await status(
        ["counterparties"],
        "/api/external/v1/transactions?sort=amount",
      ),
    ).toBe(200);
    expect(
      await status(
        ["counterparties", "descriptions"],
        "/api/external/v1/transactions?q=a",
      ),
    ).toBe(403);
    expect(
      await status(["descriptions"], "/api/external/v1/transactions?q=a"),
    ).toBe(200);
    expect(await status([...HIDDEN_FIELDS], "/api/external/v1/bills?q=a")).toBe(
      403,
    );
    // A permission that needs the hidden group is dropped from the grant: the endpoint says so.
    expect(
      await status(["amounts"], "/api/external/v1/payments/upcoming"),
    ).toBe(403);
    expect(await status(["amounts"], "/api/external/v1/recurring-series")).toBe(
      403,
    );
    expect(
      await status(["counterparties"], "/api/external/v1/recurring-series"),
    ).toBe(403);
    expect(await status(["notes"], "/api/external/v1/recurring-series")).toBe(
      200,
    );
    // A link's label is free text an app wrote: no links while anything is hidden.
    expect(
      await status(["notes"], `/api/external/v1/bills/${w.bill.id}/links`),
    ).toBe(403);
    expect(await status([], `/api/external/v1/bills/${w.bill.id}/links`)).toBe(
      200,
    );
  });
});

describe("hidden fields: every tool and endpoint has a rule", () => {
  it("has an entry in the redaction tables for every MCP tool, and none for a tool that is gone", () => {
    const names = TOOLS.map((t) => t.name).sort();
    expect(Object.keys(MCP_REDACTIONS).sort()).toEqual(names);
  });

  it("has an entry for every external API route and method", async () => {
    const modules = import.meta.glob(
      "/src/routes/api/external/v1/**/+server.ts",
    );
    const prefix = "/src/routes/api/external/v1";
    const expected: string[] = [];
    for (const [file, load] of Object.entries(modules)) {
      const path = file.slice(prefix.length, -"/+server.ts".length) || "/";
      const mod = (await load()) as Record<string, unknown>;
      for (const method of ["GET", "POST", "PUT", "PATCH", "DELETE"]) {
        if (method in mod) expected.push(`${method} ${path}`);
      }
      if ("fallback" in mod) expected.push(`GET ${path}`);
    }
    expect(Object.keys(API_REDACTIONS).sort()).toEqual(expected.sort());
  });
});
