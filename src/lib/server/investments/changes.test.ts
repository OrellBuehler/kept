import { describe, expect, it, vi } from "vitest";
import { minor } from "$lib/money";
import { parseFixed } from "$lib/quantity";
import {
  fxRates,
  getDB,
  marketDataSettings,
  securities,
  securityPrices,
  trades,
} from "$lib/server/db";
import { createTestUser } from "$lib/testing/auth";
import {
  asWeb,
  describeChanges,
  entriesOf,
  shownRows,
  type ChangeCase,
} from "$lib/testing/change-log";
import { useTestDB } from "$lib/testing/db";
import {
  seedManualPrice,
  seedSecurity,
  seedTrade,
} from "$lib/testing/investments";
import { seedAccount } from "$lib/testing/ledger";
import {
  deletePrice,
  setManualPrice,
  upsertFxRates,
  upsertProviderPrices,
} from "./prices";
import {
  refreshPrices,
  setMarketDataEnabled,
  setQuoteProvider,
} from "./provider";
import { createSecurity, deleteSecurity, updateSecurity } from "./securities";
import { createTrade, deleteTrade, updateTrade } from "./trades";

const logFails = vi.hoisted(() => ({ on: false }));
vi.mock("$lib/server/audit/record", async (original) => {
  const real = await original<typeof import("$lib/server/audit/record")>();
  const check = () => {
    if (logFails.on) throw new Error("log failed");
  };
  return {
    ...real,
    recordChange: async (...args: Parameters<typeof real.recordChange>) => {
      check();
      return await real.recordChange(...args);
    },
    recordUpdate: async (...args: Parameters<typeof real.recordUpdate>) => {
      check();
      return await real.recordUpdate(...args);
    },
  };
});

useTestDB();

const fund = {
  name: "Example World ETF",
  kind: "etf" as const,
  isin: null,
  symbol: null,
  currency: "CHF",
};

const price = (value: string, date = "2024-02-01") => ({
  date,
  price: parseFixed(value),
});

async function holding(userId: string) {
  const account = await seedAccount(userId, {
    name: "Depot",
    type: "investment",
  });
  const security = await seedSecurity(userId);
  return { account, security };
}

async function bought(userId: string) {
  const h = await holding(userId);
  const trade = await seedTrade(userId, h.account.id, h.security.id, {
    amount: 100_500,
    fees: 500,
  });
  return { ...h, trade };
}

const tradeInput = (securityId: string, over: { amount?: number } = {}) => ({
  securityId,
  date: "2024-01-15",
  side: "buy" as const,
  quantity: parseFixed("10"),
  price: parseFixed("100"),
  fees: minor(500),
  amount: minor(over.amount ?? 100_500),
  note: null,
  splitNew: null,
  splitOld: null,
});

const boughtFields = (accountId: string, securityId: string) => ({
  accountId,
  ...tradeInput(securityId),
});

const cases: ChangeCase[] = [
  {
    action: "security.create",
    async arrange(userId) {
      return {
        act: () => createSecurity(userId, fund),
        expected: (r: { id: string }) => ({
          entityId: r.id,
          summary: fund.name,
          before: null,
          after: fund,
        }),
      };
    },
  },
  {
    action: "security.update",
    async arrange(userId) {
      const s = await seedSecurity(userId);
      return {
        act: () => updateSecurity(userId, s.id, { ...fund, name: "Renamed" }),
        expected: () => ({
          entityId: s.id,
          summary: "Renamed",
          before: { name: "Example World ETF" },
          after: { name: "Renamed" },
        }),
      };
    },
  },
  {
    action: "security.delete",
    async arrange(userId) {
      const s = await seedSecurity(userId);
      const p = await seedManualPrice(userId, s.id, "2024-02-01", "12.5");
      return {
        act: () => deleteSecurity(userId, s.id),
        expected: () => ({
          entityId: s.id,
          summary: fund.name,
          before: {
            ...fund,
            createdAt: expect.any(Number),
            prices: [{ id: p.id, date: p.date, price: p.price }],
          },
          after: null,
        }),
      };
    },
  },
  {
    action: "trade.create",
    async arrange(userId) {
      const { account, security } = await holding(userId);
      return {
        act: () => createTrade(userId, account.id, tradeInput(security.id)),
        expected: (r: { id: string }) => ({
          entityId: r.id,
          summary: "Example World ETF, 2024-01-15",
          before: null,
          after: boughtFields(account.id, security.id),
        }),
      };
    },
  },
  {
    action: "trade.update",
    async arrange(userId) {
      const { security, trade } = await bought(userId);
      return {
        act: () =>
          updateTrade(
            userId,
            trade.id,
            tradeInput(security.id, { amount: 101_000 }),
          ),
        expected: () => ({
          entityId: trade.id,
          before: { amount: 100_500 },
          after: { amount: 101_000 },
        }),
      };
    },
  },
  {
    action: "trade.delete",
    async arrange(userId) {
      const { account, security, trade } = await bought(userId);
      return {
        act: () => deleteTrade(userId, trade.id),
        expected: () => ({
          entityId: trade.id,
          summary: "Example World ETF, 2024-01-15",
          before: {
            ...boughtFields(account.id, security.id),
            currency: "CHF",
            securityCurrency: "CHF",
            createdAt: expect.any(Number),
            seq: expect.any(Number),
          },
          after: null,
        }),
      };
    },
  },
  {
    action: "security_price.create",
    async arrange(userId) {
      const s = await seedSecurity(userId);
      return {
        act: () => setManualPrice(userId, s.id, price("12.5")),
        expected: (r: { id: string }) => ({
          entityId: r.id,
          summary: "Example World ETF, 2024-02-01",
          before: null,
          after: { securityId: s.id, ...price("12.5"), currency: "CHF" },
        }),
      };
    },
  },
  {
    action: "security_price.update",
    async arrange(userId) {
      const s = await seedSecurity(userId);
      const p = await seedManualPrice(userId, s.id, "2024-02-01", "12.5");
      return {
        act: () => setManualPrice(userId, s.id, price("13")),
        expected: () => ({
          entityId: p.id,
          before: { price: parseFixed("12.5") },
          after: { price: parseFixed("13") },
        }),
      };
    },
  },
  {
    action: "security_price.delete",
    async arrange(userId) {
      const s = await seedSecurity(userId);
      const p = await seedManualPrice(userId, s.id, "2024-02-01", "12.5");
      return {
        act: () => deletePrice(userId, p.id),
        expected: () => ({
          entityId: p.id,
          summary: "Example World ETF, 2024-02-01",
          before: {
            securityId: s.id,
            ...price("12.5"),
            currency: "CHF",
            createdAt: expect.any(Number),
          },
          after: null,
        }),
      };
    },
  },
  {
    action: "market_data_setting.update",
    async arrange(userId) {
      return {
        act: () => setMarketDataEnabled(userId, true),
        expected: () => ({
          entityId: userId,
          before: { enabled: false },
          after: { enabled: true },
        }),
      };
    },
  },
];

describeChanges(cases, {
  dump: async () => ({
    securities: await getDB().select().from(securities),
    trades: await getDB().select().from(trades),
    prices: await getDB().select().from(securityPrices),
    settings: await getDB().select().from(marketDataSettings),
  }),
  failLog: (on) => {
    logFails.on = on;
  },
});

describe("an edited trade in the log", () => {
  it("shows its amounts in the account currency, and the account not as a change", async () => {
    const u = await createTestUser();
    const { security, trade } = await bought(u.id);
    await updateTrade(
      u.id,
      trade.id,
      tradeInput(security.id, { amount: 101_000 }),
    );
    const [entry] = await entriesOf(u.id);
    expect(await shownRows(u.id, entry!)).toEqual([
      {
        field: "amount",
        label: "Amount",
        before: "CHF 100500",
        after: "CHF 101000",
      },
    ]);
  });

  it("names the other security it moved to, and not the unchanged price currency", async () => {
    const u = await createTestUser();
    const { trade } = await bought(u.id);
    const bonds = await seedSecurity(u.id, { name: "Example Bond ETF" });
    await updateTrade(u.id, trade.id, tradeInput(bonds.id));
    const [entry] = await entriesOf(u.id);
    expect(await shownRows(u.id, entry!)).toEqual([
      {
        field: "securityId",
        label: "Security",
        before: "Example World ETF",
        after: "Example Bond ETF",
      },
    ]);
  });
});

describe("what the log leaves out", () => {
  it("records nothing for fetched prices and exchange rates", async () => {
    const u = await createTestUser();
    const { security } = await bought(u.id);
    await updateSecurity(u.id, security.id, { ...fund, symbol: "EXMPL.SW" });
    await setMarketDataEnabled(u.id, true);
    const before = await entriesOf(u.id);

    await upsertProviderPrices(u.id, security.id, [price("101")]);
    await upsertFxRates(u.id, [
      {
        base: "USD",
        quote: "CHF",
        date: "2024-02-01",
        rate: parseFixed("0.9"),
      },
    ]);
    setQuoteProvider({
      history: async () => ({
        currency: "CHF",
        points: [price("102", "2024-02-02")],
      }),
      fx: async () => [],
      search: async () => [],
    });
    try {
      const result = await asWeb(u, () => refreshPrices(u.id, "2024-02-03"));
      expect(result.prices).toBe(1);
    } finally {
      setQuoteProvider(null);
    }
    expect(await getDB().select().from(fxRates)).toHaveLength(1);
    expect(await entriesOf(u.id)).toEqual(before);
  });

  it("records nothing for a save that changes nothing or is refused", async () => {
    const u = await createTestUser();
    const { security, trade } = await bought(u.id);
    await seedManualPrice(u.id, security.id, "2024-02-01", "12.5");
    const before = await entriesOf(u.id);

    await updateTrade(u.id, trade.id, tradeInput(security.id));
    await updateSecurity(u.id, security.id, fund);
    await setManualPrice(u.id, security.id, price("12.5"));
    await setMarketDataEnabled(u.id, false);
    await expect(deleteSecurity(u.id, security.id)).rejects.toThrow(
      "while it has trades",
    );
    expect(await entriesOf(u.id)).toEqual(before);
  });
});
