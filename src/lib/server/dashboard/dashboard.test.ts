import { eq } from "drizzle-orm";
import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import { accounts, getDB } from "$lib/server/db";
import { listChanges } from "$lib/server/audit";
import { allocate } from "$lib/server/bills/allocations";
import { createSnapshot } from "$lib/server/ledger";
import { createTestUser } from "$lib/testing/auth";
import { seedBill } from "$lib/testing/bills";
import { useTestDB } from "$lib/testing/db";
import {
  EXAMPLE_IBAN,
  EXAMPLE_IBAN_OTHER,
  EXAMPLE_QRR,
  FOREIGN_IBANS,
  EXAMPLE_SCOR,
} from "$lib/testing/fixtures/bill-identifiers";
import {
  archiveAccountOn,
  seedAccount,
  seedImport,
  seedImportedTransaction,
} from "$lib/testing/ledger";
import {
  accountBalances,
  billsSummary,
  dashboard,
  earliestDataDate,
  lastImports,
  monthSummary,
  netWorthSeries,
  overdueBillCount,
  parseRange,
  rangeWindow,
  unmatchedTransactions,
} from "./index";
import { addDays, addMonths, stepDates } from "./dates";

const TODAY = "2026-10-15";
const m = minor;

describe("dates", () => {
  it("adds months with end-of-month clamping", () => {
    expect(addMonths("2026-03-31", -1)).toBe("2026-02-28");
    expect(addMonths("2026-01-15", -12)).toBe("2025-01-15");
    expect(addMonths("2026-11-30", 3)).toBe("2027-02-28");
  });

  it("steps weekly back from the end date", () => {
    expect(stepDates("2026-10-01", "2026-10-15", "week")).toEqual([
      "2026-10-01",
      "2026-10-08",
      "2026-10-15",
    ]);
    expect(stepDates("2026-10-02", "2026-10-15", "week")).toEqual([
      "2026-10-08",
      "2026-10-15",
    ]);
  });

  it("parses ranges with a 12 month fallback", () => {
    expect(parseRange("3m")).toBe("3m");
    expect(parseRange("all")).toBe("all");
    expect(parseRange("forever")).toBe("12m");
    expect(parseRange(null)).toBe("12m");
    expect(rangeWindow("12m", TODAY, null)).toEqual({
      from: "2025-10-15",
      to: TODAY,
      step: "month",
    });
    expect(rangeWindow("3m", TODAY, null).step).toBe("week");
    expect(rangeWindow("all", TODAY, "2024-02-10")).toEqual({
      from: "2024-02-10",
      to: TODAY,
      step: "month",
    });
    expect(rangeWindow("all", TODAY, null).from).toBe(TODAY);
    expect(rangeWindow("all", TODAY, "0001-01-01").from).toBe("1976-10-15");
    expect(rangeWindow("all", TODAY, "2999-01-01").from).toBe(TODAY);
  });
});

describe("netWorthSeries", () => {
  useTestDB();

  it("sums accounts per currency, including snapshot-only accounts", async () => {
    const u = await createTestUser();
    const current = await seedAccount(u.id, {
      name: "Current",
      openingBalance: m(100000),
      openingDate: "2026-01-01",
    });
    await seedImportedTransaction(u.id, current.id, {
      bookingDate: "2026-08-10",
      amount: m(-2500),
    });
    const pension = await seedAccount(u.id, {
      name: "Pension",
      type: "pension",
    });
    await createSnapshot(u.id, pension.id, {
      date: "2026-06-30",
      amount: m(500000),
      note: null,
    } as never);
    const euro = await seedAccount(u.id, {
      name: "Euro",
      currency: "EUR",
      openingBalance: m(3000),
      openingDate: "2026-01-01",
    });
    await seedImportedTransaction(u.id, euro.id, {
      bookingDate: "2026-09-02",
      amount: m(1000),
      currency: "EUR",
    });

    const series = await netWorthSeries(u.id, { today: TODAY });
    expect(series.map((s) => s.currency)).toEqual(["CHF", "EUR"]);
    const chf = series[0]!;
    expect(chf.points).toHaveLength(13);
    expect(chf.points.at(-1)!.date).toBe(TODAY);
    const at = (date: string) =>
      chf.points.find((p) => p.date === date)?.amount;
    // before the pension snapshot only the current account counts
    expect(at("2026-05-31")).toBe(100000);
    expect(at("2026-06-30")).toBe(600000);
    expect(at("2026-08-31")).toBe(597500);
    expect(chf.points.at(-1)!.amount).toBe(597500);
    const eur = series[1]!;
    expect(eur.points.at(-1)!.amount).toBe(4000);
    expect(eur.points.every((p, i) => p.date === chf.points[i]!.date)).toBe(
      true,
    );
  });

  it("excludes archived accounts and other users", async () => {
    const u = await createTestUser();
    const other = await createTestUser();
    const a = await seedAccount(u.id, { openingBalance: m(1000) });
    const archived = await seedAccount(u.id, {
      name: "Old",
      openingBalance: m(99999),
    });
    await seedImportedTransaction(u.id, archived.id, { amount: m(5) });
    await archiveAccountOn(u.id, archived.id, "2026-10-01");
    const foreign = await seedAccount(other.id, { openingBalance: m(777777) });
    await seedImportedTransaction(other.id, foreign.id, {
      bookingDate: "2026-09-01",
      amount: m(1),
    });
    expect(a.id).not.toBe(archived.id);

    const series = await netWorthSeries(u.id, { today: TODAY });
    expect(series).toHaveLength(1);
    expect(series[0]!.points.at(-1)!.amount).toBe(1000);
    expect(
      (await netWorthSeries(other.id, { today: TODAY }))[0]!.points.at(-1)!
        .amount,
    ).toBe(777778);
  });

  it("supports weekly and daily steps and explicit ranges", async () => {
    const u = await createTestUser();
    const a = await seedAccount(u.id, {
      openingBalance: m(0),
      openingDate: "2026-09-01",
    });
    await seedImportedTransaction(u.id, a.id, {
      bookingDate: "2026-10-08",
      amount: m(100),
    });
    const week = (
      await netWorthSeries(u.id, {
        from: "2026-10-01",
        to: TODAY,
        step: "week",
        today: TODAY,
      })
    )[0]!;
    expect(week.points.map((p) => [p.date, p.amount])).toEqual([
      ["2026-10-01", 0],
      ["2026-10-08", 100],
      ["2026-10-15", 100],
    ]);
    const day = (
      await netWorthSeries(u.id, {
        from: "2026-10-14",
        to: TODAY,
        step: "day",
        today: TODAY,
      })
    )[0]!;
    expect(day.points).toHaveLength(2);
  });

  it("keeps an archived account in the dates before it was archived", async () => {
    const u = await createTestUser();
    const other = await createTestUser();
    const kept = await seedAccount(u.id, {
      name: "Kept",
      openingBalance: m(100),
    });
    const old = await seedAccount(u.id, {
      name: "Old",
      openingBalance: m(1000),
      openingDate: "2026-01-01",
    });
    const foreign = await seedAccount(other.id, { openingBalance: m(5000) });
    expect(kept.id).not.toBe(old.id);
    const { archiveAccount } = await import("$lib/server/ledger");
    await archiveAccount(u.id, old.id);
    await archiveAccount(other.id, foreign.id);
    await getDB()
      .update(accounts)
      .set({ archivedAt: new Date("2026-08-20T10:00:00") })
      .where(eq(accounts.id, old.id));
    const series = (
      await netWorthSeries(u.id, {
        from: "2026-07-31",
        to: "2026-09-30",
        step: "month",
        today: TODAY,
      })
    )[0]!;
    expect(series.points.map((p) => [p.date, p.amount])).toEqual([
      ["2026-07-31", 1100],
      ["2026-08-31", 100],
      ["2026-09-30", 100],
    ]);
  });

  it("sets archivedAt when archiving and clears it when unarchiving", async () => {
    const u = await createTestUser();
    const a = await seedAccount(u.id);
    const { archiveAccount, unarchiveAccount } =
      await import("$lib/server/ledger");
    const before = Date.now();
    await archiveAccount(u.id, a.id);
    const row = async () =>
      (await getDB().select().from(accounts).where(eq(accounts.id, a.id)))[0]!;
    expect((await row()).archivedAt!.getTime()).toBeGreaterThanOrEqual(before);
    await unarchiveAccount(u.id, a.id);
    expect((await row()).archivedAt).toBeNull();
  });

  it("returns an empty list without accounts and finds the earliest date", async () => {
    const u = await createTestUser();
    expect(await netWorthSeries(u.id, { today: TODAY })).toEqual([]);
    expect(await earliestDataDate(u.id)).toBeNull();
    const a = await seedAccount(u.id, { openingDate: "2025-05-01" });
    await seedImportedTransaction(u.id, a.id, { bookingDate: "2025-03-15" });
    expect(await earliestDataDate(u.id)).toBe("2025-03-15");
  });

  it("starts the range at an archived account that holds the earliest data", async () => {
    const u = await createTestUser();
    const kept = await seedAccount(u.id, { openingDate: "2026-02-01" });
    const old = await seedAccount(u.id, { openingDate: "2025-06-01" });
    await seedImportedTransaction(u.id, kept.id, { bookingDate: "2026-03-01" });
    await seedImportedTransaction(u.id, old.id, { bookingDate: "2025-07-10" });
    const { archiveAccount } = await import("$lib/server/ledger");
    await archiveAccount(u.id, old.id);
    expect(await earliestDataDate(u.id)).toBe("2025-06-01");
  });

  it("finds the earliest date when every account is archived", async () => {
    const u = await createTestUser();
    const a = await seedAccount(u.id, { openingDate: "2025-06-01" });
    await seedImportedTransaction(u.id, a.id, { bookingDate: "2025-04-10" });
    const { archiveAccount } = await import("$lib/server/ledger");
    await archiveAccount(u.id, a.id);
    expect(await earliestDataDate(u.id)).toBe("2025-04-10");
  });

  it("ignores an archived account without an archive timestamp", async () => {
    const u = await createTestUser();
    const a = await seedAccount(u.id, { openingDate: "2025-06-01" });
    const { archiveAccount } = await import("$lib/server/ledger");
    await archiveAccount(u.id, a.id);
    await getDB()
      .update(accounts)
      .set({ archivedAt: null })
      .where(eq(accounts.id, a.id));
    expect(await earliestDataDate(u.id)).toBeNull();
  });

  it("does not see another user's earliest data", async () => {
    const u = await createTestUser();
    const other = await createTestUser();
    await seedAccount(other.id, { openingDate: "2020-01-01" });
    expect(await earliestDataDate(u.id)).toBeNull();
  });
});

describe("accountBalances", () => {
  useTestDB();

  it("reports balances, institution, masked IBAN and staleness", async () => {
    const u = await createTestUser();
    const other = await createTestUser();
    const fresh = await seedAccount(u.id, {
      name: "Fresh",
      iban: EXAMPLE_IBAN,
      openingBalance: m(1000),
    });
    await seedImport(u.id, fresh.id, {
      createdAt: new Date("2026-10-10T12:00:00"),
    });
    await seedImportedTransaction(u.id, fresh.id, {
      bookingDate: "2026-10-09",
      amount: m(-200),
    });
    const old = await seedAccount(u.id, { name: "Old import" });
    await seedImport(u.id, old.id, {
      createdAt: new Date("2026-08-01T12:00:00"),
    });
    const boundary = await seedAccount(u.id, { name: "Boundary" });
    await seedImport(u.id, boundary.id, {
      createdAt: new Date("2026-08-31T12:00:00"),
    });
    const pensionNew = await seedAccount(u.id, {
      name: "P new",
      type: "pension",
    });
    await createSnapshot(u.id, pensionNew.id, {
      date: "2026-07-01",
      amount: m(10),
    } as never);
    const pensionOld = await seedAccount(u.id, {
      name: "P old",
      type: "pension",
    });
    await createSnapshot(u.id, pensionOld.id, {
      date: "2026-05-01",
      amount: m(10),
    } as never);
    const future = await seedAccount(u.id, {
      name: "Future snap",
      type: "pension",
    });
    await createSnapshot(u.id, future.id, {
      date: "2026-12-01",
      amount: m(10),
    } as never);
    const empty = await seedAccount(u.id, { name: "Empty" });
    await seedAccount(other.id, { name: "Foreign" });

    const list = await accountBalances(u.id, TODAY);
    const by = Object.fromEntries(list.map((a) => [a.name, a]));
    expect(Object.keys(by).sort()).toEqual([
      "Boundary",
      "Empty",
      "Fresh",
      "Future snap",
      "Old import",
      "P new",
      "P old",
    ]);
    expect(by.Fresh).toMatchObject({
      balance: 800,
      lastBookingDate: "2026-10-09",
      stale: false,
      staleDays: 5,
    });
    expect(by.Fresh!.iban).toBe(EXAMPLE_IBAN);
    expect(by["Old import"]).toMatchObject({ stale: true, staleDays: 75 });
    // exactly 45 days is not yet stale
    expect(by.Boundary).toMatchObject({ stale: false, staleDays: 45 });
    expect(by["P new"]).toMatchObject({
      stale: false,
      staleDays: 106,
      lastSnapshotDate: "2026-07-01",
      lastImportAt: null,
    });
    expect(by["P old"]).toMatchObject({ stale: true, staleDays: 167 });
    expect(by["Future snap"]).toMatchObject({
      lastSnapshotDate: null,
      staleDays: null,
    });
    expect(by.Empty).toMatchObject({
      stale: false,
      staleDays: null,
      noData: true,
    });
    expect(by.Fresh!.noData).toBe(false);
    expect(by["P new"]!.noData).toBe(false);
    expect(empty.id).toBe(by.Empty!.id);

    const imports = await lastImports(u.id, TODAY);
    expect(imports.find((i) => i.accountName === "P old")!.stale).toBe(true);
  });

  it("counts a confirmed 'no new transactions' like an import", async () => {
    const u = await createTestUser();
    const { markAccountChecked } = await import("$lib/server/ledger/accounts");
    const quiet = await seedAccount(u.id, { name: "Quiet" });
    await seedImport(u.id, quiet.id, {
      createdAt: new Date("2026-08-01T12:00:00"),
    });
    const [before] = await accountBalances(u.id, TODAY);
    expect(before).toMatchObject({ stale: true, staleDays: 75 });

    await markAccountChecked(u.id, quiet.id, new Date("2026-10-12T12:00:00"));
    const [checked] = await accountBalances(u.id, TODAY);
    expect(checked).toMatchObject({
      stale: false,
      staleDays: 3,
      lastCheckedAt: new Date("2026-10-12T12:00:00").getTime(),
    });
    // The confirmation ages like an import does.
    expect((await accountBalances(u.id, "2026-12-15"))[0]).toMatchObject({
      stale: true,
      staleDays: 64,
    });
    expect((await listChanges(u.id, {})).items.map((c) => c.action)).toContain(
      "account.check",
    );

    // An account that was never imported is not checked for imports.
    const manual = await seedAccount(u.id, { name: "Manual" });
    await markAccountChecked(u.id, manual.id, new Date("2026-10-12T12:00:00"));
    const byName = Object.fromEntries(
      (await accountBalances(u.id, TODAY)).map((a) => [a.name, a]),
    );
    expect(byName.Manual).toMatchObject({ stale: false, staleDays: null });

    const { archiveAccount } = await import("$lib/server/ledger");
    await archiveAccount(u.id, quiet.id);
    await expect(markAccountChecked(u.id, quiet.id)).rejects.toThrow(
      /archived/,
    );
  });

  it("omits archived accounts", async () => {
    const u = await createTestUser();
    const a = await seedAccount(u.id);
    const { archiveAccount } = await import("$lib/server/ledger");
    await archiveAccount(u.id, a.id);
    expect(await accountBalances(u.id, TODAY)).toEqual([]);
  });
});

describe("monthSummary", () => {
  useTestDB();

  it("buckets by the account currency and keeps other users' IBANs out of the transfer rule", async () => {
    const u = await createTestUser();
    const other = await createTestUser();
    const a = await seedAccount(u.id, { iban: EXAMPLE_IBAN });
    await seedAccount(other.id, { iban: EXAMPLE_IBAN_OTHER });
    await seedImportedTransaction(u.id, a.id, {
      bookingDate: "2026-10-03",
      amount: m(-400),
      currency: "EUR",
      counterpartyIban: EXAMPLE_IBAN_OTHER,
    });
    const s = await monthSummary(u.id, { month: "2026-10" });
    expect(s.totals).toEqual([
      { currency: "CHF", income: 0, expenses: 400, net: -400 },
    ]);
  });

  it("splits income and expenses per currency at month boundaries", async () => {
    const u = await createTestUser();
    const chf = await seedAccount(u.id);
    const eur = await seedAccount(u.id, { name: "Eur", currency: "EUR" });
    const tx = async (
      accountId: string,
      bookingDate: string,
      amount: number,
      currency = "CHF",
    ) =>
      seedImportedTransaction(u.id, accountId, {
        bookingDate,
        amount: m(amount),
        currency,
      });
    await tx(chf.id, "2026-09-30", 100000);
    await tx(chf.id, "2026-09-30", -4000);
    await tx(chf.id, "2026-10-01", 50000);
    await tx(chf.id, "2026-10-31", -1234);
    await tx(chf.id, "2026-10-15", -766);
    await tx(chf.id, "2026-11-01", -99999);
    await tx(chf.id, "2026-08-31", -99999);
    await tx(eur.id, "2026-10-05", -300, "EUR");

    const s = await monthSummary(u.id, { month: "2026-10" });
    expect(s.previousMonth).toBe("2026-09");
    expect(s.totals).toEqual([
      { currency: "CHF", income: 50000, expenses: 2000, net: 48000 },
      { currency: "EUR", income: 0, expenses: 300, net: -300 },
    ]);
    expect(s.previousTotals).toEqual([
      { currency: "CHF", income: 100000, expenses: 4000, net: 96000 },
      { currency: "EUR", income: 0, expenses: 0, net: 0 },
    ]);
  });

  it("wraps across years and handles February", async () => {
    const u = await createTestUser();
    const a = await seedAccount(u.id);
    await seedImportedTransaction(u.id, a.id, {
      bookingDate: "2025-12-31",
      amount: m(-10),
    });
    await seedImportedTransaction(u.id, a.id, {
      bookingDate: "2026-02-28",
      amount: m(-20),
    });
    const jan = await monthSummary(u.id, { month: "2026-01" });
    expect(jan.previousMonth).toBe("2025-12");
    expect(jan.previousTotals[0]!.expenses).toBe(10);
    expect(
      (await monthSummary(u.id, { month: "2026-02" })).totals[0]!.expenses,
    ).toBe(20);
  });

  it("excludes transfers between own accounts", async () => {
    const u = await createTestUser();
    const a = await seedAccount(u.id, { name: "A", iban: EXAMPLE_IBAN });
    const b = await seedAccount(u.id, { name: "B", iban: EXAMPLE_IBAN_OTHER });
    const c = await seedAccount(u.id, { name: "C", iban: null });
    const base = { bookingDate: "2026-10-03" };
    await seedImportedTransaction(u.id, a.id, {
      ...base,
      amount: m(-5000),
      counterpartyIban: " ch44 3199 9123 0008 8901 2 ",
    });
    await seedImportedTransaction(u.id, b.id, {
      ...base,
      amount: m(5000),
      counterpartyIban: EXAMPLE_IBAN,
    });
    // external counterparty still counts
    await seedImportedTransaction(u.id, c.id, {
      ...base,
      amount: m(-70),
      counterpartyIban: FOREIGN_IBANS[0],
    });
    const s = await monthSummary(u.id, { month: "2026-10" });
    expect(s.totals).toEqual([
      { currency: "CHF", income: 0, expenses: 70, net: -70 },
    ]);
  });

  it("counts the payments of archived accounts, in both months, and no other users", async () => {
    const u = await createTestUser();
    const other = await createTestUser();
    const a = await seedAccount(u.id);
    const old = await seedAccount(u.id, { name: "Old" });
    const foreign = await seedAccount(other.id);
    const { archiveAccount } = await import("$lib/server/ledger");
    await seedImportedTransaction(u.id, a.id, {
      bookingDate: "2026-10-03",
      amount: m(-100),
    });
    await seedImportedTransaction(u.id, old.id, {
      bookingDate: "2026-10-03",
      amount: m(-900),
    });
    await seedImportedTransaction(u.id, old.id, {
      bookingDate: "2026-09-25",
      amount: m(7000),
    });
    await archiveAccount(u.id, old.id);
    await seedImportedTransaction(other.id, foreign.id, {
      bookingDate: "2026-10-03",
      amount: m(-5000),
    });
    const s = await monthSummary(u.id, { month: "2026-10" });
    expect(s.totals).toEqual([
      { currency: "CHF", income: 0, expenses: 1000, net: -1000 },
    ]);
    expect(s.previousTotals).toEqual([
      { currency: "CHF", income: 7000, expenses: 0, net: 7000 },
    ]);
    expect((await monthSummary(u.id, { month: "2024-01" })).totals).toEqual([]);
  });
});

describe("billsSummary and unmatchedTransactions", () => {
  useTestDB();

  it("groups bills with totals per currency and lists upcoming ones", async () => {
    const u = await createTestUser();
    await seedBill(u.id, { dueDate: addDays(TODAY, -3), amount: m(10000) });
    await seedBill(u.id, { dueDate: addDays(TODAY, -1), amount: m(2500) });
    await seedBill(u.id, {
      dueDate: addDays(TODAY, -1),
      amount: m(700),
      currency: "EUR",
    });
    await seedBill(u.id, { dueDate: addDays(TODAY, 5), amount: m(3000) });
    await seedBill(u.id, { dueDate: addDays(TODAY, 14), amount: m(1000) });
    await seedBill(u.id, { dueDate: addDays(TODAY, 15), amount: m(4000) });
    await seedBill(u.id, { dueDate: addDays(TODAY, 40), amount: m(5000) });
    await seedBill(u.id, { dueDate: addDays(TODAY, 50), amount: m(6000) });
    await seedBill(u.id, { dueDate: null, amount: null });
    await seedBill(u.id, {
      kind: "credit_note",
      amount: m(1500),
      dueDate: null,
    });
    await seedBill(u.id, { dueDate: addDays(TODAY, 1), amount: m(1) });
    const s = await billsSummary(u.id, TODAY);
    expect(s.overdue.count).toBe(3);
    expect(s.overdue.totals).toEqual([
      { currency: "CHF", amount: 12500 },
      { currency: "EUR", amount: 700 },
    ]);
    expect(s.dueSoon.count).toBe(3);
    expect(s.dueSoon.totals).toEqual([{ currency: "CHF", amount: 4001 }]);
    expect(s.awaitingRefund).toMatchObject({
      count: 1,
      totals: [{ currency: "CHF", amount: 1500 }],
    });
    expect(s.upcoming).toHaveLength(5);
    expect(s.upcoming.map((b) => b.dueDate)).toEqual([
      addDays(TODAY, 1),
      addDays(TODAY, 5),
      addDays(TODAY, 14),
      addDays(TODAY, 15),
      addDays(TODAY, 40),
    ]);
    expect(await overdueBillCount(u.id, TODAY)).toBe(3);
  });

  it("counts overpaid invoices as refunds and open-amount bills without a total", async () => {
    const u = await createTestUser();
    const a = await seedAccount(u.id);
    const bill = await seedBill(u.id, {
      amount: m(1000),
      dueDate: addDays(TODAY, 3),
    });
    const tx = await seedImportedTransaction(u.id, a.id, {
      bookingDate: addDays(TODAY, -1),
      amount: m(-1300),
    });
    await allocate(u.id, bill.id, tx.id, m(1300), "user");
    await seedBill(u.id, { amount: null, dueDate: addDays(TODAY, -2) });
    const s = await billsSummary(u.id, TODAY);
    expect(s.awaitingRefund.totals).toEqual([{ currency: "CHF", amount: 300 }]);
    expect(s.overdue).toMatchObject({ count: 1, openAmountCount: 1 });
    expect(s.overdue.totals).toEqual([{ currency: "CHF", amount: 0 }]);
  });

  it("counts read-only suggestions without matching anything", async () => {
    const u = await createTestUser();
    const a = await seedAccount(u.id);
    await seedBill(u.id, {
      amount: m(10000),
      creditorIban: EXAMPLE_IBAN_OTHER,
      reference: EXAMPLE_QRR,
      referenceType: "QRR",
      dueDate: addDays(TODAY, 2),
      issueDate: addDays(TODAY, -20),
    });
    await seedImportedTransaction(u.id, a.id, {
      bookingDate: addDays(TODAY, -1),
      amount: m(-10000),
      reference: EXAMPLE_QRR,
      referenceType: "QRR",
    });
    expect((await billsSummary(u.id, TODAY)).unmatchedSuggestions).toBe(1);
    expect((await unmatchedTransactions(u.id, { today: TODAY })).count).toBe(1);
    // nothing was allocated by reading the summary
    expect((await billsSummary(u.id, TODAY)).unmatchedSuggestions).toBe(1);
  });

  it("leaves archived accounts out of the unmatched hint", async () => {
    const u = await createTestUser();
    const old = await seedAccount(u.id, { name: "Old" });
    await seedImportedTransaction(u.id, old.id, {
      bookingDate: addDays(TODAY, -1),
      amount: m(-500),
      reference: EXAMPLE_QRR,
      referenceType: "QRR",
    });
    await archiveAccountOn(u.id, old.id, TODAY);
    expect((await unmatchedTransactions(u.id, { today: TODAY })).count).toBe(0);
  });

  it("finds outgoing referenced payments without allocation", async () => {
    const u = await createTestUser();
    const other = await createTestUser();
    const a = await seedAccount(u.id);
    const foreign = await seedAccount(other.id);
    const ref = { referenceType: "SCOR" as const, reference: EXAMPLE_SCOR };
    const hit = async (date: string, amount = -500, over = {}) =>
      seedImportedTransaction(u.id, a.id, {
        bookingDate: date,
        amount: m(amount),
        ...ref,
        ...over,
      });
    await hit(addDays(TODAY, -1));
    await hit(addDays(TODAY, -60));
    await hit(addDays(TODAY, -61));
    await hit(addDays(TODAY, 1));
    await hit(addDays(TODAY, -2), 500);
    await hit(addDays(TODAY, -2), -500, {
      referenceType: null,
      reference: null,
    });
    const allocated = await hit(addDays(TODAY, -3));
    const bill = await seedBill(u.id, { amount: m(500) });
    await allocate(u.id, bill.id, allocated.id, m(500), "user");
    await seedImportedTransaction(other.id, foreign.id, {
      bookingDate: addDays(TODAY, -1),
      amount: m(-500),
      ...ref,
    });
    expect(await unmatchedTransactions(u.id, { today: TODAY })).toEqual({
      days: 60,
      count: 2,
    });
    expect(
      (await unmatchedTransactions(u.id, { days: 10, today: TODAY })).count,
    ).toBe(1);
  });
});

describe("dashboard", () => {
  useTestDB();

  it("assembles everything and scopes it to the user", async () => {
    const u = await createTestUser();
    const other = await createTestUser();
    const a = await seedAccount(u.id, {
      openingBalance: m(5000),
      openingDate: "2026-01-01",
    });
    await seedImportedTransaction(u.id, a.id, {
      bookingDate: "2026-10-02",
      amount: m(-1000),
    });
    const foreign = await seedAccount(other.id, { openingBalance: m(123456) });
    await seedBill(other.id, { dueDate: addDays(TODAY, -5) });
    await seedImportedTransaction(other.id, foreign.id, {
      bookingDate: "2026-10-02",
    });

    const d = await dashboard(u.id, TODAY);
    expect(d.range).toBe("12m");
    expect(d.netWorth.totals).toEqual([
      { currency: "CHF", balance: 4000, shareBalance: 4000, accountCount: 1 },
    ]);
    expect(d.netWorth.series[0]!.points.at(-1)!.amount).toBe(4000);
    expect(d.accounts).toHaveLength(1);
    expect(d.month.totals[0]!.expenses).toBe(1000);
    expect(d.bills.overdue.count).toBe(0);
    expect(d.overdueBills).toBe(0);
    expect(d.imports).toHaveLength(1);
    expect(d.staleAccounts).toBe(0);

    const all = await dashboard(u.id, TODAY, { range: "all" });
    expect(all.range).toBe("all");
    expect(all.netWorth.from).toBe("2026-01-01");
    expect((await dashboard(u.id, TODAY, { range: "3m" })).netWorth.step).toBe(
      "week",
    );
    expect((await dashboard(other.id, TODAY)).overdueBills).toBe(1);
  });

  it("works for a user without data", async () => {
    const u = await createTestUser();
    const d = await dashboard(u.id, TODAY, { range: "all" });
    expect(d.netWorth.series).toEqual([]);
    expect(d.accounts).toEqual([]);
    expect(d.month.totals).toEqual([]);
    expect(d.unmatched.count).toBe(0);
  });
});
