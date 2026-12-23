import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import { grantFromApiToken } from "$lib/server/auth/grant";
import { getDB, transfers } from "$lib/server/db";
import { listUpcomingPaymentDtos } from "$lib/server/external-api/payments";
import {
  confirmSeries,
  dismissSeries,
  listRecurring,
  syncRecurring,
} from "$lib/server/recurring/series";
import { createTestUser } from "$lib/testing/auth";
import { seedBill } from "$lib/testing/bills";
import { useTestDB } from "$lib/testing/db";
import {
  EXAMPLE_IBAN,
  EXAMPLE_IBAN_OTHER,
  EXAMPLE_IBAN_THIRD,
} from "$lib/testing/fixtures/bill-identifiers";
import {
  archiveAccountOn,
  seedAccount,
  seedImportedTransaction,
} from "$lib/testing/ledger";
import { createPlannedItem, forecast, type PlannedItemInput } from "./index";
import { upcomingPayments } from "./upcoming";

const TODAY = "2026-06-01";

interface Pay {
  name?: string;
  iban?: string | null;
  amount?: number;
  dates?: readonly string[];
  currency?: string;
}

const RENT_DATES = ["2026-03-15", "2026-04-15", "2026-05-15"] as const;

async function pay(userId: string, accountId: string, over: Pay = {}) {
  const rows = [];
  for (const bookingDate of over.dates ?? RENT_DATES) {
    rows.push(
      await seedImportedTransaction(userId, accountId, {
        bookingDate,
        amount: minor(over.amount ?? -120000),
        currency: over.currency ?? "CHF",
        counterpartyName: over.name ?? "Example Property",
        counterpartyIban: over.iban ?? null,
      }),
    );
  }
  return rows;
}

/** Detects and confirms every series of the user. */
async function confirmAll(userId: string) {
  await syncRecurring(userId);
  for (const s of await listRecurring(userId)) {
    await confirmSeries(userId, s.id);
  }
}

/** A booking that says nothing but how far the account's data reaches. */
const reach = (userId: string, accountId: string, bookingDate: string) =>
  seedImportedTransaction(userId, accountId, {
    bookingDate,
    amount: minor(-1),
    counterpartyName: `Kiosk ${bookingDate}`,
  });

const items = async (userId: string, today = TODAY, days = 30) =>
  (await forecast(userId, today, days)).items.filter(
    (i) => i.source === "recurring",
  );

const moves = async (userId: string, today = TODAY, days = 30) =>
  (await items(userId, today, days)).map((i) => [
    i.date,
    i.accountId,
    i.amount,
  ]);

const plan = (
  userId: string,
  over: Partial<PlannedItemInput> & Pick<PlannedItemInput, "date">,
) =>
  createPlannedItem(userId, {
    label: "Planned",
    direction: "expense",
    amount: "1200.00",
    accountId: null,
    currency: "CHF",
    ...over,
  });

async function world() {
  const user = await createTestUser();
  const current = await seedAccount(user.id, { name: "Daily" });
  return { user, current };
}

describe("confirmed recurring payments in the forecast", () => {
  useTestDB();

  it("counts the usual amount on the account of the latest payment", async () => {
    const { user, current } = await world();
    const other = await seedAccount(user.id, { name: "Second" });
    await pay(user.id, current.id, { dates: ["2026-03-15", "2026-04-15"] });
    await pay(user.id, other.id, { dates: ["2026-05-15"] });
    await confirmAll(user.id);
    const [series] = await listRecurring(user.id);

    expect(await items(user.id)).toEqual([
      {
        date: "2026-06-15",
        amount: -120000,
        currency: "CHF",
        accountId: other.id,
        source: "recurring",
        label: "Example Property",
        ref: series!.id,
      },
    ]);
    expect((await items(user.id, TODAY, 90)).map((i) => i.date)).toEqual([
      "2026-06-15",
      "2026-07-15",
      "2026-08-15",
    ]);
  });

  it("leaves out suggested, dismissed and closed series", async () => {
    const { user, current } = await world();
    const old = await seedAccount(user.id, { name: "Old" });
    await pay(user.id, current.id, { name: "Example Suggested" });
    await pay(user.id, current.id, { name: "Example Dismissed" });
    await pay(user.id, old.id, { name: "Example Closed" });
    await syncRecurring(user.id);
    for (const s of await listRecurring(user.id)) {
      if (s.name === "Example Dismissed") await dismissSeries(user.id, s.id);
      if (s.name === "Example Closed") await confirmSeries(user.id, s.id);
    }
    await archiveAccountOn(user.id, old.id, "2026-05-20");
    expect(await items(user.id)).toEqual([]);
  });

  it("keeps a payment due until the account's data is past it", async () => {
    const { user, current } = await world();
    await pay(user.id, current.id);
    await confirmAll(user.id);

    expect(await moves(user.id, "2026-06-18")).toEqual([
      ["2026-06-18", current.id, -120000],
      ["2026-07-15", current.id, -120000],
    ]);
    // Booked a few days late is still this month's payment.
    await reach(user.id, current.id, "2026-06-19");
    expect((await items(user.id, "2026-06-20"))[0]!.date).toBe("2026-06-20");
    await reach(user.id, current.id, "2026-06-20");
    expect((await items(user.id, "2026-06-20")).map((i) => i.date)).toEqual([
      "2026-07-15",
    ]);
  });

  it("stops counting a series once two payments in a row did not happen", async () => {
    const { user, current } = await world();
    await pay(user.id, current.id);
    await confirmAll(user.id);
    await reach(user.id, current.id, "2026-07-19");
    // July's payment can still turn up, so the series goes on.
    expect((await items(user.id, "2026-07-21")).map((i) => i.date)).toEqual([
      "2026-07-21",
      "2026-08-15",
    ]);
    await reach(user.id, current.id, "2026-07-20");
    expect(await items(user.id, "2026-07-21")).toEqual([]);
  });

  it("does not count a payment that is already booked early", async () => {
    const { user, current } = await world();
    await pay(user.id, current.id);
    await confirmAll(user.id);
    expect((await items(user.id, "2026-06-13", 40)).map((i) => i.date)).toEqual(
      ["2026-06-15", "2026-07-15"],
    );
    await pay(user.id, current.id, { dates: ["2026-06-12"] });
    expect((await items(user.id, "2026-06-13", 40)).map((i) => i.date)).toEqual(
      ["2026-07-12"],
    );
  });

  describe("an open bill covers an occurrence", () => {
    async function setup(iban: string | null = EXAMPLE_IBAN_THIRD) {
      const w = await world();
      await pay(w.user.id, w.current.id, { iban });
      await confirmAll(w.user.id);
      return w;
    }
    const dates = async (userId: string) =>
      (await items(userId, TODAY, 60)).map((i) => i.date);
    const bill = (userId: string, over: Parameters<typeof seedBill>[1]) =>
      seedBill(userId, {
        creditorName: "Somebody Else",
        amount: minor(95000),
        dueDate: "2026-06-18",
        ...over,
      });

    it("of the same IBAN within the cadence's tolerance", async () => {
      const { user } = await setup();
      await bill(user.id, { creditorIban: EXAMPLE_IBAN_THIRD });
      expect(await dates(user.id)).toEqual(["2026-07-15"]);
    });

    it("of the same name", async () => {
      const { user } = await setup(null);
      await bill(user.id, { creditorName: "EXAMPLE property" });
      expect(await dates(user.id)).toEqual(["2026-07-15"]);
    });

    it("with weeks to pay, when it is about the usual amount", async () => {
      const { user } = await setup();
      await bill(user.id, {
        creditorIban: EXAMPLE_IBAN_THIRD,
        amount: minor(120000),
        dueDate: "2026-07-05",
      });
      expect(await dates(user.id)).toEqual(["2026-07-15"]);
    });

    it("of the nearest date first", async () => {
      const { user } = await setup();
      await bill(user.id, {
        creditorIban: EXAMPLE_IBAN_THIRD,
        amount: minor(120000),
        dueDate: "2026-07-14",
      });
      expect(await dates(user.id)).toEqual(["2026-06-15"]);
    });

    it("but not when it is due too far away or belongs to another payee", async () => {
      const { user } = await setup();
      await bill(user.id, {
        creditorIban: EXAMPLE_IBAN_THIRD,
        dueDate: "2026-06-25",
      });
      await bill(user.id, { creditorIban: EXAMPLE_IBAN_OTHER });
      expect(await dates(user.id)).toEqual(["2026-06-15", "2026-07-15"]);
    });

    it("but not when the bill itself cannot be counted", async () => {
      const { user } = await setup(null);
      await bill(user.id, {
        creditorName: "Example Property",
        amount: null,
      });
      expect(await dates(user.id)).toEqual(["2026-06-15", "2026-07-15"]);
    });
  });

  describe("a planned payment covers an occurrence", () => {
    async function setup() {
      const w = await world();
      await pay(w.user.id, w.current.id);
      await confirmAll(w.user.id);
      return w;
    }

    it("of about the same amount on the same account, within tolerance", async () => {
      const { user, current } = await setup();
      await plan(user.id, {
        date: "2026-06-19",
        amount: "1250.00",
        accountId: current.id,
      });
      expect((await items(user.id, TODAY, 60)).map((i) => i.date)).toEqual([
        "2026-07-15",
      ]);
    });

    it("but each one only once", async () => {
      const { user, current } = await setup();
      await pay(user.id, current.id, { name: "Example Parking" });
      await confirmAll(user.id);
      await plan(user.id, { date: "2026-06-15", accountId: current.id });
      expect(await items(user.id)).toHaveLength(1);
      await plan(user.id, { date: "2026-06-16", accountId: current.id });
      expect(await items(user.id)).toEqual([]);
    });

    it("but not one that is over itself", async () => {
      const { user, current } = await setup();
      await plan(user.id, { date: "2026-06-12", accountId: current.id });
      await reach(user.id, current.id, "2026-06-12");
      expect((await items(user.id, "2026-06-13")).map((i) => i.date)).toEqual([
        "2026-06-15",
      ]);
    });

    it.each([
      ["another account", { accountId: "second" }],
      ["money coming in", { direction: "income" as const }],
      ["another amount", { amount: "900.00" }],
      ["another week", { date: "2026-06-24" }],
    ])("but not one with %s", async (_, over) => {
      const { user, current } = await setup();
      const second = await seedAccount(user.id, { name: "Second" });
      await plan(user.id, {
        date: "2026-06-15",
        ...over,
        accountId: "accountId" in over ? second.id : current.id,
      });
      expect((await items(user.id)).map((i) => i.date)).toEqual(["2026-06-15"]);
    });
  });

  describe("standing orders between own accounts", () => {
    async function setup() {
      const w = await world();
      const savings = await seedAccount(w.user.id, {
        name: "Savings",
        type: "savings",
        iban: EXAMPLE_IBAN,
      });
      const out = () =>
        pay(w.user.id, w.current.id, {
          name: "Own savings",
          iban: EXAMPLE_IBAN,
          amount: -50000,
        });
      return { ...w, savings, out };
    }

    const both = (current: string, savings: string) => [
      ["2026-06-15", current, -50000],
      ["2026-06-15", savings, 50000],
    ];

    it("moves the money to the receiving account", async () => {
      const { user, current, savings, out } = await setup();
      await out();
      await confirmAll(user.id);
      expect(await moves(user.id)).toEqual(both(current.id, savings.id));
      expect((await items(user.id)).map((i) => i.label)).toEqual([
        "Own savings",
        "From your own account",
      ]);
    });

    const incoming = (userId: string, accountId: string, over: Pay = {}) =>
      pay(userId, accountId, {
        name: "Own name",
        amount: 50000,
        dates: ["2026-03-16", "2026-04-16", "2026-05-16"],
        ...over,
      });

    it.each([
      ["linked", true],
      ["not linked", false],
    ])(
      "counts it once when both sides are confirmed, %s",
      async (_, linked) => {
        const { user, current, savings, out } = await setup();
        const outs = await out();
        const ins = await incoming(user.id, savings.id);
        if (linked) {
          await link(
            user.id,
            current.id,
            savings.id,
            outs.at(-1)!,
            ins.at(-1)!,
          );
        }
        await confirmAll(user.id);
        expect(await listRecurring(user.id)).toHaveLength(2);
        expect(await moves(user.id)).toEqual([
          ["2026-06-15", current.id, -50000],
          ["2026-06-16", savings.id, 50000],
        ]);
      },
    );

    it("adds it next to another income of the same amount", async () => {
      const { user, current, savings, out } = await setup();
      await out();
      await incoming(user.id, savings.id, {
        name: "Example Tenant",
        iban: EXAMPLE_IBAN_THIRD,
      });
      await confirmAll(user.id);
      expect(await moves(user.id)).toEqual([
        ["2026-06-15", current.id, -50000],
        ["2026-06-15", savings.id, 50000],
        ["2026-06-16", savings.id, 50000],
      ]);
    });

    it("adds the paying side when only the incoming one is confirmed", async () => {
      const { user, current, savings } = await setup();
      const ins = await pay(user.id, savings.id, {
        name: "Own name",
        amount: 50000,
      });
      const [last] = await pay(user.id, current.id, {
        name: "Own savings",
        iban: EXAMPLE_IBAN,
        amount: -50000,
        dates: ["2026-05-15"],
      });
      await link(user.id, current.id, savings.id, last!, ins.at(-1)!);
      await confirmAll(user.id);
      expect(await moves(user.id)).toEqual(both(current.id, savings.id));
    });

    it("books the received amount of a transfer between currencies", async () => {
      const { user, current } = await world();
      const euro = await seedAccount(user.id, {
        name: "Euro",
        currency: "EUR",
      });
      const outs = await pay(user.id, current.id, {
        name: "Own euro account",
        amount: -50000,
      });
      const [received] = await pay(user.id, euro.id, {
        name: "Own name",
        amount: 52000,
        currency: "EUR",
        dates: ["2026-05-15"],
      });
      await link(user.id, current.id, euro.id, outs.at(-1)!, received!);
      await confirmAll(user.id);
      expect(await moves(user.id)).toEqual([
        ["2026-06-15", current.id, -50000],
        ["2026-06-15", euro.id, 52000],
      ]);
    });

    it("does not arrive when it did not leave", async () => {
      const { user, current, savings, out } = await setup();
      await out();
      await confirmAll(user.id);
      await reach(user.id, current.id, "2026-06-25");
      expect(await moves(user.id, "2026-06-26")).toEqual([
        ["2026-07-15", current.id, -50000],
        ["2026-07-15", savings.id, 50000],
      ]);
    });

    describe("into a loan, which the forecast does not show", () => {
      async function repay(confirmBoth: boolean) {
        const { user, current } = await world();
        const loan = await seedAccount(user.id, { name: "Loan", type: "loan" });
        const ins = await incoming(user.id, loan.id);
        const outs = await pay(user.id, current.id, {
          name: "Own loan",
          amount: -50000,
          dates: confirmBoth ? RENT_DATES : ["2026-05-15"],
        });
        await link(user.id, current.id, loan.id, outs.at(-1)!, ins.at(-1)!);
        await confirmAll(user.id);
        return { user, current, loan };
      }

      it("still leaves the paying account", async () => {
        const { user, current, loan } = await repay(false);
        expect(await moves(user.id)).toEqual([
          ["2026-06-16", current.id, -50000],
        ]);
        await archiveAccountOn(user.id, loan.id, "2026-05-20");
        expect(await items(user.id)).toEqual([]);
      });

      it("leaves it once when both sides are confirmed", async () => {
        const { user, current } = await repay(true);
        expect(await moves(user.id)).toEqual([
          ["2026-06-15", current.id, -50000],
        ]);
      });
    });

    it("is only an expense when the user said it is no transfer", async () => {
      const { user, current, savings, out } = await setup();
      const outs = await out();
      await link(
        user.id,
        current.id,
        savings.id,
        outs.at(-1)!,
        null,
        "dismissed",
      );
      await confirmAll(user.id);
      expect(await moves(user.id)).toEqual([
        ["2026-06-15", current.id, -50000],
      ]);
    });

    it("is only an expense when the receiving account is archived", async () => {
      const { user, current, savings, out } = await setup();
      await out();
      await confirmAll(user.id);
      await archiveAccountOn(user.id, savings.id, "2026-05-20");
      expect(await moves(user.id)).toEqual([
        ["2026-06-15", current.id, -50000],
      ]);
    });

    it("does not add money the receiving account already shows", async () => {
      const { user, current, savings, out } = await setup();
      await out();
      await confirmAll(user.id);
      await pay(user.id, savings.id, {
        name: "Own name",
        amount: 50000,
        dates: ["2026-06-13"],
      });
      expect(await moves(user.id, "2026-06-14")).toEqual([
        ["2026-06-15", current.id, -50000],
      ]);
    });

    it("keeps the receiving side when a planned payment covers the paying one", async () => {
      const { user, current, savings, out } = await setup();
      await out();
      await confirmAll(user.id);
      await plan(user.id, {
        date: "2026-06-15",
        amount: "500.00",
        accountId: current.id,
      });
      expect(await moves(user.id)).toEqual([["2026-06-15", savings.id, 50000]]);
    });
  });

  it("lists them with what is coming, and to a token only with recurring:read", async () => {
    const { user, current } = await world();
    await pay(user.id, current.id);
    await confirmAll(user.id);

    expect(await upcomingPayments(user.id, { today: TODAY, days: 30 })).toEqual(
      [
        expect.objectContaining({
          source: "recurring",
          label: "Example Property",
          accountName: "Daily",
        }),
      ],
    );

    const dtos = (scopes: ("forecast:read" | "recurring:read")[]) =>
      listUpcomingPaymentDtos(
        user.id,
        grantFromApiToken({
          id: "t",
          userId: user.id,
          name: "token",
          scopes,
          categoryIds: null,
          accountIds: null,
        }),
        { days: 30 },
        TODAY,
      );
    expect((await dtos(["forecast:read"])).items).toEqual([]);
    expect(
      (await dtos(["forecast:read", "recurring:read"])).items,
    ).toHaveLength(1);
  });

  it("never counts another user's series", async () => {
    const { user, current } = await world();
    const other = await createTestUser();
    await pay(user.id, current.id);
    await confirmAll(user.id);
    await seedAccount(other.id);
    expect(await items(other.id)).toEqual([]);
  });
});

async function link(
  userId: string,
  fromAccountId: string,
  toAccountId: string,
  out: { id: string },
  into: { id: string } | null,
  status: "linked" | "dismissed" = "linked",
) {
  await getDB()
    .insert(transfers)
    .values({
      userId,
      fromAccountId,
      toAccountId,
      outTransactionId: out.id,
      inTransactionId: into?.id ?? null,
      status,
      method: "manual",
    });
}
