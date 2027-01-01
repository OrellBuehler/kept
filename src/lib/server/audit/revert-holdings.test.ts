import { eq } from "drizzle-orm";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { minor } from "$lib/money";
import { parseFixed } from "$lib/quantity";
import { accounts, changeLog, getDB, securities, trades } from "$lib/server/db";
import { deletePrice, listPrices } from "$lib/server/investments/prices";
import { setMarketDataEnabled } from "$lib/server/investments/provider";
import {
  deleteSecurity,
  getSecurity,
  listSecurities,
  updateSecurity,
} from "$lib/server/investments/securities";
import {
  deleteTrade,
  listTrades,
  updateTrade,
} from "$lib/server/investments/trades";
import {
  addManualContribution,
  deleteContribution,
  listContributions,
  updateDetectedContribution,
  updateManualContribution,
} from "$lib/server/pillar3a/contributions";
import {
  closePortfolio,
  createPortfolio,
  deletePortfolio,
  getPortfolio,
  listPortfolios,
  reopenPortfolio,
  updatePortfolio,
} from "$lib/server/pillar3a/portfolios";
import type {
  ManualContributionInput,
  PortfolioInput,
} from "$lib/server/pillar3a/schemas";
import {
  deleteValue,
  listValues,
  setValues,
} from "$lib/server/pillar3a/values";
import { setYearSetting } from "$lib/server/pillar3a/years";
import { createTestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import {
  seedManualPrice,
  seedSecurity,
  seedTrade,
} from "$lib/testing/investments";
import { seedAccount, seedImportedTransaction } from "$lib/testing/ledger";
import {
  makeQrr,
  seedPillar3aAccount,
  seedPortfolio,
} from "$lib/testing/pillar3a";
import { listChanges } from "./list";
import { isRevertible, revertChange } from "./revert";

useTestDB();

const newest = async (userId: string) =>
  (await listChanges(userId, { limit: 1 })).items[0]!;

/** The entry of an action, newest first. */
async function entryOf(userId: string, action: string) {
  const all = (await listChanges(userId, { limit: 200 })).items;
  const found = all.find((e) => e.action === action);
  expect(found, action).toBeDefined();
  return found!;
}

const undo = async (userId: string, action: string) =>
  await revertChange(userId, (await entryOf(userId, action)).id);

const conflictWith = (message: string | RegExp) =>
  expect.objectContaining({
    reason: "conflict",
    message: expect.stringMatching(message),
  });

async function holding() {
  const u = await createTestUser();
  const account = await seedAccount(u.id, {
    name: "Depot",
    type: "investment",
  });
  const security = await seedSecurity(u.id);
  return { u, account, security };
}

const tradeInput = (securityId: string, qty = "10") => ({
  securityId,
  date: "2024-01-15",
  side: "buy" as const,
  quantity: parseFixed(qty),
  price: parseFixed("100"),
  fees: minor(0),
  amount: minor(100_000),
  note: null,
  splitNew: null,
  splitOld: null,
});

const securityInput = (over: { name?: string; currency?: string } = {}) => ({
  name: "Example World ETF",
  kind: "etf" as const,
  isin: null,
  symbol: null,
  currency: "CHF",
  ...over,
});

describe("revert: trades", () => {
  it("removes a created trade", async () => {
    const { u, account, security } = await holding();
    await seedTrade(u.id, account.id, security.id, { amount: 100_000 });
    const { entry, reverted } = await undo(u.id, "trade.create");
    expect(entry).toMatchObject({
      action: "trade.delete",
      revertOfEntryId: reverted.id,
    });
    expect(await listTrades(u.id, account.id)).toEqual([]);
  });

  it("sets an edited trade back", async () => {
    const { u, account, security } = await holding();
    const t = await seedTrade(u.id, account.id, security.id, {
      amount: 100_000,
    });
    await updateTrade(u.id, t.id, tradeInput(security.id, "12"));
    const { entry } = await undo(u.id, "trade.update");
    expect(entry).toMatchObject({
      action: "trade.update",
      before: { quantity: parseFixed("12") },
      after: { quantity: parseFixed("10") },
    });
    expect((await listTrades(u.id, account.id))[0]!.quantity).toBe(
      parseFixed("10"),
    );
  });

  it("restores a deleted trade under its id and place", async () => {
    const { u, account, security } = await holding();
    const t = await seedTrade(u.id, account.id, security.id, {
      amount: 100_000,
    });
    await seedTrade(u.id, account.id, security.id, { amount: 100_000 });
    const rows = await getDB().select().from(trades).where(eq(trades.id, t.id));
    const order = (await listTrades(u.id, account.id)).map((x) => x.id);
    await deleteTrade(u.id, t.id);
    const { entry } = await undo(u.id, "trade.delete");
    expect(entry).toMatchObject({ action: "trade.create", entityId: t.id });
    expect((await listTrades(u.id, account.id)).map((x) => x.id)).toEqual(
      order,
    );
    const [restored] = await getDB()
      .select()
      .from(trades)
      .where(eq(trades.id, t.id));
    expect(restored).toMatchObject({
      createdAt: rows[0]!.createdAt,
      seq: rows[0]!.seq,
      amount: 100_000,
    });
  });

  it("refuses when the trade was changed since", async () => {
    const { u, account, security } = await holding();
    const t = await seedTrade(u.id, account.id, security.id, {
      amount: 100_000,
    });
    await updateTrade(u.id, t.id, tradeInput(security.id, "12"));
    await expect(undo(u.id, "trade.create")).rejects.toEqual(
      conflictWith(/changed after this entry \(quantity\)/),
    );
    await expect(listTrades(u.id, account.id)).resolves.toHaveLength(1);
  });

  it("refuses to leave a negative holding", async () => {
    const { u, account, security } = await holding();
    await seedTrade(u.id, account.id, security.id, { amount: 100_000 });
    const buy = await newest(u.id);
    await seedTrade(u.id, account.id, security.id, {
      side: "sell",
      date: "2024-03-01",
      qty: "5",
      amount: 50_000,
    });
    await expect(revertChange(u.id, buy.id)).rejects.toEqual(
      conflictWith("negative holding"),
    );
    expect(await listTrades(u.id, account.id)).toHaveLength(2);
  });

  it("asks for the security back before the trade, and then restores both", async () => {
    const { u, account, security } = await holding();
    const t = await seedTrade(u.id, account.id, security.id, {
      amount: 100_000,
    });
    await deleteTrade(u.id, t.id);
    await deleteSecurity(u.id, security.id);
    await expect(undo(u.id, "trade.delete")).rejects.toEqual(
      conflictWith("Undo its deletion first"),
    );
    await undo(u.id, "security.delete");
    await undo(u.id, "trade.delete");
    expect((await listTrades(u.id, account.id)).map((x) => x.id)).toEqual([
      t.id,
    ]);
  });

  it("does not move a trade back to a security priced in another currency now", async () => {
    const { u, account, security } = await holding();
    const t = await seedTrade(u.id, account.id, security.id, {
      amount: 100_000,
    });
    const bonds = await seedSecurity(u.id, { name: "Example Bond ETF" });
    await updateTrade(u.id, t.id, tradeInput(bonds.id));
    await updateSecurity(u.id, security.id, securityInput({ currency: "USD" }));
    await expect(undo(u.id, "trade.update")).rejects.toEqual(
      conflictWith(/currency of the security changed/),
    );
    expect((await listTrades(u.id, account.id))[0]!.securityId).toBe(bonds.id);
  });

  it("moves a trade back to the security it came from", async () => {
    const { u, account, security } = await holding();
    const t = await seedTrade(u.id, account.id, security.id, {
      amount: 100_000,
    });
    const bonds = await seedSecurity(u.id, { name: "Example Bond ETF" });
    await updateTrade(u.id, t.id, tradeInput(bonds.id));
    await undo(u.id, "trade.update");
    expect((await listTrades(u.id, account.id))[0]!.securityId).toBe(
      security.id,
    );
  });

  it("undoes an edit recorded without the account and the price currency", async () => {
    const { u, account, security } = await holding();
    const t = await seedTrade(u.id, account.id, security.id, {
      amount: 100_000,
    });
    const bonds = await seedSecurity(u.id, { name: "Example Bond ETF" });
    await updateTrade(u.id, t.id, tradeInput(bonds.id));
    await getDB()
      .update(changeLog)
      .set({
        before: { securityId: security.id },
        after: { securityId: bonds.id },
      })
      .where(eq(changeLog.id, (await newest(u.id)).id));
    await undo(u.id, "trade.update");
    expect((await listTrades(u.id, account.id))[0]!.securityId).toBe(
      security.id,
    );
  });

  it("refuses to restore into an account that changed currency", async () => {
    const { u, account, security } = await holding();
    const t = await seedTrade(u.id, account.id, security.id, {
      amount: 100_000,
    });
    await deleteTrade(u.id, t.id);
    await getDB()
      .update(accounts)
      .set({ currency: "EUR" })
      .where(eq(accounts.id, account.id));
    await expect(undo(u.id, "trade.delete")).rejects.toEqual(
      conflictWith("currency"),
    );
  });
});

describe("revert: securities", () => {
  it("removes a created security, but not one with prices entered since", async () => {
    const u = await createTestUser();
    const s = await seedSecurity(u.id);
    const created = await newest(u.id);
    const p = await seedManualPrice(u.id, s.id, "2024-02-01", "12.5");
    await expect(revertChange(u.id, created.id)).rejects.toEqual(
      conflictWith("Prices were entered"),
    );
    await deletePrice(u.id, p.id);
    await revertChange(u.id, created.id);
    expect(await listSecurities(u.id)).toEqual([]);
  });

  it("keeps a created security that has trades", async () => {
    const { u, account, security } = await holding();
    const created = await newest(u.id);
    await seedTrade(u.id, account.id, security.id, { amount: 100_000 });
    await expect(revertChange(u.id, created.id)).rejects.toEqual(
      conflictWith("while it has trades"),
    );
  });

  it("sets an edited security back, unless it was edited again", async () => {
    const u = await createTestUser();
    const s = await seedSecurity(u.id);
    await updateSecurity(u.id, s.id, securityInput({ name: "Second" }));
    const renamed = await newest(u.id);
    await updateSecurity(u.id, s.id, securityInput({ name: "Third" }));
    await expect(revertChange(u.id, renamed.id)).rejects.toEqual(
      conflictWith(/changed after this entry \(name\)/),
    );
    await undo(u.id, "security.update");
    expect((await getSecurity(u.id, s.id)).name).toBe("Second");
  });

  it("restores a deleted security with its manual prices", async () => {
    const u = await createTestUser();
    const s = await seedSecurity(u.id);
    await seedManualPrice(u.id, s.id, "2024-02-01", "12.5");
    await seedManualPrice(u.id, s.id, "2024-03-01", "13");
    const prices = await listPrices(u.id, s.id);
    await deleteSecurity(u.id, s.id);
    const { entry } = await undo(u.id, "security.delete");
    expect(entry.action).toBe("security.create");
    expect(await getSecurity(u.id, s.id)).toEqual(s);
    expect(await listPrices(u.id, s.id)).toEqual(prices);
  });
});

describe("revert: prices entered by hand", () => {
  async function priced() {
    const u = await createTestUser();
    const s = await seedSecurity(u.id);
    const p = await seedManualPrice(u.id, s.id, "2024-02-01", "12.5");
    return { u, s, p };
  }

  it("removes an entered price", async () => {
    const { u, s } = await priced();
    await undo(u.id, "security_price.create");
    expect(await listPrices(u.id, s.id)).toEqual([]);
  });

  it("sets a changed price back and refuses the older entry meanwhile", async () => {
    const { u, s, p } = await priced();
    const created = await newest(u.id);
    await seedManualPrice(u.id, s.id, "2024-02-01", "13");
    await expect(revertChange(u.id, created.id)).rejects.toEqual(
      conflictWith(/changed after this entry \(price\)/),
    );
    await undo(u.id, "security_price.update");
    expect(await listPrices(u.id, s.id)).toEqual([p]);
  });

  it("restores a deleted price, unless the date has one again", async () => {
    const { u, s, p } = await priced();
    await deletePrice(u.id, p.id);
    await undo(u.id, "security_price.delete");
    expect(await listPrices(u.id, s.id)).toEqual([p]);

    await deletePrice(u.id, p.id);
    const deleted = await newest(u.id);
    await seedManualPrice(u.id, s.id, "2024-02-01", "99");
    await expect(revertChange(u.id, deleted.id)).rejects.toEqual(
      conflictWith("for this date again"),
    );
  });

  it("refuses when the security is priced in another currency now", async () => {
    const { u, s, p } = await priced();
    await deletePrice(u.id, p.id);
    await getDB()
      .update(securities)
      .set({ currency: "USD" })
      .where(eq(securities.id, s.id));
    await expect(undo(u.id, "security_price.delete")).rejects.toEqual(
      conflictWith("another currency"),
    );
  });
});

const portfolioInput = (
  over: Partial<PortfolioInput> = {},
): PortfolioInput => ({
  name: "Portfolio A",
  number: null,
  strategy: null,
  depositReference: null,
  openedOn: null,
  sortOrder: null,
  ...over,
});

async function pension(over: Partial<PortfolioInput> = {}) {
  const u = await createTestUser();
  const account = await seedPillar3aAccount(u.id);
  const portfolio = await seedPortfolio(u.id, account.id, over);
  return { u, account, portfolio };
}

describe("revert: portfolios", () => {
  it("removes a created portfolio, but not one with values", async () => {
    const { u, account, portfolio } = await pension();
    const created = await newest(u.id);
    const [value] = await setValues(u.id, account.id, "2026-06-30", [
      { portfolioId: portfolio.id, amount: minor(1000) },
    ]);
    await expect(revertChange(u.id, created.id)).rejects.toEqual(
      conflictWith("values or contributions"),
    );
    await deleteValue(u.id, value!.id);
    await revertChange(u.id, created.id);
    expect(await listPortfolios(u.id)).toEqual([]);
  });

  it("sets an edited portfolio back, unless it was edited again", async () => {
    const { u, portfolio } = await pension();
    await updatePortfolio(u.id, portfolio.id, portfolioInput({ name: "B" }));
    const renamed = await newest(u.id);
    await updatePortfolio(u.id, portfolio.id, portfolioInput({ name: "C" }));
    await expect(revertChange(u.id, renamed.id)).rejects.toEqual(
      conflictWith(/changed after this entry \(name\)/),
    );
    await undo(u.id, "portfolio.update");
    expect((await getPortfolio(u.id, portfolio.id)).name).toBe("B");
  });

  it("undoes closing and reopening as each other", async () => {
    const { u, portfolio } = await pension();
    await closePortfolio(u.id, portfolio.id, {
      closedOn: "2026-06-30",
      closeReason: "age",
    });
    const closeUndone = await undo(u.id, "portfolio.close");
    expect(closeUndone.entry.action).toBe("portfolio.reopen");
    expect((await getPortfolio(u.id, portfolio.id)).closedOn).toBeNull();

    await closePortfolio(u.id, portfolio.id, {
      closedOn: "2026-07-31",
      closeReason: "wef",
    });
    await reopenPortfolio(u.id, portfolio.id);
    const reopenUndone = await undo(u.id, "portfolio.reopen");
    expect(reopenUndone.entry.action).toBe("portfolio.close");
    expect(await getPortfolio(u.id, portfolio.id)).toMatchObject({
      closedOn: "2026-07-31",
      closeReason: "wef",
    });
  });

  it("restores a deleted portfolio, unless its reference is taken", async () => {
    const reference = makeQrr(7);
    const { u, account, portfolio } = await pension({
      depositReference: reference,
    });
    await deletePortfolio(u.id, portfolio.id);
    const deleted = await newest(u.id);
    const other = await createPortfolio(
      u.id,
      account.id,
      portfolioInput({ name: "Other", depositReference: reference }),
    );
    await expect(revertChange(u.id, deleted.id)).rejects.toEqual(
      conflictWith("already uses this reference"),
    );
    await deletePortfolio(u.id, other.id);
    await revertChange(u.id, deleted.id);
    expect(await getPortfolio(u.id, portfolio.id)).toEqual(portfolio);
  });
});

describe("revert: portfolio values", () => {
  async function valued() {
    const world = await pension();
    const [value] = await setValues(
      world.u.id,
      world.account.id,
      "2026-06-30",
      [{ portfolioId: world.portfolio.id, amount: minor(500_000) }],
    );
    const set = (amount: number) =>
      setValues(world.u.id, world.account.id, "2026-06-30", [
        { portfolioId: world.portfolio.id, amount: minor(amount) },
      ]);
    return { ...world, value: value!, set };
  }

  it("removes an entered value", async () => {
    const { u, portfolio } = await valued();
    await undo(u.id, "portfolio_value.create");
    expect(await listValues(u.id, portfolio.id)).toEqual([]);
  });

  it("sets a changed value back and refuses the older entry meanwhile", async () => {
    const { u, portfolio, value, set } = await valued();
    const created = await newest(u.id);
    await set(510_000);
    await expect(revertChange(u.id, created.id)).rejects.toEqual(
      conflictWith(/changed after this entry \(amount\)/),
    );
    await undo(u.id, "portfolio_value.update");
    expect(await listValues(u.id, portfolio.id)).toEqual([value]);
  });

  it("restores a deleted value, unless the date has one again", async () => {
    const { u, portfolio, value, set } = await valued();
    await deleteValue(u.id, value.id);
    await undo(u.id, "portfolio_value.delete");
    expect(await listValues(u.id, portfolio.id)).toEqual([value]);

    await deleteValue(u.id, value.id);
    const deleted = await newest(u.id);
    await set(1);
    await expect(revertChange(u.id, deleted.id)).rejects.toEqual(
      conflictWith("for this date again"),
    );
  });

  it("refuses to restore into a portfolio closed since or gone", async () => {
    const { u, portfolio, value } = await valued();
    await deleteValue(u.id, value.id);
    const deleted = await newest(u.id);
    await closePortfolio(u.id, portfolio.id, {
      closedOn: "2026-06-30",
      closeReason: "age",
    });
    await expect(revertChange(u.id, deleted.id)).rejects.toEqual(
      conflictWith("is closed"),
    );
    await deletePortfolio(u.id, portfolio.id);
    await expect(revertChange(u.id, deleted.id)).rejects.toEqual(
      conflictWith("Undo its deletion first"),
    );
  });
});

const manual = (
  portfolioId: string,
  over: Partial<ManualContributionInput> = {},
): ManualContributionInput => ({
  portfolioId,
  date: "2026-02-10",
  amount: minor(300_000),
  kind: "ordinary",
  gapYears: [],
  note: null,
  ...over,
});

const buyIn = { kind: "buy_in" as const, gapYears: [2025] };

describe("revert: contributions", () => {
  beforeEach(() => {
    vi.useFakeTimers({
      toFake: ["Date"],
      now: new Date("2026-10-05T10:00:00Z"),
    });
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  async function added(over: Partial<ManualContributionInput> = {}) {
    const world = await pension();
    const { contribution } = await addManualContribution(
      world.u.id,
      manual(world.portfolio.id, over),
    );
    return { ...world, id: contribution.id! };
  }

  it("removes an added contribution and frees its gap years", async () => {
    const { u, portfolio } = await added(buyIn);
    await undo(u.id, "pillar3a_contribution.create");
    expect(await listContributions(u.id)).toEqual([]);
    await addManualContribution(u.id, manual(portfolio.id, buyIn));
  });

  it("sets an edited contribution back with its gap years", async () => {
    const { u, portfolio, id } = await added(buyIn);
    await updateManualContribution(u.id, id, manual(portfolio.id));
    await undo(u.id, "pillar3a_contribution.update");
    expect(await listContributions(u.id)).toEqual([
      expect.objectContaining({ id, ...buyIn }),
    ]);
  });

  it("refuses when the contribution was changed since", async () => {
    const { u, portfolio, id } = await added();
    const created = await newest(u.id);
    await updateManualContribution(
      u.id,
      id,
      manual(portfolio.id, { amount: minor(1) }),
    );
    await expect(revertChange(u.id, created.id)).rejects.toEqual(
      conflictWith(/changed after this entry \(amount\)/),
    );
  });

  it("restores a deleted buy-in under its id", async () => {
    const { u, id } = await added(buyIn);
    await deleteContribution(u.id, { id });
    const { entry } = await undo(u.id, "pillar3a_contribution.delete");
    expect(entry.action).toBe("pillar3a_contribution.create");
    expect(await listContributions(u.id)).toEqual([
      expect.objectContaining({ id, ...buyIn }),
    ]);
  });

  it("refuses to restore a buy-in whose gap year was closed since", async () => {
    const { u, portfolio, id } = await added(buyIn);
    await deleteContribution(u.id, { id });
    const deleted = await newest(u.id);
    await addManualContribution(u.id, manual(portfolio.id, buyIn));
    await expect(revertChange(u.id, deleted.id)).rejects.toEqual(
      conflictWith("2025"),
    );
    expect(await listContributions(u.id)).toHaveLength(1);
  });

  async function detected() {
    const world = await pension({ depositReference: makeQrr(1) });
    const current = await seedAccount(world.u.id, { name: "Current" });
    const payment = await seedImportedTransaction(world.u.id, current.id, {
      reference: makeQrr(1),
      amount: minor(-100_000),
      bookingDate: "2026-03-01",
      currency: "CHF",
    });
    const save = (note: string) =>
      updateDetectedContribution(world.u.id, payment.id, {
        date: "2026-03-02",
        kind: "ordinary",
        gapYears: [],
        note,
      });
    const views = () => listContributions(world.u.id);
    return { ...world, payment, save, views };
  }

  it("takes the details off a payment again and puts them back", async () => {
    const { u, payment, save, views } = await detected();
    await save("first");
    const undone = await undo(u.id, "pillar3a_contribution.annotate");
    expect(undone.entry.action).toBe("pillar3a_contribution.delete");
    expect(await views()).toEqual([
      expect.objectContaining({ id: null, date: "2026-03-01", note: null }),
    ]);

    await save("second");
    await deleteContribution(u.id, { transactionId: payment.id });
    const restored = await undo(u.id, "pillar3a_contribution.delete");
    expect(restored.entry.action).toBe("pillar3a_contribution.annotate");
    expect(await views()).toEqual([
      expect.objectContaining({ date: "2026-03-02", note: "second" }),
    ]);
  });

  it("sets the edited details of a payment back", async () => {
    const { u, save, views } = await detected();
    await save("first");
    await save("second");
    await undo(u.id, "pillar3a_contribution.update");
    expect((await views())[0]!.note).toBe("first");
  });

  it("refuses to restore details entered again, or of a payment no longer seen", async () => {
    const { u, portfolio, payment, save } = await detected();
    await save("first");
    await deleteContribution(u.id, { transactionId: payment.id });
    const deleted = await newest(u.id);
    await save("second");
    await expect(revertChange(u.id, deleted.id)).rejects.toEqual(
      conflictWith("entered for this payment again"),
    );
    await deleteContribution(u.id, { transactionId: payment.id });
    await updatePortfolio(u.id, portfolio.id, portfolioInput());
    await expect(revertChange(u.id, deleted.id)).rejects.toEqual(
      conflictWith("no longer seen"),
    );
  });
});

describe("settings of investments and pillar 3a", () => {
  it("are recorded but not offered for undo", async () => {
    const u = await createTestUser();
    await setMarketDataEnabled(u.id, true);
    await setYearSetting(u.id, {
      year: 2026,
      deduction: "large",
      earnedIncome: null,
    });
    for (const action of [
      "market_data_setting.update",
      "pillar3a_year.update",
    ]) {
      const entry = await entryOf(u.id, action);
      expect(isRevertible(entry)).toBe(false);
      await expect(revertChange(u.id, entry.id)).rejects.toMatchObject({
        reason: "not_revertible",
      });
    }
  });
});
