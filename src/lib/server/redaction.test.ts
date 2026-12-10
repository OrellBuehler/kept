import { describe, expect, it } from "vitest";
import { HIDDEN_FIELDS } from "$lib/api-tokens";
import {
  API_REDACTIONS,
  HiddenFieldError,
  MCP_REDACTIONS,
  hiddenOf,
  hides,
  listedFields,
  redactResult,
} from "./redaction";

const payment = {
  id: "p1",
  amount: "-12.50",
  currency: "CHF",
  counterpartyName: "Shop",
  description: "text",
  note: "mine",
  categoryId: null,
};

describe("redactResult", () => {
  it("returns the answer untouched, without a hint, when nothing is hidden", () => {
    const answer = { items: [payment], nextCursor: null };
    expect(redactResult(MCP_REDACTIONS, "list_transactions", answer, [])).toBe(
      answer,
    );
  });

  it("omits the keys of the hidden groups and names the groups, keeping everything else", () => {
    const out = redactResult(
      MCP_REDACTIONS,
      "list_transactions",
      { items: [payment, { ...payment, id: "p2" }], nextCursor: "c" },
      ["amounts", "notes"],
    ) as { items: Record<string, unknown>[]; hidden: string[] };
    expect(out.hidden).toEqual(["amounts", "notes"]);
    for (const item of out.items) {
      expect(item).not.toHaveProperty("amount");
      expect(item).not.toHaveProperty("note");
      expect(item).toHaveProperty("counterpartyName", "Shop");
      expect(item).toHaveProperty("currency", "CHF");
    }
    expect(out.items.map((i) => i.id)).toEqual(["p1", "p2"]);
    expect(out).toHaveProperty("nextCursor", "c");
  });

  it("omits rather than nulls: the key is gone, even when the value was null", () => {
    const out = redactResult(
      MCP_REDACTIONS,
      "get_transaction",
      { ...payment, note: null, description: null },
      ["notes", "descriptions"],
    );
    expect(Object.keys(out as object)).not.toContain("note");
    expect(Object.keys(out as object)).not.toContain("description");
  });

  it("does not touch its input", () => {
    const answer = { items: [payment], nextCursor: null };
    redactResult(MCP_REDACTIONS, "list_transactions", answer, [
      ...HIDDEN_FIELDS,
    ]);
    expect(answer.items[0]).toEqual(payment);
    expect(answer).not.toHaveProperty("hidden");
  });

  it("walks nested lists and objects", () => {
    const out = redactResult(
      MCP_REDACTIONS,
      "get_bill",
      {
        id: "b",
        creditorName: "Creditor",
        amount: "5.00",
        allocations: [
          { allocationId: "a", amount: "5.00", counterpartyName: "Creditor" },
        ],
      },
      ["amounts", "counterparties"],
    ) as Record<string, unknown>;
    expect(JSON.stringify(out)).not.toContain("5.00");
    expect(JSON.stringify(out)).not.toContain("Creditor");
    expect(out).toHaveProperty("allocations", [{ allocationId: "a" }]);
  });

  it("decides a label by where it comes from: a bill's by its creditor, a planned item's by the owner's text", () => {
    const answer = {
      items: [
        { source: "bill", label: "Creditor", amount: "1.00" },
        { source: "planned", label: "Holiday", amount: "2.00" },
      ],
    };
    const labels = (hidden: Parameters<typeof redactResult>[3]) =>
      (
        redactResult(
          MCP_REDACTIONS,
          "list_upcoming_payments",
          answer,
          hidden,
        ) as {
          items: { label?: string }[];
        }
      ).items.map((i) => i.label);
    expect(labels(["counterparties"])).toEqual([undefined, "Holiday"]);
    expect(labels(["account_numbers"])).toEqual([undefined, "Holiday"]);
    expect(labels(["notes"])).toEqual(["Creditor", undefined]);
    expect(labels(["descriptions"])).toEqual(["Creditor", "Holiday"]);
  });

  it("withholds a change-log summary only where it names someone", () => {
    const answer = {
      items: [
        { entityType: "bill", summary: "Creditor" },
        { entityType: "category", summary: "Food" },
      ],
    };
    const out = redactResult(MCP_REDACTIONS, "list_changes", answer, [
      "counterparties",
    ]) as { items: { summary?: string }[] };
    expect(out.items.map((i) => i.summary)).toEqual([undefined, "Food"]);
  });

  it("refuses an operation that has no rule, rather than passing it through", () => {
    expect(() =>
      redactResult(MCP_REDACTIONS, "a_new_tool", { x: 1 }, ["notes"]),
    ).toThrow(HiddenFieldError);
    expect(() =>
      redactResult(API_REDACTIONS, "GET /new", { x: 1 }, ["notes"]),
    ).toThrow(HiddenFieldError);
    // Nothing hidden: nothing to know.
    expect(redactResult(MCP_REDACTIONS, "a_new_tool", { x: 1 }, [])).toEqual({
      x: 1,
    });
  });

  it("leaves a non-object answer without a hint", () => {
    expect(
      redactResult({ list: [] }, "list", [{ amount: 1 }], ["amounts"]),
    ).toEqual([{ amount: 1 }]);
  });
});

describe("the tables", () => {
  it("only name known groups, and every group is used by some rule", () => {
    const used = new Set<string>();
    for (const table of [MCP_REDACTIONS, API_REDACTIONS]) {
      for (const { groups } of listedFields(table)) {
        for (const g of groups) {
          expect(HIDDEN_FIELDS).toContain(g);
          used.add(g);
        }
      }
    }
    expect([...used].sort()).toEqual([...HIDDEN_FIELDS].sort());
  });

  it("hide the same fields on both surfaces: what the REST API calls a field, the MCP tool omits too", () => {
    const rest = (id: string) =>
      listedFields(API_REDACTIONS)
        .filter((r) => r.id === id)
        .map((r) => `${r.path}:${r.groups.join()}`)
        .sort();
    const mcp = (id: string) =>
      listedFields(MCP_REDACTIONS)
        .filter((r) => r.id === id)
        .map((r) => `${r.path}:${r.groups.join()}`);
    for (const path of rest("GET /transactions")) {
      expect(mcp("list_transactions")).toContain(path);
    }
    for (const path of rest("GET /bills")) {
      expect(mcp("list_bills")).toContain(path);
    }
  });
});

describe("hiddenOf and hides", () => {
  it("read the groups off a visibility, in the fixed order", () => {
    const v = {
      categoryIds: null,
      accountIds: null,
      hiddenFields: ["notes", "amounts"] as const,
    };
    expect(hiddenOf(v)).toEqual(["amounts", "notes"]);
    expect(hides(v, "notes")).toBe(true);
    expect(hides(v, "descriptions")).toBe(false);
    expect(hiddenOf(undefined)).toEqual([]);
    expect(hides({ categoryIds: null, accountIds: null }, "notes")).toBe(false);
  });
});
