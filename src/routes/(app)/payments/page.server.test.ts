import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import {
  createCategory,
  deleteCategory,
  type CategoryView,
} from "$lib/server/categories";
import type { UpcomingPayment } from "$lib/server/forecast/upcoming";
import type {
  CurrencyTotal,
  PaymentAccount,
  PaymentPage,
  PaymentsFormValues,
} from "$lib/server/ledger/payments";
import { addDays } from "$lib/server/dashboard/dates";
import { createPlannedItem } from "$lib/server/forecast";
import { localToday } from "$lib/server/ledger/balances";
import { setSplits } from "$lib/server/ledger/set-splits";
import { createTestUser } from "$lib/testing/auth";
import { seedBill } from "$lib/testing/bills";
import { useTestDB } from "$lib/testing/db";
import { createTestEvent, outcome } from "$lib/testing/event";
import { EXAMPLE_IBAN_OTHER } from "$lib/testing/fixtures/bill-identifiers";
import { seedAccount, seedImportedTransaction } from "$lib/testing/ledger";
import { actions, load } from "./+page.server";

type User = Awaited<ReturnType<typeof createTestUser>>;
type Data = {
  today: string;
  transactions: PaymentPage;
  totals: CurrencyTotal[];
  upcoming: UpcomingPayment[];
  upcomingDays: number;
  accounts: PaymentAccount[];
  categories: CategoryView[];
  filters: PaymentsFormValues;
  filterErrors: Record<string, string[]>;
  sort: { key: string; order: string };
  options: unknown;
};

async function run(user: User | null, query = "") {
  const r = await outcome(() =>
    load(
      createTestEvent({
        user,
        url: `http://localhost/payments${query}`,
      }) as never,
    ),
  );
  return r as { type: string; value: Data };
}

const none = () => ({ count: 0, inflow: 0, outflow: 0 });

const data = async (user: User, query = "") => (await run(user, query)).value;
const ids = (d: Data) => d.transactions.items.map((t) => t.id);

async function world() {
  const u = await createTestUser();
  const other = await createTestUser();
  const current = await seedAccount(u.id, { name: "Daily" });
  const card = await seedAccount(u.id, { name: "Card", type: "credit_card" });
  const savings = await seedAccount(u.id, { name: "Buffer", type: "savings" });
  const food = await createCategory(u.id, {
    name: "Food",
    kind: "expense",
    parentId: null,
    color: null,
    icon: null,
  });
  const tx = (
    accountId: string,
    over: Parameters<typeof seedImportedTransaction>[2],
  ) => seedImportedTransaction(u.id, accountId, over);
  const t1 = await tx(current.id, {
    bookingDate: "2026-03-10",
    amount: minor(-1250),
    counterpartyName: "Shop One",
    description: "groceries",
    categoryId: food.id,
  });
  const t2 = await tx(card.id, {
    bookingDate: "2026-03-11",
    amount: minor(-9900),
    counterpartyName: "Example Airline",
  });
  const t3 = await tx(savings.id, {
    bookingDate: "2026-03-11",
    amount: minor(500),
    counterpartyName: "Interest Co",
  });
  const t4 = await tx(current.id, {
    bookingDate: "2026-03-12",
    amount: minor(150000),
    counterpartyName: "Example Employer",
  });
  const theirs = await seedAccount(other.id, { name: "Foreign" });
  const foreign = await seedImportedTransaction(other.id, theirs.id, {
    bookingDate: "2026-03-13",
    amount: minor(-1),
    counterpartyName: "Foreign Shop",
  });
  return {
    u,
    other,
    current,
    card,
    savings,
    food,
    t1,
    t2,
    t3,
    t4,
    theirs,
    foreign,
  };
}

describe("payments page", () => {
  useTestDB();

  it("needs a signed-in user", async () => {
    expect((await run(null)).type).not.toBe("return");
  });

  it("lists every account's payments newest first with the shape the apps read", async () => {
    const w = await world();
    const d = await data(w.u);
    expect(ids(d)).toEqual([w.t4.id, w.t3.id, w.t2.id, w.t1.id]);
    expect(Object.keys(d).sort()).toEqual(
      [
        "accounts",
        "categories",
        "filterErrors",
        "filters",
        "options",
        "sort",
        "today",
        "totals",
        "transactions",
        "upcoming",
        "upcomingDays",
      ].sort(),
    );
    expect(d.transactions).toMatchObject({ total: 4, page: 1, pageCount: 1 });
    expect(d.transactions.items.find((t) => t.id === w.t2.id)).toMatchObject({
      accountName: "Card",
      accountType: "credit_card",
      categoryName: null,
    });
    expect(d.transactions.items.find((t) => t.id === w.t1.id)).toMatchObject({
      categoryName: "Food",
    });
    expect(d.accounts.map((a) => [a.name, a.type, a.currency]).sort()).toEqual([
      ["Buffer", "savings", "CHF"],
      ["Card", "credit_card", "CHF"],
      ["Daily", "current", "CHF"],
    ]);
    expect(d.categories.map((c) => c.name)).toEqual(["Food"]);
    expect(d.sort).toEqual({ key: "date", order: "desc" });
    expect(d.filters).toMatchObject({ account: [], direction: "all", q: "" });
    expect(d.filterErrors).toEqual({});
    expect(d.totals).toEqual([
      {
        currency: "CHF",
        count: 4,
        inflow: 150500,
        outflow: -11150,
        transfers: none(),
      },
    ]);
    expect(d.upcomingDays).toBe(90);
  });

  it("pages and totals what is left without own transfers, in one currency", async () => {
    const w = await world();
    await seedAccount(w.u.id, { name: "Vault", iban: EXAMPLE_IBAN_OTHER });
    await seedImportedTransaction(w.u.id, w.current.id, {
      bookingDate: "2026-03-20",
      amount: minor(-7000),
      counterpartyIban: EXAMPLE_IBAN_OTHER,
    });
    expect((await data(w.u)).transactions.total).toBe(5);
    const d = await data(
      w.u,
      "?transfers=false&currency=CHF&pageSize=3&page=2",
    );
    expect(d.transactions).toMatchObject({ total: 4, page: 2, pageCount: 2 });
    expect(ids(d)).toEqual([w.t1.id]);
    expect(d.totals).toEqual([
      {
        currency: "CHF",
        count: 4,
        inflow: 150500,
        outflow: -11150,
        transfers: none(),
      },
    ]);
    expect(d.filters).toMatchObject({ transfers: false, currency: "CHF" });
    expect((await data(w.u, "?currency=EUR")).transactions.total).toBe(0);
  });

  it("never shows another user's payments, accounts, categories or upcoming items", async () => {
    const w = await world();
    const otherCategory = await createCategory(w.other.id, {
      name: "Theirs",
      kind: "expense",
      parentId: null,
      color: null,
      icon: null,
    });
    await createPlannedItem(w.other.id, {
      accountId: w.theirs.id,
      date: addDays(localToday(), 2),
      direction: "expense",
      amount: "5.00",
      currency: null,
      label: "Foreign plan",
    });
    await seedBill(w.other.id, {
      creditorName: "Foreign Supplier",
      dueDate: addDays(localToday(), 2),
    });
    const mine = await data(w.u);
    expect(JSON.stringify(mine)).not.toMatch(/Foreign|Theirs/);
    expect(JSON.stringify(mine)).not.toContain(w.foreign.id);
    const theirs = await data(w.other);
    expect(ids(theirs)).toEqual([w.foreign.id]);
    expect(theirs.upcoming.map((i) => i.label).sort()).toEqual([
      "Foreign Supplier",
      "Foreign plan",
    ]);
    // Asking for the other user's account or category finds nothing and says so.
    const probe = await data(
      w.u,
      `?account=${w.theirs.id}&category=${otherCategory.id}&direct=true`,
    );
    expect(ids(probe)).toHaveLength(4);
    expect(probe.filters.account).toEqual([]);
    expect(probe.filters.category).toBe("");
    expect(probe.filters.direct).toBe(false);
    expect(Object.keys(probe.filterErrors).sort()).toEqual([
      "account",
      "category",
    ]);
  });

  it("applies every filter from the URL and echoes the values for the form", async () => {
    const w = await world();
    const by = async (query: string) => ids(await data(w.u, query));
    expect(await by(`?account=${w.current.id}`)).toEqual([w.t4.id, w.t1.id]);
    expect(await by(`?account=${w.card.id}&account=${w.savings.id}`)).toEqual([
      w.t3.id,
      w.t2.id,
    ]);
    expect(await by(`?category=${w.food.id}`)).toEqual([w.t1.id]);
    expect(await by("?uncategorized=true")).toEqual([
      w.t4.id,
      w.t3.id,
      w.t2.id,
    ]);
    expect(await by("?from=2026-03-11&to=2026-03-11")).toEqual([
      w.t3.id,
      w.t2.id,
    ]);
    expect(await by("?q=employer")).toEqual([w.t4.id]);
    expect(await by("?min=100")).toEqual([w.t4.id]);
    expect(await by("?max=-12")).toEqual([w.t2.id, w.t1.id]);
    expect(await by("?direction=in")).toEqual([w.t4.id, w.t3.id]);
    expect(await by("?direction=out")).toEqual([w.t2.id, w.t1.id]);
    const form = await data(
      w.u,
      `?account=${w.card.id}&q=air&min=-100&direction=out`,
    );
    expect(form.filters).toEqual({
      account: [w.card.id],
      category: "",
      uncategorized: false,
      from: "",
      to: "",
      q: "air",
      min: "-100",
      max: "",
      atLeast: "",
      atMost: "",
      direction: "out",
      currency: "",
      direct: false,
      transfers: true,
    });
    expect(form.totals).toEqual([
      {
        currency: "CHF",
        count: 1,
        inflow: 0,
        outflow: -9900,
        transfers: none(),
      },
    ]);
  });

  it("applies the plain amount bounds and reports bad ones", async () => {
    const w = await world();
    const d = await data(w.u, "?atLeast=-10&atMost=%2B99");
    expect(ids(d)).toEqual([w.t2.id, w.t1.id]);
    expect(d.filters).toMatchObject({ atLeast: "-10", atMost: "+99" });
    expect(d.totals).toEqual([
      {
        currency: "CHF",
        count: 2,
        inflow: 0,
        outflow: -11150,
        transfers: none(),
      },
    ]);
    const bad = await data(w.u, "?atLeast=x&atMost=y");
    expect(Object.keys(bad.filterErrors).sort()).toEqual(["atLeast", "atMost"]);
    expect(ids(bad)).toHaveLength(4);
  });

  it("sorts by every key both ways, ties broken by date then insertion", async () => {
    const w = await world();
    const by = async (query: string) => ids(await data(w.u, query));
    const [t1, t2, t3, t4] = [w.t1.id, w.t2.id, w.t3.id, w.t4.id];
    expect(await by("?sort=date&order=asc")).toEqual([t1, t2, t3, t4]);
    expect(await by("?sort=date")).toEqual([t4, t3, t2, t1]);
    expect(await by("?sort=amount&order=asc")).toEqual([t2, t1, t3, t4]);
    expect(await by("?sort=amount")).toEqual([t4, t3, t1, t2]);
    expect(await by("?sort=counterparty")).toEqual([t2, t4, t3, t1]);
    expect(await by("?sort=counterparty&order=desc")).toEqual([t1, t3, t4, t2]);
    expect(await by("?sort=account")).toEqual([t3, t2, t4, t1]);
    expect(await by("?sort=account&order=desc")).toEqual([t4, t1, t2, t3]);
    const d = await data(w.u, "?sort=amount&order=asc");
    expect(d.sort).toEqual({ key: "amount", order: "asc" });

    // Identical amounts and dates: the later insertion comes first, every time.
    const a = await seedImportedTransaction(w.u.id, w.current.id, {
      bookingDate: "2026-03-12",
      amount: minor(150000),
      counterpartyName: "Example Employer",
    });
    for (const q of [
      "?sort=amount",
      "?sort=counterparty",
      "?sort=account",
      "?sort=date",
    ]) {
      const run1 = await by(`${q}&order=desc`);
      expect(await by(`${q}&order=desc`)).toEqual(run1);
      expect(run1.indexOf(a.id)).toBeLessThan(run1.indexOf(w.t4.id));
    }
  });

  it("pages with the user's page size and reports invalid parameters without failing", async () => {
    const w = await world();
    const page2 = await data(w.u, "?pageSize=3&page=2");
    expect(page2.transactions).toMatchObject({
      page: 2,
      pageSize: 3,
      pageCount: 2,
      total: 4,
    });
    expect(ids(page2)).toEqual([w.t1.id]);
    const bad = await data(
      w.u,
      "?from=nope&sort=colour&direction=x&min=abc&days=999&q=air",
    );
    expect(Object.keys(bad.filterErrors).sort()).toEqual([
      "days",
      "direction",
      "from",
      "min",
      "sort",
    ]);
    expect(bad.sort).toEqual({ key: "date", order: "desc" });
    expect(ids(bad)).toEqual([w.t2.id]);
  });

  it("returns upcoming payments from today, narrowed by account and days", async () => {
    const w = await world();
    const today = localToday();
    await createPlannedItem(w.u.id, {
      accountId: w.card.id,
      date: addDays(today, 5),
      direction: "expense",
      amount: "40.00",
      currency: null,
      label: "Card fee",
    });
    await createPlannedItem(w.u.id, {
      accountId: w.current.id,
      date: addDays(today, 60),
      direction: "income",
      amount: "100.00",
      currency: null,
      label: "Refund",
    });
    await seedBill(w.u.id, {
      creditorName: "Example Utilities",
      amount: minor(8550),
      dueDate: addDays(today, 3),
      expectedAccountId: w.current.id,
    });
    const d = await data(w.u);
    expect(
      d.upcoming.map((i) => [i.date, i.label, i.source, i.accountName]),
    ).toEqual([
      [addDays(today, 3), "Example Utilities", "bill", "Daily"],
      [addDays(today, 5), "Card fee", "planned", "Card"],
      [addDays(today, 60), "Refund", "planned", "Daily"],
    ]);
    expect(d.upcoming[1]).toMatchObject({
      amount: -4000,
      currency: "CHF",
      ref: expect.any(String),
    });
    expect((await data(w.u, "?days=30")).upcoming).toHaveLength(2);
    expect((await data(w.u, "?days=30")).upcomingDays).toBe(30);
    expect(
      (await data(w.u, `?account=${w.card.id}`)).upcoming.map((i) => i.label),
    ).toEqual(["Card fee"]);
    // The payment filters do not hide what is expected.
    expect((await data(w.u, "?q=zzz")).upcoming).toHaveLength(3);
  });
});

describe("categorising the selected payments", () => {
  useTestDB();

  const categorize = (user: User, form: Record<string, string | string[]>) =>
    outcome(() => actions.categorize(createTestEvent({ user, form }) as never));
  const categories = async (user: User) =>
    (await data(user)).transactions.items.map((t) => t.categoryId);

  it("files and clears every selected payment", async () => {
    const w = await world();
    expect(
      await categorize(w.u, {
        transactionId: [w.t2.id, w.t3.id],
        categoryId: w.food.id,
      }),
    ).toMatchObject({
      type: "return",
      value: { success: true, action: "categorize", categorized: 2 },
    });
    expect(await categories(w.u)).toEqual([
      null,
      w.food.id,
      w.food.id,
      w.food.id,
    ]);
    await categorize(w.u, { transactionId: w.t2.id, categoryId: "" });
    expect(await categories(w.u)).toEqual([null, w.food.id, null, w.food.id]);
  });

  it("keeps the category of a split payment listed for a part without one", async () => {
    const w = await world();
    const home = await createCategory(w.u.id, {
      name: "Home",
      kind: "expense",
      parentId: null,
      color: null,
      icon: null,
    });
    await setSplits(w.u.id, w.t1.id, [
      { categoryId: home.id, amount: minor(100), note: null },
    ]);
    await deleteCategory(w.u.id, home.id);
    const rent = await createCategory(w.u.id, {
      name: "Rent",
      kind: "expense",
      parentId: null,
      color: null,
      icon: null,
    });
    expect(ids(await data(w.u, "?uncategorized=true"))).toContain(w.t1.id);
    expect(
      await categorize(w.u, {
        transactionId: [w.t1.id, w.t2.id],
        categoryId: rent.id,
        onlyUncategorized: "true",
      }),
    ).toMatchObject({ value: { success: true, categorized: 1 } });
    expect(await categories(w.u)).toEqual([null, null, rent.id, w.food.id]);
  });

  it("needs a selection and only touches the user's own rows", async () => {
    const w = await world();
    expect(await categorize(w.u, { categoryId: w.food.id })).toMatchObject({
      type: "fail",
      status: 400,
      data: { errors: { transactionId: ["Select at least one payment."] } },
    });
    expect(
      await categorize(w.other, {
        transactionId: w.t2.id,
        categoryId: w.food.id,
      }),
    ).toEqual({ type: "error", status: 404 });
    expect(
      await categorize(w.other, { transactionId: w.t2.id, categoryId: "" }),
    ).toMatchObject({ type: "return", value: { categorized: 0 } });
    expect(await categories(w.u)).toEqual([null, null, null, w.food.id]);
  });
});
