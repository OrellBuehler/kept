import { eq } from "drizzle-orm";
import { afterEach, describe, expect, it } from "vitest";
import type { ApiScope } from "$lib/api-tokens";
import { minor } from "$lib/money";
import { listChanges, revertChange } from "$lib/server/audit";
import {
  assignCategory,
  budgetReport,
  createBudget,
  createCategory,
  deleteCategory,
  listCategoriesWithCounts,
  spendingByCategory,
} from "$lib/server/categories";
import { getDB, transactions, transactionSplits } from "$lib/server/db";
import { paymentsCsv } from "$lib/server/export/payments";
import { apiAuthFailureLimiter } from "$lib/server/external-api/gate";
import { getImportImpacts } from "$lib/server/imports/history";
import { mcpTokenLimiter } from "$lib/server/mcp/gate";
import { yearReview } from "$lib/server/review/review";
import {
  deductionSummary,
  setCategoryDeduction,
} from "$lib/server/tax/deductions";
import { linkManually } from "$lib/server/transfers";
import { createTestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import { createTestEvent, outcome } from "$lib/testing/event";
import { callApi, seedToken } from "$lib/testing/external-api";
import {
  seedAccount,
  seedImport,
  seedImportedTransaction,
} from "$lib/testing/ledger";
import { callTool } from "$lib/testing/mcp";
import { actions } from "../../../routes/(app)/accounts/[id]/+page.server";
import { listAllTransactions, paymentTotals } from "./payments";
import { splitPartsSchema } from "./schemas";
import { setSplits } from "./set-splits";
import { categoryParts, shareParts } from "./splits";
import {
  createManualTransaction,
  deleteTransaction,
  getTransaction,
  updateTransaction,
} from "./transactions";

useTestDB();

afterEach(() => {
  mcpTokenLimiter.reset();
  apiAuthFailureLimiter.reset();
});

const category = (
  userId: string,
  name: string,
  over: { parentId?: string; kind?: "expense" | "income" } = {},
) =>
  createCategory(userId, {
    name,
    kind: over.kind ?? "expense",
    parentId: over.parentId ?? null,
    color: null,
    icon: null,
  });

const part = (
  categoryId: string,
  amount: number,
  note: string | null = null,
) => ({
  categoryId,
  amount: minor(amount),
  note,
});

/** One supermarket payment of 120.00, filed under groceries. */
async function world(shareBps = 10000) {
  const user = await createTestUser();
  const account = await seedAccount(user.id, { shareBps });
  const groceries = await category(user.id, "Groceries");
  const household = await category(user.id, "Household");
  const pharmacy = await category(user.id, "Pharmacy");
  const payment = await seedImportedTransaction(user.id, account.id, {
    bookingDate: "2026-03-10",
    amount: minor(-12000),
    counterpartyName: "Example Market",
    categoryId: groceries.id,
  });
  const split = () =>
    setSplits(user.id, payment.id, [
      part(household.id, 3000, "soap"),
      part(pharmacy.id, 1250),
    ]);
  const splitsOfPayment = async () =>
    (await getTransaction(user.id, payment.id)).splits;
  return {
    user,
    account,
    groceries,
    household,
    pharmacy,
    payment,
    split,
    splitsOfPayment,
  };
}

const latest = async (userId: string) =>
  (await listChanges(userId, { limit: 1 })).items[0]!;

const spentBy = async (userId: string, basis: "total" | "share" = "total") =>
  Object.fromEntries(
    (
      await spendingByCategory(userId, "2026-03", basis)
    ).currencies[0]!.items.map((i) => [i.name, i.spent]),
  );

describe("category parts", () => {
  it("puts the rest under the payment's own category", () => {
    expect(
      categoryParts({ amount: -1000, categoryId: "a" }, [
        { id: "s", categoryId: "b", amount: minor(-300) },
      ]),
    ).toEqual([
      { categoryId: "a", amount: -700, splitId: null },
      { categoryId: "b", amount: -300, splitId: "s" },
    ]);
    expect(categoryParts({ amount: 5, categoryId: null })).toEqual([
      { categoryId: null, amount: 5, splitId: null },
    ]);
  });

  it("keeps the sum of the shares equal to the share of the whole", () => {
    const shared = shareParts(
      categoryParts({ amount: -100, categoryId: "a" }, [
        { id: "s", categoryId: "b", amount: minor(-33) },
        { id: "t", categoryId: "c", amount: minor(-33) },
      ]),
      minor(-100),
      5000,
    );
    expect(shared.reduce((sum, p) => sum + p.amount, 0)).toBe(-50);
  });
});

describe("the parts form", () => {
  const parse = (
    partCategoryId: string[],
    partAmount: string[],
    partNote: string[] = [],
  ) =>
    splitPartsSchema("CHF").safeParse({
      partCategoryId,
      partAmount,
      partNote,
    });

  it("reads rows and skips blank ones", () => {
    expect(parse(["a", ""], ["30", ""], ["soap", ""]).data).toEqual([
      { categoryId: "a", amount: 3000, note: "soap" },
    ]);
  });

  it.each([
    [[""], ["3"], [], "partCategoryId"],
    [["a"], ["x"], [], "partAmount"],
    [["a"], ["-3"], [], "partAmount"],
    [["a"], ["0"], [], "partAmount"],
    [["a"], ["3"], ["x".repeat(101)], "partNote"],
    [Array(21).fill("a"), Array(21).fill("1"), [], "form"],
  ])("rejects %j %j", (ids, amounts, notes, field) => {
    const result = parse(ids, amounts, notes);
    expect(result.success).toBe(false);
    expect(result.error!.issues.map((i) => i.path[0])).toContain(field);
  });
});

describe("splitting a payment", () => {
  it("gives the parts the payment's sign and replaces them all", async () => {
    const w = await world();
    await w.split();
    expect(await w.splitsOfPayment()).toMatchObject([
      { categoryName: "Household", amount: -3000, note: "soap" },
      { categoryName: "Pharmacy", amount: -1250, note: null },
    ]);
    await setSplits(w.user.id, w.payment.id, [part(w.pharmacy.id, 500)]);
    expect(await w.splitsOfPayment()).toMatchObject([{ amount: -500 }]);
    await setSplits(w.user.id, w.payment.id, []);
    expect(await w.splitsOfPayment()).toEqual([]);
  });

  it("refuses parts that leave nothing, repeat a category or are too many", async () => {
    const w = await world();
    const refuse = (parts: ReturnType<typeof part>[], field: string) =>
      expect(setSplits(w.user.id, w.payment.id, parts)).rejects.toMatchObject({
        field,
      });
    await refuse([part(w.household.id, 12000)], "partAmount");
    await refuse([part(w.household.id, 0)], "partAmount");
    await refuse([part(w.groceries.id, 100)], "partCategoryId");
    await refuse(
      [part(w.household.id, 100), part(w.household.id, 100)],
      "partCategoryId",
    );
    await refuse(Array(21).fill(part(w.household.id, 1)), "form");
    expect(await w.splitsOfPayment()).toEqual([]);
  });

  it("keeps another user's payments and categories out", async () => {
    const w = await world();
    const other = await createTestUser();
    const theirs = await category(other.id, "Theirs");
    await expect(
      setSplits(other.id, w.payment.id, [part(theirs.id, 100)]),
    ).rejects.toMatchObject({ code: "not_found" });
    await expect(
      setSplits(w.user.id, w.payment.id, [part(theirs.id, 100)]),
    ).rejects.toMatchObject({ field: "partCategoryId" });
    await w.split();
    expect((await listAllTransactions(other.id)).items).toEqual([]);
    expect(
      await paymentTotals(other.id, { categoryId: w.household.id }),
    ).toEqual([]);
  });

  it("refuses a transfer between own accounts", async () => {
    const w = await world();
    const savings = await seedAccount(w.user.id, { name: "Savings" });
    const into = await seedImportedTransaction(w.user.id, savings.id, {
      bookingDate: "2026-03-10",
      amount: minor(12000),
    });
    await linkManually(w.user.id, w.payment.id, into.id);
    await expect(w.split()).rejects.toThrow(/cannot be split/);
  });

  it("may still be linked as a transfer and unsplit afterwards", async () => {
    const w = await world();
    await w.split();
    const savings = await seedAccount(w.user.id, { name: "Savings" });
    const into = await seedImportedTransaction(w.user.id, savings.id, {
      bookingDate: "2026-03-10",
      amount: minor(12000),
    });
    await linkManually(w.user.id, w.payment.id, into.id);
    await setSplits(w.user.id, w.payment.id, []);
    expect(await w.splitsOfPayment()).toEqual([]);
  });

  it("records one change that can be undone", async () => {
    const w = await world();
    await w.split();
    await setSplits(w.user.id, w.payment.id, [part(w.household.id, 100)]);
    const change = await latest(w.user.id);
    expect(change.action).toBe("transaction.split");
    await revertChange(w.user.id, change.id);
    expect(await w.splitsOfPayment()).toMatchObject([
      { amount: -3000, note: "soap" },
      { amount: -1250 },
    ]);
  });

  it("keeps the id of a part that stays in its category", async () => {
    const w = await world();
    await w.split();
    const before = await w.splitsOfPayment();
    await setSplits(w.user.id, w.payment.id, [
      part(w.pharmacy.id, 1250),
      part(w.household.id, 100),
    ]);
    expect((await w.splitsOfPayment()).map((s) => s.id)).toEqual([
      before[1]!.id,
      before[0]!.id,
    ]);
  });

  it("records nothing when nothing changed", async () => {
    const w = await world();
    await w.split();
    const before = (await latest(w.user.id)).id;
    await w.split();
    expect((await latest(w.user.id)).id).toBe(before);
  });

  it("does not undo over later changes or a deleted category", async () => {
    const w = await world();
    await w.split();
    const first = await latest(w.user.id);
    await setSplits(w.user.id, w.payment.id, []);
    const second = await latest(w.user.id);
    await expect(revertChange(w.user.id, first.id)).rejects.toThrow(/changed/);
    await deleteCategory(w.user.id, w.household.id);
    await expect(revertChange(w.user.id, second.id)).rejects.toThrow(
      /no longer exists/,
    );
  });
});

describe("a manual payment", () => {
  async function manual() {
    const w = await world();
    const input = {
      bookingDate: "2026-03-12",
      valueDate: null,
      amount: minor(-5000),
      counterpartyName: null,
      counterpartyIban: null,
      description: null,
      reference: null,
      note: null,
    };
    const created = await createManualTransaction(
      w.user.id,
      w.account.id,
      input,
      w.groceries.id,
    );
    await setSplits(w.user.id, created.id, [part(w.household.id, 2000)]);
    return { ...w, input, created };
  }

  it.each([-2000, -1000, 5000])(
    "cannot change to %i with a part of 20.00",
    async (amount) => {
      const w = await manual();
      await expect(
        updateTransaction(w.user.id, w.created.id, {
          ...w.input,
          amount: minor(amount),
        }),
      ).rejects.toMatchObject({
        field: "amount",
        message: "The parts add up to more than that. Change the parts first.",
      });
    },
  );

  it("can change while something is left, and keeps the parts in the delete entry", async () => {
    const w = await manual();
    await updateTransaction(w.user.id, w.created.id, {
      ...w.input,
      amount: minor(-2001),
    });
    await deleteTransaction(w.user.id, w.created.id);
    expect((await latest(w.user.id)).before).toMatchObject({
      parts: [{ categoryId: w.household.id, amount: -2000 }],
    });
    expect(await getDB().select().from(transactionSplits)).toEqual([]);
  });
});

describe("sums by category", () => {
  it("splits spending, budgets and the uncategorized count", async () => {
    const w = await world();
    await w.split();
    await createBudget(w.user.id, {
      categoryId: w.household.id,
      currency: "CHF",
      amount: minor(2000),
    });
    expect(await spentBy(w.user.id)).toEqual({
      Groceries: 7750,
      Household: 3000,
      Pharmacy: 1250,
    });
    const report = await budgetReport(w.user.id, "2026-03");
    expect(report.currencies[0]!.rows[0]).toMatchObject({
      spent: 3000,
      over: true,
    });
    expect(
      (await spendingByCategory(w.user.id, "2026-03")).uncategorizedCount,
    ).toBe(0);
    await assignCategory(w.user.id, w.payment.id, null);
    expect(
      (await spendingByCategory(w.user.id, "2026-03")).uncategorizedCount,
    ).toBe(1);
    expect(await spentBy(w.user.id)).toEqual({
      Household: 3000,
      Pharmacy: 1250,
    });
  });

  it("adds up to the share of the whole payment", async () => {
    const w = await world(3333);
    await w.split();
    const spent = await spentBy(w.user.id, "share");
    expect(Object.values(spent).reduce((a, b) => a + b, 0)).toBe(4000);
  });

  it("splits the year in review but counts the payment once", async () => {
    const w = await world();
    await w.split();
    const review = await yearReview(w.user.id, {
      year: 2026,
      today: "2026-12-25",
    });
    const chf = review.currencies[0]!;
    expect(chf.expenses).toBe(12000);
    expect(chf.counterparties).toEqual([
      { name: "Example Market", spent: 12000, count: 1 },
    ]);
    expect(chf.largestExpenses).toMatchObject([
      { amount: -12000, categoryName: "Groceries" },
    ]);
    expect(chf.months[2]!.expenses).toBe(12000);
  });

  it("gives each deductible part its own deduction line", async () => {
    const w = await world();
    await w.split();
    await setCategoryDeduction(w.user.id, w.pharmacy.id, "medical");
    await setCategoryDeduction(w.user.id, w.household.id, "donations");
    await setCategoryDeduction(w.user.id, w.groceries.id, "medical");
    const summary = await deductionSummary(w.user.id, 2026);
    const lines = summary.totals.flatMap((t) => t.lines);
    expect(new Set(lines.map((l) => l.key)).size).toBe(3);
    expect(lines.map((l) => l.key)).toContain(`tx:${w.payment.id}`);
    expect(summary.totals.map((t) => [t.type, t.total]).sort()).toEqual([
      ["donations", 3000],
      ["medical", 9000],
    ]);
  });

  it("finds a payment by a part and totals only that part", async () => {
    const w = await world();
    await w.split();
    const page = await listAllTransactions(w.user.id, {
      filters: { categoryId: w.household.id },
    });
    expect(page.items).toMatchObject([{ amount: -12000 }]);
    expect(page.items[0]!.splits).toHaveLength(2);
    const outflow = async (categoryId: string) =>
      (await paymentTotals(w.user.id, { categoryId }))[0]!.outflow;
    expect(await outflow(w.household.id)).toBe(-3000);
    expect(await outflow(w.groceries.id)).toBe(-7750);
    expect((await paymentTotals(w.user.id))[0]!.outflow).toBe(-12000);
  });

  it("finds a subcategory part under its parent", async () => {
    const w = await world();
    const soap = await category(w.user.id, "Soap", {
      parentId: w.household.id,
    });
    await setSplits(w.user.id, w.payment.id, [part(soap.id, 100)]);
    expect(
      (await paymentTotals(w.user.id, { categoryId: w.household.id }))[0]!
        .outflow,
    ).toBe(-100);
    expect(
      await paymentTotals(w.user.id, {
        categoryId: w.household.id,
        direct: true,
      }),
    ).toEqual([]);
  });

  it("counts an uncategorized rest or part alone", async () => {
    const w = await world();
    await w.split();
    await assignCategory(w.user.id, w.payment.id, null);
    const totals = async (uncategorized: boolean) =>
      (await paymentTotals(w.user.id, { uncategorized }))[0]!.outflow;
    expect(await totals(true)).toBe(-7750);
    expect(await totals(false)).toBe(-4250);
  });

  it("counts a payment once per category", async () => {
    const w = await world();
    await w.split();
    // The main category may later be changed to a part's: they add up.
    await assignCategory(w.user.id, w.payment.id, w.household.id);
    const counts = Object.fromEntries(
      (await listCategoriesWithCounts(w.user.id)).map((c) => [
        c.name,
        c.transactionCount,
      ]),
    );
    expect(counts).toEqual({ Groceries: 0, Household: 1, Pharmacy: 1 });
    expect(await spentBy(w.user.id)).toEqual({
      Household: 10750,
      Pharmacy: 1250,
    });
  });

  it("lists the parts in the CSV export", async () => {
    const w = await world();
    await w.split();
    const csv = await paymentsCsv(w.user.id, new URLSearchParams());
    expect(csv).toContain('"Category","Parts","Amount"');
    expect(csv).toContain('"Groceries","Household 30.00; Pharmacy 12.50"');
  });

  it("counts a payment filed only by its parts as categorized", async () => {
    const w = await world();
    const batch = await seedImport(w.user.id, w.account.id);
    await getDB()
      .update(transactions)
      .set({ importId: batch.id, categoryId: null })
      .where(eq(transactions.id, w.payment.id));
    await w.split();
    const categorized = async () =>
      (await getImportImpacts(w.user.id, [batch.id])).get(batch.id)!
        .categorized;
    expect(await categorized()).toBe(1);
    await getDB().update(transactionSplits).set({ categoryId: null });
    expect(await categorized()).toBe(0);
  });
});

describe("deleting a category", () => {
  it("leaves the part without a category and undo restores it", async () => {
    const w = await world();
    await w.split();
    await deleteCategory(w.user.id, w.household.id);
    expect((await w.splitsOfPayment())[0]!.categoryId).toBeNull();
    await revertChange(w.user.id, (await latest(w.user.id)).id);
    expect((await w.splitsOfPayment())[0]!.categoryId).toBe(w.household.id);
  });

  it("undo finds the part after its split was changed and brought back", async () => {
    const w = await world();
    await w.split();
    await deleteCategory(w.user.id, w.household.id);
    const deleted = await latest(w.user.id);
    await setSplits(w.user.id, w.payment.id, []);
    await revertChange(w.user.id, (await latest(w.user.id)).id);
    await revertChange(w.user.id, deleted.id);
    expect((await w.splitsOfPayment())[0]!.categoryId).toBe(w.household.id);
  });
});

describe("the setSplits action", () => {
  const run = (
    user: Awaited<ReturnType<typeof createTestUser>>,
    accountId: string,
    form: Record<string, string | string[]>,
  ) =>
    outcome(() =>
      actions.setSplits!(
        createTestEvent({ user, params: { id: accountId }, form }) as never,
      ),
    );

  it("saves repeated fields and reports the field at fault", async () => {
    const w = await world();
    const form = {
      transactionId: w.payment.id,
      partCategoryId: [w.household.id, w.pharmacy.id],
      partAmount: ["30", "12.50"],
      partNote: ["", ""],
    };
    expect(await run(w.user, w.account.id, form)).toMatchObject({
      value: { success: true, action: "setSplits" },
    });
    expect(await w.splitsOfPayment()).toHaveLength(2);
    expect(
      await run(w.user, w.account.id, {
        ...form,
        partAmount: ["100", "20"],
      }),
    ).toMatchObject({
      status: 400,
      data: { errors: { partAmount: [expect.any(String)] } },
    });
    const other = await createTestUser();
    expect(await run(other, w.account.id, form)).toMatchObject({
      type: "error",
      status: 404,
    });
  });
});

describe("restricted credentials", () => {
  const scopes: ApiScope[] = ["transactions:read"];

  async function tokens() {
    const w = await world();
    await w.split();
    const restricted = async (
      categoryIds: string[],
      hiddenFields?: ("amounts" | "notes")[],
    ) =>
      (await seedToken(w.user.id, scopes, { categoryIds, hiddenFields })).token;
    return { ...w, restricted };
  }

  it("shows only the parts of categories it may see", async () => {
    const w = await tokens();
    const token = await w.restricted([w.groceries.id, w.pharmacy.id]);
    const rest = await (
      await callApi(token, "/api/external/v1/transactions")
    ).json();
    expect(rest.items[0].splits).toEqual([
      { categoryId: w.pharmacy.id, amount: -1250 },
    ]);
    const mcp = await callTool(token, "get_transaction", {
      paymentId: w.payment.id,
    });
    expect(mcp.text).not.toContain(w.household.id);
    expect(mcp.text).not.toContain("soap");
  });

  it("does not match a filter on a part it may not see", async () => {
    const w = await tokens();
    const token = await w.restricted([w.groceries.id]);
    for (const query of [
      `categoryId=${w.household.id}`,
      "uncategorized=true",
    ]) {
      const body = await (
        await callApi(token, `/api/external/v1/transactions?${query}`)
      ).json();
      expect(body.items).toEqual([]);
    }
  });

  it("makes nothing visible through a part alone", async () => {
    const w = await tokens();
    const token = await w.restricted([w.household.id]);
    const body = await (
      await callApi(token, "/api/external/v1/transactions")
    ).json();
    expect(body.items).toEqual([]);
  });

  it("withholds hidden amounts and notes of parts", async () => {
    const w = await tokens();
    const token = await w.restricted(
      [w.groceries.id, w.household.id],
      ["amounts", "notes"],
    );
    const mcp = await callTool(token, "list_transactions");
    expect(mcp.data).toMatchObject({
      items: [{ splits: [{ categoryId: w.household.id }] }],
    });
    expect(mcp.text).not.toContain("soap");
    expect(mcp.text).not.toContain("30.00");
    const rest = await (
      await callApi(token, `/api/external/v1/transactions/${w.payment.id}`)
    ).json();
    expect(rest.splits).toEqual([{ categoryId: w.household.id }]);
  });
});
