import { expect, vi } from "vitest";
import { minor } from "$lib/money";
import {
  getDB,
  pillar3aBuyInYears,
  pillar3aContributions,
  pillar3aYears,
  portfolios,
  portfolioValues,
} from "$lib/server/db";
import { describeChanges, type ChangeCase } from "$lib/testing/change-log";
import { useTestDB } from "$lib/testing/db";
import { seedAccount, seedImportedTransaction } from "$lib/testing/ledger";
import {
  makeQrr,
  seedPillar3aAccount,
  seedPortfolio,
} from "$lib/testing/pillar3a";
import {
  addManualContribution,
  deleteContribution,
  updateDetectedContribution,
  updateManualContribution,
} from "./contributions";
import {
  closePortfolio,
  createPortfolio,
  deletePortfolio,
  reopenPortfolio,
  updatePortfolio,
} from "./portfolios";
import type { ManualContributionInput, PortfolioInput } from "./schemas";
import { deleteValue, setValues } from "./values";
import { setYearSetting } from "./years";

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

const TODAY = "2027-03-01";

const input: PortfolioInput = {
  name: "Portfolio A",
  number: null,
  strategy: null,
  depositReference: null,
  openedOn: null,
  sortOrder: null,
};

const manual = (
  portfolioId: string,
  over: Partial<ManualContributionInput> = {},
): ManualContributionInput => ({
  portfolioId,
  date: "2027-01-10",
  amount: minor(300_000),
  kind: "ordinary",
  gapYears: [],
  note: null,
  ...over,
});

async function portfolio(userId: string) {
  const account = await seedPillar3aAccount(userId);
  return { account, portfolio: await seedPortfolio(userId, account.id) };
}

async function valued(userId: string) {
  const p = await portfolio(userId);
  const [value] = await setValues(userId, p.account.id, "2026-06-30", [
    { portfolioId: p.portfolio.id, amount: minor(500_000) },
  ]);
  return { ...p, value: value! };
}

const valueFields = (portfolioId: string) => ({
  portfolioId,
  date: "2026-06-30",
  amount: 500_000,
  gain: null,
  gainBps: null,
  note: null,
});

const portfolioFields = (accountId: string) => ({
  accountId,
  name: "Portfolio A",
  number: null,
  strategy: null,
  depositReference: null,
  openedOn: null,
  closedOn: null,
  closeReason: null,
  sortOrder: 0,
});

const cases: ChangeCase[] = [
  {
    action: "portfolio.create",
    async arrange(userId) {
      const account = await seedPillar3aAccount(userId);
      return {
        act: () => createPortfolio(userId, account.id, input),
        expected: (r: { id: string }) => ({
          entityId: r.id,
          summary: "Portfolio A",
          before: null,
          after: portfolioFields(account.id),
        }),
      };
    },
  },
  {
    action: "portfolio.update",
    async arrange(userId) {
      const p = await portfolio(userId);
      return {
        act: () =>
          updatePortfolio(userId, p.portfolio.id, {
            ...input,
            name: "Renamed",
          }),
        expected: () => ({
          entityId: p.portfolio.id,
          summary: "Renamed",
          before: { name: "Portfolio A" },
          after: { name: "Renamed" },
        }),
      };
    },
  },
  {
    action: "portfolio.close",
    async arrange(userId) {
      const p = await portfolio(userId);
      return {
        act: () =>
          closePortfolio(userId, p.portfolio.id, {
            closedOn: "2026-06-30",
            closeReason: "age",
          }),
        expected: () => ({
          entityId: p.portfolio.id,
          before: { closedOn: null, closeReason: null },
          after: { closedOn: "2026-06-30", closeReason: "age" },
        }),
      };
    },
  },
  {
    action: "portfolio.reopen",
    async arrange(userId) {
      const p = await portfolio(userId);
      await closePortfolio(userId, p.portfolio.id, {
        closedOn: "2026-06-30",
        closeReason: "age",
      });
      return {
        act: () => reopenPortfolio(userId, p.portfolio.id),
        expected: () => ({
          entityId: p.portfolio.id,
          before: { closedOn: "2026-06-30", closeReason: "age" },
          after: { closedOn: null, closeReason: null },
        }),
      };
    },
  },
  {
    action: "portfolio.delete",
    async arrange(userId) {
      const p = await portfolio(userId);
      return {
        act: () => deletePortfolio(userId, p.portfolio.id),
        expected: () => ({
          entityId: p.portfolio.id,
          summary: "Portfolio A",
          before: {
            ...portfolioFields(p.account.id),
            createdAt: expect.any(Number),
          },
          after: null,
        }),
      };
    },
  },
  {
    action: "portfolio_value.create",
    async arrange(userId) {
      const p = await portfolio(userId);
      return {
        act: () =>
          setValues(userId, p.account.id, "2026-06-30", [
            { portfolioId: p.portfolio.id, amount: minor(500_000) },
          ]),
        expected: (r: { id: string }[]) => ({
          entityId: r[0]!.id,
          summary: "Portfolio A, 2026-06-30",
          before: null,
          after: valueFields(p.portfolio.id),
        }),
      };
    },
  },
  {
    action: "portfolio_value.update",
    async arrange(userId) {
      const v = await valued(userId);
      return {
        act: () =>
          setValues(userId, v.account.id, "2026-06-30", [
            { portfolioId: v.portfolio.id, amount: minor(510_000) },
          ]),
        expected: () => ({
          entityId: v.value.id,
          before: { amount: 500_000 },
          after: { amount: 510_000 },
        }),
      };
    },
  },
  {
    action: "portfolio_value.delete",
    async arrange(userId) {
      const v = await valued(userId);
      return {
        act: () => deleteValue(userId, v.value.id),
        expected: () => ({
          entityId: v.value.id,
          summary: "Portfolio A, 2026-06-30",
          before: {
            ...valueFields(v.portfolio.id),
            createdAt: expect.any(Number),
          },
          after: null,
        }),
      };
    },
  },
  {
    action: "pillar3a_contribution.create",
    async arrange(userId) {
      const p = await portfolio(userId);
      return {
        act: () => addManualContribution(userId, manual(p.portfolio.id), TODAY),
        expected: (r: { contribution: { id: string } }) => ({
          entityId: r.contribution.id,
          summary: "Portfolio A, 2027-01-10",
          before: null,
          after: {
            ...manual(p.portfolio.id),
            transactionId: null,
          },
        }),
      };
    },
  },
  {
    action: "pillar3a_contribution.annotate",
    async arrange(userId) {
      const account = await seedPillar3aAccount(userId);
      const p = await seedPortfolio(userId, account.id, {
        depositReference: makeQrr(1),
      });
      const current = await seedAccount(userId, { name: "Current" });
      const payment = await seedImportedTransaction(userId, current.id, {
        reference: makeQrr(1),
        amount: minor(-100_000),
        bookingDate: "2026-03-01",
        currency: "CHF",
      });
      return {
        act: () =>
          updateDetectedContribution(
            userId,
            payment.id,
            { date: "2026-03-02", kind: "ordinary", gapYears: [], note: "x" },
            TODAY,
          ),
        expected: (r: { contribution: { id: string } }) => ({
          entityId: r.contribution.id,
          summary: "Portfolio A, 2026-03-02",
          before: null,
          after: {
            portfolioId: p.id,
            transactionId: payment.id,
            date: "2026-03-02",
            amount: 100_000,
            kind: "ordinary",
            gapYears: [],
            note: "x",
          },
        }),
      };
    },
  },
  {
    action: "pillar3a_contribution.update",
    async arrange(userId) {
      const p = await portfolio(userId);
      const { contribution } = await addManualContribution(
        userId,
        manual(p.portfolio.id),
        TODAY,
      );
      return {
        act: () =>
          updateManualContribution(
            userId,
            contribution.id!,
            manual(p.portfolio.id, { kind: "buy_in", gapYears: [2025] }),
            TODAY,
          ),
        expected: () => ({
          entityId: contribution.id,
          before: { kind: "ordinary", gapYears: [] },
          after: { kind: "buy_in", gapYears: [2025] },
        }),
      };
    },
  },
  {
    action: "pillar3a_contribution.delete",
    async arrange(userId) {
      const p = await portfolio(userId);
      const buyIn = manual(p.portfolio.id, {
        kind: "buy_in",
        gapYears: [2025],
      });
      const { contribution } = await addManualContribution(
        userId,
        buyIn,
        TODAY,
      );
      return {
        act: () => deleteContribution(userId, { id: contribution.id! }, TODAY),
        expected: () => ({
          entityId: contribution.id,
          before: {
            ...buyIn,
            transactionId: null,
            createdAt: expect.any(Number),
          },
          after: null,
        }),
      };
    },
  },
  {
    action: "pillar3a_year.update",
    async arrange(userId) {
      return {
        act: () =>
          setYearSetting(userId, {
            year: 2026,
            deduction: "large",
            earnedIncome: minor(8_000_000),
          }),
        expected: () => ({
          summary: "Year 2026",
          before: { deduction: null, earnedIncome: null },
          after: { deduction: "large", earnedIncome: 8_000_000 },
        }),
      };
    },
  },
];

describeChanges(cases, {
  dump: async () => ({
    portfolios: await getDB().select().from(portfolios),
    values: await getDB().select().from(portfolioValues),
    contributions: await getDB().select().from(pillar3aContributions),
    gapYears: await getDB().select().from(pillar3aBuyInYears),
    years: await getDB().select().from(pillar3aYears),
  }),
  failLog: (on) => {
    logFails.on = on;
  },
});
