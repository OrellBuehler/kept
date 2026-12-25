import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import { createCategory, spendingByCategory } from "$lib/server/categories";
import { createTestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import { EXAMPLE_IBAN_OTHER } from "$lib/testing/fixtures/bill-identifiers";
import {
  archiveAccountOn,
  seedAccount,
  seedImportedTransaction,
} from "$lib/testing/ledger";
import { linkManually } from "$lib/server/transfers";
import {
  listAllTransactions,
  listPaymentAccounts,
  paymentTotals,
  parsePaymentsQuery,
  type PaymentFilters,
} from "./payments";

const category = (userId: string, name: string, parentId: string | null) =>
  createCategory(userId, {
    name,
    kind: "expense",
    parentId,
    color: null,
    icon: null,
  });

/** A user with a current account, a savings account, a credit card, a yen account and an archived cash account. */
async function world() {
  const u = await createTestUser();
  const other = await createTestUser();
  const current = await seedAccount(u.id, { name: "Daily", type: "current" });
  const savings = await seedAccount(u.id, { name: "buffer", type: "savings" });
  const card = await seedAccount(u.id, { name: "Card", type: "credit_card" });
  const yen = await seedAccount(u.id, { name: "Tokyo", currency: "JPY" });
  const cash = await seedAccount(u.id, { name: "Wallet", type: "cash" });
  const food = await category(u.id, "Food", null);
  const groceries = await category(u.id, "Groceries", food.id);
  const rent = await category(u.id, "Rent", null);

  const tx = (
    accountId: string,
    over: Parameters<typeof seedImportedTransaction>[2],
  ) => seedImportedTransaction(u.id, accountId, over);
  const t1 = await tx(current.id, {
    bookingDate: "2026-03-10",
    amount: minor(-1250),
    counterpartyName: "Shop One",
    description: "weekly shop",
    categoryId: groceries.id,
  });
  const t2 = await tx(current.id, {
    bookingDate: "2026-03-11",
    amount: minor(200000),
    counterpartyName: "Example Employer",
    description: "salary",
  });
  const t3 = await tx(card.id, {
    bookingDate: "2026-03-12",
    amount: minor(-9900),
    counterpartyName: "Example Airline",
    description: "flight",
    categoryId: rent.id,
  });
  const t4 = await tx(savings.id, {
    bookingDate: "2026-03-12",
    amount: minor(500),
    counterpartyName: null,
    description: "interest",
  });
  const t5 = await tx(yen.id, {
    bookingDate: "2026-03-09",
    amount: minor(-1500),
    currency: "JPY",
    counterpartyName: "Noodle Bar",
    description: "lunch",
    categoryId: food.id,
  });
  const t6 = await tx(cash.id, {
    bookingDate: "2026-03-13",
    amount: minor(-2000),
    counterpartyName: "Kiosk",
    description: "snacks",
  });
  const otherAccount = await seedAccount(other.id, { name: "Foreign" });
  const foreign = await seedImportedTransaction(other.id, otherAccount.id, {
    bookingDate: "2026-03-14",
    amount: minor(-777),
    counterpartyName: "Foreign Shop",
    description: "foreign",
  });
  return {
    u,
    other,
    current,
    savings,
    card,
    yen,
    cash,
    food,
    groceries,
    rent,
    t1,
    t2,
    t3,
    t4,
    t5,
    t6,
    foreign,
    otherAccount,
  };
}

const zero = () => ({ count: 0, inflow: 0, outflow: 0 });

const ids = (rows: { id: string }[]) => rows.map((r) => r.id);

describe("listAllTransactions", () => {
  useTestDB();

  it("lists every account's payments newest first, and nobody else's", async () => {
    const w = await world();
    const page = await listAllTransactions(w.u.id);
    expect(ids(page.items)).toEqual(
      [w.t6, w.t4, w.t3, w.t2, w.t1, w.t5].map((t) => t.id),
    );
    expect(page).toMatchObject({ total: 6, page: 1, pageCount: 1 });
    expect(JSON.stringify(page)).not.toContain(w.foreign.id);
    expect(JSON.stringify(page)).not.toContain("Foreign");
    expect(ids((await listAllTransactions(w.other.id)).items)).toEqual([
      w.foreign.id,
    ]);
    const probe = await listAllTransactions(w.u.id, {
      filters: { accountIds: [w.otherAccount.id] },
    });
    expect(probe.items).toEqual([]);
    expect(
      await paymentTotals(w.u.id, { accountIds: [w.otherAccount.id] }),
    ).toEqual([]);
  });

  it("carries account name and type (credit card and cash included), category name, note and transfer fields", async () => {
    const w = await world();
    const rows = (await listAllTransactions(w.u.id)).items;
    const by = (id: string) => rows.find((r) => r.id === id)!;
    expect(by(w.t3.id)).toMatchObject({
      accountId: w.card.id,
      accountName: "Card",
      accountType: "credit_card",
      categoryId: w.rent.id,
      categoryName: "Rent",
      amount: -9900,
      currency: "CHF",
      counterpartyName: "Example Airline",
      description: "flight",
      note: null,
      mirrorOf: null,
      transfer: null,
    });
    expect(by(w.t6.id)).toMatchObject({
      accountType: "cash",
      categoryName: null,
    });
  });

  it("filters by accounts (several), category with its subcategories, uncategorized", async () => {
    const w = await world();
    const run = async (filters: PaymentFilters) =>
      ids((await listAllTransactions(w.u.id, { filters })).items);
    expect(await run({ accountIds: [w.card.id, w.cash.id] })).toEqual([
      w.t6.id,
      w.t3.id,
    ]);
    expect(await run({ accountIds: [] })).toEqual([]);
    expect(await run({ categoryId: w.food.id })).toEqual([w.t1.id, w.t5.id]);
    expect(await run({ categoryId: w.groceries.id })).toEqual([w.t1.id]);
    expect(await run({ categoryId: "missing" })).toEqual([]);
    expect(await run({ uncategorized: true })).toEqual([
      w.t6.id,
      w.t4.id,
      w.t2.id,
    ]);
    expect(await run({ uncategorized: false })).toEqual([
      w.t3.id,
      w.t1.id,
      w.t5.id,
    ]);
  });

  it("does not match another user's category id", async () => {
    const w = await world();
    const theirs = await category(w.other.id, "Theirs", null);
    await seedImportedTransaction(w.other.id, w.otherAccount.id, {
      categoryId: theirs.id,
    });
    const page = await listAllTransactions(w.u.id, {
      filters: { categoryId: theirs.id },
    });
    expect(page.items).toEqual([]);
  });

  it("filters by date, text and direction", async () => {
    const w = await world();
    const run = async (filters: PaymentFilters) =>
      ids((await listAllTransactions(w.u.id, { filters })).items);
    expect(await run({ from: "2026-03-12" })).toEqual([
      w.t6.id,
      w.t4.id,
      w.t3.id,
    ]);
    expect(await run({ to: "2026-03-10" })).toEqual([w.t1.id, w.t5.id]);
    expect(await run({ from: "2026-03-11", to: "2026-03-12" })).toEqual([
      w.t4.id,
      w.t3.id,
      w.t2.id,
    ]);
    expect(await run({ q: "SALARY" })).toEqual([w.t2.id]);
    expect(await run({ q: "airline" })).toEqual([w.t3.id]);
    expect(await run({ direction: "in" })).toEqual([w.t4.id, w.t2.id]);
    expect(await run({ direction: "out" })).toEqual([
      w.t6.id,
      w.t3.id,
      w.t1.id,
      w.t5.id,
    ]);
    expect(await run({ direction: "all" })).toHaveLength(6);
  });

  it("reads amount bounds in each payment's own currency", async () => {
    const w = await world();
    const run = async (filters: PaymentFilters) =>
      ids((await listAllTransactions(w.u.id, { filters })).items);
    // The bound "-20" is 20 francs and 20 yen: -1500 JPY is far below it.
    expect(await run({ minAmount: "-20" })).toEqual([
      w.t6.id,
      w.t4.id,
      w.t2.id,
      w.t1.id,
    ]);
    expect(await run({ maxAmount: "-20" })).toEqual([
      w.t6.id,
      w.t3.id,
      w.t5.id,
    ]);
    expect(await run({ minAmount: "-2000", maxAmount: "-1500" })).toEqual([
      w.t5.id,
    ]);
    expect(await run({ minAmount: "-20", maxAmount: "-12.5" })).toEqual([
      w.t6.id,
      w.t1.id,
    ]);
    expect(await run({ minAmount: "-12.50", maxAmount: "-12.50" })).toEqual([
      w.t1.id,
    ]);
    // A bound finer than the currency rounds inwards: yen has no decimals.
    expect(await run({ minAmount: "-1500.5", maxAmount: "-1499.5" })).toEqual([
      w.t5.id,
    ]);
    expect(await run({ minAmount: "1000", direction: "in" })).toEqual([
      w.t2.id,
    ]);
  });

  it("sorts by date both ways, ties broken by insertion order", async () => {
    const w = await world();
    const sorted = async (order: "asc" | "desc") =>
      ids((await listAllTransactions(w.u.id, { sort: "date", order })).items);
    // t3 and t4 share a booking date; t4 was inserted later.
    expect(await sorted("desc")).toEqual(
      [w.t6, w.t4, w.t3, w.t2, w.t1, w.t5].map((t) => t.id),
    );
    expect(await sorted("asc")).toEqual(
      [w.t5, w.t1, w.t2, w.t3, w.t4, w.t6].map((t) => t.id),
    );
  });

  it("sorts by amount, counterparty and account with a stable tie-break", async () => {
    const w = await world();
    const a = await seedImportedTransaction(w.u.id, w.current.id, {
      bookingDate: "2026-03-01",
      amount: minor(-1250),
      counterpartyName: "shop one",
    });
    const b = await seedImportedTransaction(w.u.id, w.current.id, {
      bookingDate: "2026-03-01",
      amount: minor(-1250),
      counterpartyName: "SHOP ONE",
    });
    const rows = async (
      sort: "amount" | "counterparty" | "account",
      order?: "asc" | "desc",
    ) => (await listAllTransactions(w.u.id, { sort, order })).items;

    // Equal amounts: newest booking date first, then the later insertion.
    expect(ids(await rows("amount", "asc"))).toEqual(
      [w.t3, w.t6, w.t5, w.t1, b, a, w.t4, w.t2].map((t) => t.id),
    );
    const desc = ids(await rows("amount", "desc"));
    expect(desc).toEqual(
      [w.t2, w.t4, w.t1, b, a, w.t5, w.t6, w.t3].map((t) => t.id),
    );
    expect(ids(await rows("amount"))).toEqual(desc);

    const names = (r: { counterpartyName: string | null }[]) =>
      r.map((x) => x.counterpartyName);
    expect(names(await rows("counterparty"))).toEqual([
      "Example Airline",
      "Example Employer",
      "Kiosk",
      "Noodle Bar",
      "Shop One",
      "SHOP ONE",
      "shop one",
      null,
    ]);
    // A payment without counterparty stays last in both directions.
    expect(names(await rows("counterparty", "desc"))).toEqual([
      "Shop One",
      "SHOP ONE",
      "shop one",
      "Noodle Bar",
      "Kiosk",
      "Example Employer",
      "Example Airline",
      null,
    ]);

    const accountNames = (r: { accountName: string }[]) =>
      r.map((x) => x.accountName);
    expect(accountNames(await rows("account"))).toEqual([
      "buffer",
      "Card",
      "Daily",
      "Daily",
      "Daily",
      "Daily",
      "Tokyo",
      "Wallet",
    ]);
    expect(ids(await rows("account")).slice(2, 6)).toEqual(
      [w.t2, w.t1, b, a].map((t) => t.id),
    );
    expect(accountNames(await rows("account", "desc"))[0]).toBe("Wallet");
  });

  it("pages without a gap or repeat under every sort, and clamps the page", async () => {
    const w = await world();
    for (const sort of ["date", "amount", "counterparty", "account"] as const) {
      for (const order of ["asc", "desc"] as const) {
        const whole = ids(
          (await listAllTransactions(w.u.id, { sort, order })).items,
        );
        const seen: string[] = [];
        for (let page = 1; page <= 3; page++) {
          const r = await listAllTransactions(w.u.id, {
            sort,
            order,
            page,
            pageSize: 2,
          });
          expect(r).toMatchObject({ total: 6, pageCount: 3, pageSize: 2 });
          seen.push(...ids(r.items));
        }
        expect(seen, `${sort} ${order}`).toEqual(whole);
      }
    }
    const clamped = await listAllTransactions(w.u.id, {
      page: 99,
      pageSize: 4,
    });
    expect(clamped.page).toBe(2);
    expect(clamped.items).toHaveLength(2);
  });

  it("totals money in and out per currency over the whole filtered set", async () => {
    const w = await world();
    expect(await paymentTotals(w.u.id)).toEqual([
      {
        currency: "CHF",
        count: 5,
        inflow: 200500,
        outflow: -13150,
        transfers: zero(),
      },
      {
        currency: "JPY",
        count: 1,
        inflow: 0,
        outflow: -1500,
        transfers: zero(),
      },
    ]);
    expect(
      await paymentTotals(w.u.id, { direction: "out", from: "2026-03-12" }),
    ).toEqual([
      {
        currency: "CHF",
        count: 2,
        inflow: 0,
        outflow: -11900,
        transfers: zero(),
      },
    ]);
    expect(await paymentTotals(w.other.id)).toEqual([
      {
        currency: "CHF",
        count: 1,
        inflow: 0,
        outflow: -777,
        transfers: zero(),
      },
    ]);
    // Totals ignore paging: page 2 of a small page size still totals everything.
    const page = await listAllTransactions(w.u.id, { pageSize: 1, page: 2 });
    expect(page.total).toBe(6);
  });

  it("lists archived accounts' payments and offers every account for the filter", async () => {
    const w = await world();
    await archiveAccountOn(w.u.id, w.cash.id, "2026-04-01");
    expect(ids((await listAllTransactions(w.u.id)).items)).toContain(w.t6.id);
    const accounts = await listPaymentAccounts(w.u.id);
    expect(accounts.map((a) => a.name).sort()).toEqual([
      "Card",
      "Daily",
      "Tokyo",
      "Wallet",
      "buffer",
    ]);
    expect(accounts.find((a) => a.name === "Wallet")).toMatchObject({
      archived: true,
      type: "cash",
    });
    expect((await listPaymentAccounts(w.other.id)).map((a) => a.name)).toEqual([
      "Foreign",
    ]);
  });
});

describe("parsePaymentsQuery", () => {
  const parse = (query: string) =>
    parsePaymentsQuery(new URLSearchParams(query));

  it("defaults to everything, newest first", () => {
    const r = parse("");
    expect(r).toMatchObject({
      filters: {},
      sort: "date",
      order: "desc",
      page: 1,
      pageSize: 50,
      days: 90,
      errors: {},
    });
    expect(r.raw).toEqual({
      account: [],
      category: "",
      uncategorized: false,
      from: "",
      to: "",
      q: "",
      min: "",
      max: "",
      atLeast: "",
      atMost: "",
      direction: "all",
      currency: "",
      direct: false,
      transfers: true,
    });
  });

  it("reads the parameters the links from other pages add", () => {
    const r = parse("category=c1&direct=true&currency=chf&transfers=false");
    expect(r.errors).toEqual({});
    expect(r.filters).toEqual({
      categoryId: "c1",
      direct: true,
      currency: "CHF",
      transfers: false,
    });
    expect(r.raw).toMatchObject({
      direct: true,
      currency: "CHF",
      transfers: false,
    });
    // Without a category `direct` says nothing, and transfers are in by default.
    expect(parse("direct=true&transfers=true").filters).toEqual({});
    const bad = parse(
      "category=c1&direct=maybe&currency=francs&transfers=some",
    );
    expect(Object.keys(bad.errors).sort()).toEqual([
      "currency",
      "direct",
      "transfers",
    ]);
    expect(bad.filters).toEqual({ categoryId: "c1" });
  });

  it("reads every parameter", () => {
    const r = parse(
      "account=a1&account=a2&account=a1&category=c1&from=2026-01-01&to=2026-02-01&q=%20shop%20&min=-10&max=5.5&direction=out&sort=amount&order=asc&page=3&pageSize=20&days=30",
    );
    expect(r.errors).toEqual({});
    expect(r.filters).toEqual({
      accountIds: ["a1", "a2"],
      categoryId: "c1",
      from: "2026-01-01",
      to: "2026-02-01",
      q: "shop",
      minAmount: "-10",
      maxAmount: "5.5",
      direction: "out",
    });
    expect(r).toMatchObject({
      sort: "amount",
      order: "asc",
      page: 3,
      pageSize: 20,
      days: 30,
    });
  });

  it("reads account as a comma-separated list too", () => {
    const r = parse("account=a1,a2&account=a3,a1");
    expect(r.errors).toEqual({});
    expect(r.filters.accountIds).toEqual(["a1", "a2", "a3"]);
  });

  it("uses the natural order of each sort when none is given", () => {
    expect(parse("sort=amount").order).toBe("desc");
    expect(parse("sort=counterparty").order).toBe("asc");
    expect(parse("sort=account").order).toBe("asc");
    expect(parse("sort=account&order=desc").order).toBe("desc");
  });

  it("ignores and reports invalid values, keeping the valid ones", () => {
    const r = parse(
      "from=yesterday&to=2026-02-30&min=abc&max=1.23456&direction=sideways&sort=colour&order=up&days=0&uncategorized=maybe&q=ok&page=2",
    );
    expect(Object.keys(r.errors).sort()).toEqual([
      "days",
      "direction",
      "from",
      "max",
      "min",
      "order",
      "sort",
      "to",
      "uncategorized",
    ]);
    expect(r.filters).toEqual({ q: "ok" });
    expect(r).toMatchObject({ sort: "date", order: "desc", days: 90, page: 2 });
    expect(r.raw.from).toBe("yesterday");
  });

  it("clamps paging and ignores uncategorized while a category is chosen", () => {
    expect(parse("pageSize=9999").pageSize).toBe(200);
    expect(parse("page=0").page).toBe(1);
    expect(parse("days=366").errors.days).toBeDefined();
    const r = parse("category=c1&uncategorized=true");
    expect(r.filters).toEqual({ categoryId: "c1" });
    expect(r.raw.uncategorized).toBe(false);
    expect(parse("uncategorized=1").filters.uncategorized).toBe(true);
  });
});

describe("the uncategorized payments", () => {
  useTestDB();

  async function transfers() {
    const u = await createTestUser();
    const daily = await seedAccount(u.id, { name: "Daily" });
    await seedAccount(u.id, { name: "Buffer", iban: EXAMPLE_IBAN_OTHER });
    const tx = async (
      amount: number,
      over: Parameters<typeof seedImportedTransaction>[2] = {},
    ) =>
      (
        await seedImportedTransaction(u.id, daily.id, {
          bookingDate: "2026-03-10",
          amount: minor(amount),
          ...over,
        })
      ).id;
    const shop = await tx(-1000);
    await tx(-50000, { counterpartyIban: EXAMPLE_IBAN_OTHER });
    const pay = await tx(2000);
    await tx(700, { counterpartyIban: EXAMPLE_IBAN_OTHER });
    const rent = await tx(-3000);
    return { u, shop, pay, rent };
  }

  it("leaves out transfers between own accounts, in the list, its pages and its totals", async () => {
    const { u, shop, pay, rent } = await transfers();
    const filters = { uncategorized: true };
    const all = await listAllTransactions(u.id, { filters });
    expect(all.items.map((t) => t.id)).toEqual([rent, pay, shop]);
    expect(all).toMatchObject({ total: 3, pageCount: 1 });
    const second = await listAllTransactions(u.id, {
      filters,
      pageSize: 2,
      page: 2,
    });
    expect(second.items.map((t) => t.id)).toEqual([shop]);
    expect(second).toMatchObject({ total: 3, page: 2, pageCount: 2 });
    const byAmount = await listAllTransactions(u.id, {
      filters,
      sort: "amount",
      order: "asc",
      pageSize: 2,
    });
    expect(byAmount.items.map((t) => t.id)).toEqual([rent, shop]);
    expect(await paymentTotals(u.id, filters)).toEqual([
      {
        currency: "CHF",
        count: 3,
        inflow: 2000,
        outflow: -4000,
        transfers: zero(),
      },
    ]);
    // The other filters show them as before.
    expect(await paymentTotals(u.id)).toEqual([
      {
        currency: "CHF",
        count: 5,
        inflow: 2700,
        outflow: -54000,
        transfers: { count: 2, inflow: 700, outflow: -50000 },
      },
    ]);
    expect(await paymentTotals(u.id, { transfers: false })).toEqual([
      {
        currency: "CHF",
        count: 3,
        inflow: 2000,
        outflow: -4000,
        transfers: zero(),
      },
    ]);
    expect((await listAllTransactions(u.id)).total).toBe(5);
    expect((await paymentTotals(u.id))[0]!.count).toBe(5);
  });

  it("agrees with the dashboard's count and handles an empty result", async () => {
    const { u } = await transfers();
    const filters = {
      uncategorized: true,
      direction: "out" as const,
      from: "2026-03-01",
      to: "2026-03-31",
    };
    expect((await listAllTransactions(u.id, { filters })).total).toBe(
      (await spendingByCategory(u.id, "2026-03")).uncategorizedCount,
    );
    const none = { uncategorized: true, q: "no such payment" };
    expect(await listAllTransactions(u.id, { filters: none })).toMatchObject({
      items: [],
      total: 0,
      page: 1,
      pageCount: 1,
    });
    expect(await paymentTotals(u.id, none)).toEqual([]);
  });
});

describe("transfers in the totals", () => {
  useTestDB();

  it("splits them off per currency, also when the account filter shows one side", async () => {
    const u = await createTestUser();
    const other = await createTestUser();
    const daily = await seedAccount(u.id, { name: "Daily" });
    const buffer = await seedAccount(u.id, { name: "Buffer" });
    const yen = await seedAccount(u.id, { name: "Tokyo", currency: "JPY" });
    await seedAccount(u.id, { name: "Vault", iban: EXAMPLE_IBAN_OTHER });
    const tx = (accountId: string, amount: number, currency = "CHF") =>
      seedImportedTransaction(u.id, accountId, {
        bookingDate: "2026-03-10",
        amount: minor(amount),
        currency,
      });
    const out = await tx(daily.id, -30000);
    const into = await tx(buffer.id, 30000);
    await linkManually(u.id, out.id, into.id);
    await tx(daily.id, -1000);
    await seedImportedTransaction(u.id, yen.id, {
      bookingDate: "2026-03-10",
      amount: minor(-5000),
      currency: "JPY",
      counterpartyIban: EXAMPLE_IBAN_OTHER,
    });
    await tx(yen.id, 800, "JPY");
    // Another user naming the same IBAN changes nothing, and stays unseen.
    const theirs = await seedAccount(other.id, { name: "Foreign" });
    await seedImportedTransaction(other.id, theirs.id, {
      bookingDate: "2026-03-10",
      amount: minor(-99),
      counterpartyIban: EXAMPLE_IBAN_OTHER,
    });

    expect(await paymentTotals(u.id)).toEqual([
      {
        currency: "CHF",
        count: 3,
        inflow: 30000,
        outflow: -31000,
        transfers: { count: 2, inflow: 30000, outflow: -30000 },
      },
      {
        currency: "JPY",
        count: 2,
        inflow: 800,
        outflow: -5000,
        transfers: { count: 1, inflow: 0, outflow: -5000 },
      },
    ]);
    expect(await paymentTotals(u.id, { accountIds: [buffer.id] })).toEqual([
      {
        currency: "CHF",
        count: 1,
        inflow: 30000,
        outflow: 0,
        transfers: { count: 1, inflow: 30000, outflow: 0 },
      },
    ]);
    for (const filters of [{ transfers: false }, { uncategorized: true }]) {
      expect(
        (await paymentTotals(u.id, filters)).map((t) => t.transfers),
      ).toEqual([zero(), zero()]);
    }
    expect(await paymentTotals(other.id)).toEqual([
      {
        currency: "CHF",
        count: 1,
        inflow: 0,
        outflow: -99,
        transfers: zero(),
      },
    ]);
  });
});

describe("plain amount bounds", () => {
  useTestDB();

  const run = async (userId: string, query: string) => {
    const { filters, errors } = parsePaymentsQuery(new URLSearchParams(query));
    expect(errors).toEqual({});
    return ids((await listAllTransactions(userId, { filters })).items);
  };

  it("matches money in and out alike, in each payment's currency", async () => {
    const w = await world();
    const all = async (query: string) => run(w.u.id, query);
    expect(await all("atLeast=99")).toEqual(
      [w.t6, w.t3, w.t2, w.t5].map((t) => t.id).filter((id) => id !== w.t6.id),
    );
    expect(await all("atMost=12.50")).toEqual([w.t4.id, w.t1.id]);
    expect(await all("atLeast=-12.50&atMost=%2B20")).toEqual([
      w.t6.id,
      w.t1.id,
    ]);
    // JPY has no decimals: at least rounds up, at most rounds down.
    expect(await all(`atLeast=1500&atMost=1500.9&account=${w.yen.id}`)).toEqual(
      [w.t5.id],
    );
    expect(await all(`atLeast=1500.5&account=${w.yen.id}`)).toEqual([]);
    expect(await all(`atMost=1499.9&account=${w.yen.id}`)).toEqual([]);
    expect(await all("atLeast=5&direction=in")).toEqual([w.t4.id, w.t2.id]);
    expect(await all("atMost=20&direction=out")).toEqual([w.t6.id, w.t1.id]);
    expect(await all("atMost=20&min=0")).toEqual([w.t4.id]);
    expect(await all("atLeast=15&max=-50")).toEqual([w.t3.id, w.t5.id]);
    expect(await run(w.other.id, "atLeast=1")).toEqual([w.foreign.id]);
    expect(await all(`atLeast=7.77&atMost=7.77`)).toEqual([]);
  });

  it("strips the sign, and ignores and reports what is no amount", () => {
    const r = parsePaymentsQuery(
      new URLSearchParams("atLeast=-12.50&atMost=%2B20"),
    );
    expect(r.filters).toEqual({ atLeast: "12.50", atMost: "20" });
    expect(r.raw).toMatchObject({ atLeast: "-12.50", atMost: "+20" });
    const bad = parsePaymentsQuery(
      new URLSearchParams("atLeast=--5&atMost=abc&q=ok"),
    );
    expect(bad.errors).toEqual({
      atLeast: ["Enter a valid amount, e.g. 12.50."],
      atMost: ["Enter a valid amount, e.g. 12.50."],
    });
    expect(bad.filters).toEqual({ q: "ok" });
  });
});
