import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import {
  budgetReport,
  createBudget,
  createCategory,
  spendingByCategory,
} from "$lib/server/categories";
import { paymentsCsv } from "$lib/server/export/payments";
import {
  listAllTransactions,
  parsePaymentsQuery,
  paymentTotals,
} from "$lib/server/ledger/payments";
import { yearReview } from "$lib/server/review";
import { createTestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import { EXAMPLE_IBAN_OTHER } from "$lib/testing/fixtures/bill-identifiers";
import { seedAccount, seedImportedTransaction } from "$lib/testing/ledger";
import {
  changeQuery,
  monthRange,
  nodeQuery,
  paymentsQuery,
  yearToMonthRange,
} from "./payment-links";

const parsed = (query: string) =>
  parsePaymentsQuery(new URLSearchParams(query));

describe("links into the payments list", () => {
  it("gives the whole month", () => {
    expect(monthRange("2026-02")).toEqual({
      from: "2026-02-01",
      to: "2026-02-28",
    });
    expect(monthRange("2024-02").to).toBe("2024-02-29");
    expect(monthRange("2026-12").to).toBe("2026-12-31");
  });

  it("gives the year up to a month", () => {
    expect(yearToMonthRange("2024-02")).toEqual({
      from: "2024-01-01",
      to: "2024-02-29",
    });
  });

  it("is read back as the same filter", () => {
    const period = monthRange("2026-03");
    const category = parsed(
      paymentsQuery({
        categoryId: "c1",
        currency: "CHF",
        direct: true,
        ...period,
      }),
    );
    expect(category.errors).toEqual({});
    expect(category.filters).toEqual({
      categoryId: "c1",
      currency: "CHF",
      direct: true,
      transfers: false,
      ...period,
    });
    // The uncategorized list leaves transfers out already.
    const none = parsed(
      paymentsQuery({
        categoryId: null,
        currency: null,
        direction: "out",
        ...period,
      }),
    );
    expect(none.errors).toEqual({});
    expect(none.filters).toEqual({
      uncategorized: true,
      direction: "out",
      ...period,
    });
  });
});

const TODAY = "2026-10-15";

const category = (
  userId: string,
  name: string,
  over: { kind?: "expense" | "income"; parentId?: string } = {},
) =>
  createCategory(userId, {
    name,
    kind: over.kind ?? "expense",
    parentId: over.parentId ?? null,
    color: null,
    icon: null,
  });

/**
 * March 2026 in two currencies: a category with a subcategory, a refund, a
 * transfer between own accounts filed under the category, payments without a
 * category, and the year before to compare with.
 */
async function world() {
  const u = await createTestUser();
  const daily = await seedAccount(u.id, { name: "Daily" });
  const abroad = await seedAccount(u.id, { name: "Abroad", currency: "EUR" });
  await seedAccount(u.id, { name: "Buffer", iban: EXAMPLE_IBAN_OTHER });
  const food = await category(u.id, "Food");
  const snacks = await category(u.id, "Snacks", { parentId: food.id });
  const gone = await category(u.id, "Gone");
  const salary = await category(u.id, "Salary", { kind: "income" });
  const tx = (
    accountId: string,
    amount: number,
    over: Parameters<typeof seedImportedTransaction>[2] = {},
  ) =>
    seedImportedTransaction(u.id, accountId, {
      amount: minor(amount),
      currency: accountId === abroad.id ? "EUR" : "CHF",
      bookingDate: "2026-03-10",
      ...over,
    });
  await tx(daily.id, -1000, { categoryId: food.id });
  await tx(daily.id, -500, { categoryId: snacks.id });
  await tx(daily.id, 200, { categoryId: food.id });
  await tx(daily.id, -9000, {
    categoryId: food.id,
    counterpartyIban: EXAMPLE_IBAN_OTHER,
  });
  await tx(abroad.id, -700, { categoryId: food.id });
  await tx(daily.id, 5000, { categoryId: salary.id });
  await tx(daily.id, 100);
  await tx(daily.id, -50);
  await tx(abroad.id, -60);
  await tx(daily.id, -30, { counterpartyIban: EXAMPLE_IBAN_OTHER });
  // Booked ahead: in December's month view, not in the year so far.
  await tx(daily.id, -111, { categoryId: food.id, bookingDate: "2026-12-01" });
  await tx(daily.id, -300, { categoryId: food.id, bookingDate: "2025-03-10" });
  await tx(daily.id, -40, { categoryId: gone.id, bookingDate: "2025-03-10" });
  return { u, food, snacks, gone, salary };
}

/** What the linked list shows adds up to, checked against its totals and export. */
async function listed(userId: string, query: string) {
  const { filters, errors } = parsed(query);
  expect(errors).toEqual({});
  const totals = await paymentTotals(userId, filters);
  expect(totals.length).toBeLessThanOrEqual(1);
  const page = await listAllTransactions(userId, { filters });
  const sum = page.items.reduce((s, t) => s + t.amount, 0);
  expect(page.total).toBe(totals[0]?.count ?? 0);
  expect(sum).toBe((totals[0]?.inflow ?? 0) + (totals[0]?.outflow ?? 0));
  const csv = await paymentsCsv(userId, new URLSearchParams(query));
  expect(csv.trim().split("\r\n")).toHaveLength(page.total + 1);
  return sum;
}

describe("a row and its link show the same payments", () => {
  useTestDB();

  it("the dashboard's spending by category", async () => {
    const { u } = await world();
    const { currencies } = await spendingByCategory(u.id, "2026-03");
    const shown: [string, number][] = [];
    for (const c of currencies) {
      for (const item of c.items) {
        const query = paymentsQuery({
          categoryId: item.categoryId,
          currency: c.currency,
          ...monthRange("2026-03"),
        });
        expect(await listed(u.id, query)).toBe(-item.spent);
        shown.push([c.currency, item.spent]);
      }
    }
    expect(shown).toEqual([
      ["CHF", 1300],
      ["EUR", 700],
    ]);
  });

  it("the rows of Budgets, with and without a budget", async () => {
    const { u, food } = await world();
    const check = async () => {
      const { currencies } = await budgetReport(u.id, "2026-03");
      const shown: number[] = [];
      for (const c of currencies) {
        for (const [rows, direct] of [
          [c.rows, false],
          [c.unbudgeted, true],
        ] as const) {
          for (const row of rows) {
            const query = paymentsQuery({
              categoryId: row.categoryId,
              currency: c.currency,
              direct,
              ...monthRange("2026-03"),
            });
            expect(await listed(u.id, query)).toBe(-row.spent);
            shown.push(row.spent);
          }
        }
      }
      return shown;
    };
    // The parent alone and its subcategory; then the parent's budget for both.
    expect(await check()).toEqual([800, 500, 700]);
    await createBudget(u.id, {
      categoryId: food.id,
      currency: "CHF",
      amount: minor(5000),
    });
    expect(await check()).toEqual([1300, 700]);
  });

  it("the year review's diagram", async () => {
    const { u } = await world();
    const review = await yearReview(u.id, { year: 2026, today: TODAY });
    const shown: string[] = [];
    for (const c of review.currencies) {
      for (const node of [...c.sankey.left, ...c.sankey.right]) {
        const query = nodeQuery(node, c.currency, review);
        if (query === null) continue;
        const out = node.column === 2;
        expect(await listed(u.id, query)).toBe(out ? -node.value : node.value);
        shown.push(`${c.currency} ${node.label} ${node.value}`);
      }
    }
    expect(shown.sort()).toEqual([
      "CHF Food 1300",
      "CHF Salary 5000",
      "CHF Uncategorized 100",
      "CHF Uncategorized 50",
      "EUR Food 700",
      "EUR Uncategorized 60",
    ]);
  });

  it("the year review's differences from last year", async () => {
    const { u, gone } = await world();
    const review = await yearReview(u.id, { year: 2026, today: TODAY });
    const c = review.currencies.find((c) => c.currency === "CHF")!;
    for (const change of c.changes) {
      const query = changeQuery(change, c.currency, review);
      // Nothing this year: there is no list to lead to.
      if (change.amount === 0) {
        expect(query).toBeNull();
        continue;
      }
      const out = change.side === "expense";
      expect(await listed(u.id, query!)).toBe(
        out ? -change.amount : change.amount,
      );
    }
    expect(c.changes.find((x) => x.categoryId === gone.id)?.amount).toBe(0);
  });
});
