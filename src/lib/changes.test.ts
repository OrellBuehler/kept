import { describe, expect, it } from "vitest";
import { readFileSync } from "node:fs";
import { minor } from "$lib/money";
import {
  ACTION_LABELS,
  actionLabel,
  actorText,
  currencyOf,
  diffRows,
  ENTITY_LABELS,
  fieldLabel,
  formatChangeValue,
  formatSummary,
  humanize,
  revertEffect,
  whoText,
  type FormatContext,
} from "./changes";

/** The actions the server records, from its own list. */
const ACTIONS = [
  ...readFileSync("server/internal/audit/actions.go", "utf8").matchAll(
    /^\t\{"([a-z0-9_]+\.[a-z_]+)", /gm,
  ),
].map((m) => m[1]!);

const ctx: FormatContext = {
  refs: {
    categories: { c1: "Groceries" },
    accounts: { a1: { name: "Everyday", currency: "CHF" } },
    bills: { b1: { name: "Example Creditor", currency: "EUR" } },
    institutions: {},
    securities: { s1: "Example World ETF" },
    portfolios: { p1: "Portfolio A" },
    transactions: {
      t1: {
        name: "Example Shop",
        bookingDate: "2026-11-22",
        currency: "CHF",
      },
    },
  },
  amount: (v, c) => `${c} ${(v / 100).toFixed(2)}`,
  quantity: (v) => `qty:${v / 100_000_000}`,
  date: (iso) => `date:${iso}`,
  dateTime: (ms) => `at:${ms}`,
  iban: (i) => (i === "hidden" ? null : `iban:${i}`),
};

describe("labels", () => {
  it("has a label for every action of the audit log and none for unknown ones", () => {
    expect(Object.keys(ACTION_LABELS).sort()).toEqual(ACTIONS.toSorted());
    for (const label of Object.values(ACTION_LABELS)) {
      expect(label.length).toBeGreaterThan(3);
    }
  });

  it("has a label for every entity type", () => {
    const types = new Set(ACTIONS.map((a) => a.split(".")[0]));
    expect([...types].filter((t) => !ENTITY_LABELS[t!])).toEqual([]);
  });

  it("falls back to something readable", () => {
    expect(actionLabel("thing.explode")).toBe("thing.explode");
    expect(fieldLabel("someNewField")).toBe("Some new field");
    expect(humanize("auto_match")).toBe("Auto match");
  });

  it("names the actor", () => {
    expect(actorText({ kind: "web", label: null })).toBe("You (web)");
    expect(actorText({ kind: "mcp", label: "Desk" })).toBe(
      "Assistant (MCP): Desk",
    );
    expect(actorText({ kind: "system", label: null })).toBe("System");
    const actor = { kind: "web", label: null };
    expect(whoText({ action: "session.create", actor })).toBe("You (web)");
    expect(whoText({ action: "session.refuse", actor })).toBe("Someone (web)");
  });

  it("describes what a revert does for each kind of change", () => {
    expect(revertEffect("bill.create", "Bill")).toMatch(/deleted again/);
    expect(revertEffect("bill.delete", "Bill")).toMatch(/restored/);
    expect(revertEffect("bill.update", "Bill")).toMatch(/set back/);
    expect(revertEffect("allocation.auto_match", "Bill payment")).toMatch(
      /deleted again/,
    );
  });
});

describe("formatChangeValue", () => {
  const f = (field: string, v: unknown, currency: string | null = "CHF") =>
    formatChangeValue(field, v, ctx, currency);

  it("formats amounts from minor units with the currency, negative included", () => {
    expect(f("amount", minor(-1250))).toBe("CHF -12.50");
    expect(f("openingBalance", 100000, "EUR")).toBe("EUR 1000.00");
    expect(f("amount", 500, null)).toBe("500 (minor units)");
  });

  it("formats dates, instants, booleans, empty values and shares", () => {
    expect(f("dueDate", "2026-03-01")).toBe("date:2026-03-01");
    expect(f("createdAt", 1000)).toBe("at:1000");
    expect(f("archived", false)).toBe("No");
    expect(f("note", null)).toBe("–");
    expect(f("note", "")).toBe("–");
    expect(f("shareBps", 5000)).toBe("50%");
  });

  it("resolves ids to names and marks deleted records", () => {
    expect(f("categoryId", "c1")).toBe("Groceries");
    expect(f("categoryId", "gone")).toBe("Deleted category");
    expect(f("expectedAccountId", "a1")).toBe("Everyday");
    expect(f("billId", "b1")).toBe("Example Creditor");
  });

  it("respects hidden IBANs and shows enums as words", () => {
    expect(f("creditorIban", "CH93")).toBe("iban:CH93");
    expect(f("creditorIban", "hidden")).toBe("Hidden");
    expect(f("referenceType", "scor_ref")).toBe("Scor ref");
  });

  it("shows stored words and ids in plain language", () => {
    expect(f("origin", "user")).toBe("By hand");
    expect(f("origin", "auto")).toBe("Automatically");
    expect(f("referenceType", "QRR")).toBe("QR reference");
    expect(f("referenceType", "NON")).toBe("None");
    expect(f("amountSign", "expense")).toBe("Money out");
    expect(f("type", "credit_card")).toBe("Credit card");
    expect(f("kind", "expense")).toBe("Spending");
    expect(f("deductionType", "medical")).toBe("Medical and health costs");
    expect(f("locale", "de-CH")).toBe("Deutsch (Schweiz)");
    expect(f("ibanDisplay", "masked")).toBe("Start and last 4 characters");
    expect(f("icon", "shopping-cart")).toBe("Shopping cart");
    expect(f("documentId", "0f8b1c1e-made-up")).toBe("Attached");
    expect(f("extraction", { source: "qr" })).toBe("Read from the document");
  });

  it("formats the booking date of a referenced payment", () => {
    expect(f("transactionId", "t1")).toBe("Example Shop, date:2026-11-22");
  });

  it("shows long lists as counts and keeps unknown shapes", () => {
    expect(f("transactionIds", { count: 120, truncated: true })).toBe(
      "120 items",
    );
    expect(f("transactionIds", { count: 1, truncated: true })).toBe("1 item");
    expect(f("tags", ["a", "b"])).toBe("a, b");
    expect(f("extra", { x: 1 })).toBe('{"x":1}');
    expect(f("whatever", 7)).toBe("7");
  });
});

describe("formatSummary", () => {
  it("formats the date of a payment without a name", () => {
    expect(formatSummary("Payment of 2026-11-22", ctx)).toBe(
      "Payment of date:2026-11-22",
    );
  });

  it("says payments, not transactions", () => {
    expect(formatSummary("Uncategorized 1 transaction", ctx)).toBe(
      "1 payment left without a category",
    );
    expect(formatSummary("Uncategorized 3 transactions", ctx)).toBe(
      "3 payments left without a category",
    );
    expect(formatSummary("Categorized 1 transaction", ctx)).toBe(
      "1 payment categorized",
    );
    expect(formatSummary("Categorized 3 transactions", ctx)).toBe(
      "3 payments categorized",
    );
  });

  it("leaves names alone, also ones that contain a date", () => {
    expect(formatSummary("Example Creditor 2026-11-22", ctx)).toBe(
      "Example Creditor 2026-11-22",
    );
  });
});

describe("diffRows", () => {
  it("takes the currency from the entry or what it points at", () => {
    expect(
      currencyOf([{ currency: "USD" }], { type: "budget", id: "x" }, ctx.refs),
    ).toBe("USD");
    expect(
      currencyOf([{ billId: "b1" }], { type: "allocation", id: "x" }, ctx.refs),
    ).toBe("EUR");
    expect(currencyOf([null], { type: "account", id: "a1" }, ctx.refs)).toBe(
      "CHF",
    );
    expect(
      currencyOf([null], { type: "tax_year", id: "t" }, ctx.refs),
    ).toBeNull();
  });

  it("lists every field of an update with before and after, unknown ones included", () => {
    const rows = diffRows(
      {
        entityType: "bill",
        entityId: "b1",
        before: { amount: 1000, dueDate: null, brandNew: "x" },
        after: { amount: 2000, dueDate: "2026-04-01", brandNew: "y" },
      },
      ctx,
    );
    expect(rows).toEqual([
      {
        field: "amount",
        label: "Amount",
        before: "EUR 10.00",
        after: "EUR 20.00",
      },
      {
        field: "dueDate",
        label: "Due date",
        before: "–",
        after: "date:2026-04-01",
      },
      { field: "brandNew", label: "Brand new", before: "x", after: "y" },
    ]);
  });

  it("leaves out internal fields and never prints lists of ids", () => {
    const rows = diffRows(
      {
        entityType: "category",
        entityId: "c1",
        before: {
          name: "A",
          seq: 1797900323170000,
          childIds: ["0f8b1c1e-made-up"],
          byCategory: { c1: ["t1"] },
        },
        after: null,
      },
      ctx,
    );
    expect(rows.map((r) => [r.label, r.before])).toEqual([
      ["Name", "A"],
      ["Subcategories", "1 item"],
    ]);
  });

  it("shows only the after of a create and only the before of a delete", () => {
    const create = diffRows(
      {
        entityType: "category",
        entityId: "c1",
        before: null,
        after: { name: "A" },
      },
      ctx,
    );
    expect(create).toEqual([
      { field: "name", label: "Name", before: null, after: "A" },
    ]);
    const del = diffRows(
      {
        entityType: "category",
        entityId: "c1",
        before: { name: "A" },
        after: null,
      },
      ctx,
    );
    expect(del).toEqual([
      { field: "name", label: "Name", before: "A", after: null },
    ]);
  });
});

describe("investments and pillar 3a entries", () => {
  it("formats quantities, returns and the names of securities and portfolios", () => {
    expect(formatChangeValue("quantity", 250_000_000, ctx, "CHF")).toBe(
      "qty:2.5",
    );
    expect(formatChangeValue("price", 10_000_000_000, ctx, "CHF")).toBe(
      "qty:100",
    );
    expect(formatChangeValue("fees", 250, ctx, "CHF")).toBe("CHF 2.50");
    expect(formatChangeValue("gainBps", -425, ctx, "CHF")).toBe("-4.25%");
    expect(formatChangeValue("securityId", "s1", ctx, null)).toBe(
      "Example World ETF",
    );
    expect(formatChangeValue("portfolioId", "p1", ctx, null)).toBe(
      "Portfolio A",
    );
    expect(formatChangeValue("portfolioId", "gone", ctx, null)).toBe(
      "Deleted portfolio",
    );
  });

  it("shows the stored words", () => {
    expect(formatChangeValue("side", "sell", ctx, null)).toBe("Sell");
    expect(formatChangeValue("kind", "etf", ctx, null)).toBe("ETF");
    expect(formatChangeValue("kind", "buy_in", ctx, null)).toBe("Buy-in");
    expect(formatChangeValue("closeReason", "age", ctx, null)).toBe(
      "Retirement (age benefit)",
    );
    expect(formatChangeValue("deduction", "none", ctx, null)).toBe(
      "No deduction",
    );
    expect(formatChangeValue("gapYears", [2024, 2025], ctx, null)).toBe(
      "2024, 2025",
    );
  });

  it("reads pillar 3a amounts as francs", () => {
    for (const type of ["portfolio_value", "pillar3a_contribution"]) {
      expect(currencyOf([{ amount: 100 }], { type, id: "x" }, ctx.refs)).toBe(
        "CHF",
      );
    }
  });

  it("lists what an edit kept for context only when it changed", () => {
    const edit = (accountId: string) =>
      diffRows(
        {
          entityType: "trade",
          entityId: "x",
          before: { accountId: "a1", amount: 100 },
          after: { accountId, amount: 250 },
        },
        ctx,
      ).map((r) => r.field);
    expect(edit("a1")).toEqual(["amount"]);
    expect(edit("gone")).toEqual(["accountId", "amount"]);
  });

  it("formats the date after a name", () => {
    expect(formatSummary("Portfolio A, 2026-11-22", ctx)).toBe(
      "Portfolio A, date:2026-11-22",
    );
  });

  it("says what undoing the details of a payment does", () => {
    expect(
      revertEffect("pillar3a_contribution.annotate", "3a contribution"),
    ).toMatch(/payment stays/);
    expect(revertEffect("portfolio.close", "Portfolio")).toMatch(/set back/);
  });
});

describe("pension entries", () => {
  it("formats amounts, the interest and the early values in francs", () => {
    const f = (field: string, v: unknown) =>
      formatChangeValue(field, v, ctx, "CHF");
    expect(f("savings", 100)).toBe("CHF 1.00");
    expect(f("interestBps", 125)).toBe("1.25%");
    expect(f("ahvSource", "estimate")).toBe("Estimated");
    expect(f("birthMonth", "1985-04")).toBe("1985-04");
    expect(
      f("early", [
        { age: 60, capital: 200, yearlyPension: 100 },
        { age: 63, capital: 300, yearlyPension: null },
      ]),
    ).toBe("At 60: CHF 2.00, CHF 1.00 a year; At 63: CHF 3.00");
    expect(f("early", [])).toBe("–");
    for (const type of ["pension_certificate", "pension_profile"]) {
      expect(currencyOf([{ savings: 100 }], { type, id: "x" }, ctx.refs)).toBe(
        "CHF",
      );
    }
  });

  it("says that undoing a new certificate leaves the balance", () => {
    expect(
      revertEffect("pension_certificate.create", "Pension certificate"),
    ).toMatch(/balance it recorded stays/);
    expect(
      revertEffect("pension_certificate.delete", "Pension certificate"),
    ).toMatch(/restored/);
  });
});

describe("parts of a split payment", () => {
  it("names each part with its amount", () => {
    const parts = [
      { categoryId: "c1", amount: -3000, note: "Soap" },
      { categoryId: null, amount: -100, note: null },
    ];
    expect(formatChangeValue("parts", parts, ctx, "CHF")).toBe(
      "Groceries CHF 30.00 (Soap); No category CHF 1.00",
    );
    expect(formatChangeValue("parts", [], ctx, "CHF")).toBe("–");
  });
});

describe("payment files", () => {
  it("lists the bills and their amounts", () => {
    expect(
      formatChangeValue(
        "items",
        [
          { billId: "b1", amount: 1250, currency: "EUR" },
          { billId: "gone", amount: 100, currency: "CHF" },
        ],
        ctx,
        null,
      ),
    ).toBe("Example Creditor EUR 12.50; Deleted bill CHF 1.00");
  });
});
