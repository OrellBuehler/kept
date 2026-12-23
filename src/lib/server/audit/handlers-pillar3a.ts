/** How changes to pillar 3a portfolios, their values and contributions are undone. */
import { and, eq } from "drizzle-orm";
import type { Minor } from "$lib/money";
import type {
  Pillar3aContributionKind,
  PortfolioCloseReason,
} from "$lib/pillar-3a-types";
import { first, portfolios, portfolioValues } from "$lib/server/db";
import { localToday } from "$lib/server/ledger/balances";
import {
  deleteContributionInTx,
  detectedContributionsInTx,
  findContributionInTx,
  saveContributionInTx,
  type ContributionSpec,
  type StoredContribution,
} from "$lib/server/pillar3a/contributions";
import {
  assertDates,
  assertPillar3aAccount,
  assertReference,
  deletePortfolioInTx,
} from "$lib/server/pillar3a/portfolios";
import { findValueInTx } from "$lib/server/pillar3a/values";
import {
  conflict,
  entityHandler,
  type RevertHandler,
  type Tx,
} from "./handler";
import {
  contributionFields,
  datedSummary,
  pick,
  PORTFOLIO_FIELDS,
  PORTFOLIO_VALUE_FIELDS,
} from "./snapshots";
import type { Snapshot } from "./types";

const strOrNull = (v: unknown) => (v ?? null) as string | null;

async function findPortfolio(tx: Tx, userId: string, id: string) {
  return await first(
    tx
      .select()
      .from(portfolios)
      .where(and(eq(portfolios.userId, userId), eq(portfolios.id, id)))
      .limit(1),
  );
}

/** The portfolio an entry's value or contribution belongs to. */
async function requirePortfolio(tx: Tx, userId: string, id: string) {
  const found = await findPortfolio(tx, userId, id);
  if (!found) {
    throw conflict("The portfolio no longer exists. Undo its deletion first.");
  }
  return found;
}

// --- portfolios ------------------------------------------------------------

function portfolioState(row: typeof portfolios.$inferSelect) {
  const fields = pick(row, PORTFOLIO_FIELDS);
  return {
    id: row.id,
    fields,
    deleted: { ...fields, createdAt: row.createdAt.getTime() },
    summary: row.name,
  };
}

const portfolioColumns = (s: Snapshot) => ({
  name: s.name as string,
  number: strOrNull(s.number),
  strategy: strOrNull(s.strategy),
  depositReference: strOrNull(s.depositReference),
  openedOn: strOrNull(s.openedOn),
  closedOn: strOrNull(s.closedOn),
  closeReason: strOrNull(s.closeReason) as PortfolioCloseReason | null,
  sortOrder: s.sortOrder as number,
});

const portfolioHandler = entityHandler<ReturnType<typeof portfolioState>>({
  what: "The portfolio",
  async find({ tx, userId, entry }) {
    const found = await findPortfolio(tx, userId, entry.entityId);
    return found && portfolioState(found);
  },
  async remove({ tx, userId }, current) {
    await deletePortfolioInTx(tx, userId, current.id);
  },
  async update({ tx, userId }, current, values) {
    const next = portfolioColumns({ ...current.fields, ...values });
    if ("depositReference" in values) {
      const account = await assertPillar3aAccount(
        tx,
        userId,
        current.fields.accountId as string,
      );
      await assertReference(
        tx,
        userId,
        account.depositIban,
        next.depositReference,
        current.id,
      );
    }
    assertDates(next.openedOn, next.closedOn);
    await tx
      .update(portfolios)
      .set(next)
      .where(and(eq(portfolios.userId, userId), eq(portfolios.id, current.id)));
    return portfolioState((await findPortfolio(tx, userId, current.id))!);
  },
  async restore({ tx, userId, entry }, saved) {
    const accountId = saved.accountId as string;
    const account = await assertPillar3aAccount(tx, userId, accountId);
    const columns = portfolioColumns(saved);
    await assertReference(
      tx,
      userId,
      account.depositIban,
      columns.depositReference,
    );
    await tx.insert(portfolios).values({
      ...columns,
      id: entry.entityId,
      userId,
      accountId,
      createdAt: new Date(saved.createdAt as number),
    });
    return portfolioState((await findPortfolio(tx, userId, entry.entityId))!);
  },
  action(op, state) {
    // Closing and reopening are the two updates with a verb of their own.
    const keys = Object.keys(state);
    if (
      op !== "update" ||
      !keys.every((k) => k === "closedOn" || k === "closeReason")
    ) {
      return null;
    }
    return state.closedOn === null ? "portfolio.reopen" : "portfolio.close";
  },
});

// --- values ----------------------------------------------------------------

type StoredValue = NonNullable<Awaited<ReturnType<typeof findValueInTx>>>;

function valueState(v: StoredValue) {
  const fields = pick(v.row, PORTFOLIO_VALUE_FIELDS);
  return {
    id: v.row.id,
    fields,
    deleted: { ...fields, createdAt: v.row.createdAt.getTime() },
    summary: datedSummary(v.portfolioName, v.row.date),
  };
}

const valueColumns = (s: Snapshot) => ({
  amount: s.amount as Minor,
  gain: (s.gain ?? null) as Minor | null,
  gainBps: (s.gainBps ?? null) as number | null,
  note: strOrNull(s.note),
});

const valueHandler = entityHandler<ReturnType<typeof valueState>>({
  what: "The portfolio value",
  async find({ tx, userId, entry }) {
    const found = await findValueInTx(tx, userId, entry.entityId);
    return found && valueState(found);
  },
  async remove({ tx, userId }, current) {
    await tx
      .delete(portfolioValues)
      .where(
        and(
          eq(portfolioValues.userId, userId),
          eq(portfolioValues.id, current.id),
        ),
      );
  },
  async update({ tx, userId }, current, values) {
    await tx
      .update(portfolioValues)
      .set(valueColumns({ ...current.fields, ...values }))
      .where(
        and(
          eq(portfolioValues.userId, userId),
          eq(portfolioValues.id, current.id),
        ),
      );
    return valueState((await findValueInTx(tx, userId, current.id))!);
  },
  async restore({ tx, userId, entry }, saved) {
    const portfolioId = saved.portfolioId as string;
    const date = saved.date as string;
    const portfolio = await requirePortfolio(tx, userId, portfolioId);
    if (portfolio.closedOn !== null && date >= portfolio.closedOn) {
      throw conflict(
        "The portfolio is closed now and takes no value on this date.",
      );
    }
    const taken = await first(
      tx
        .select({ id: portfolioValues.id })
        .from(portfolioValues)
        .where(
          and(
            eq(portfolioValues.userId, userId),
            eq(portfolioValues.portfolioId, portfolioId),
            eq(portfolioValues.date, date),
          ),
        )
        .limit(1),
    );
    if (taken) {
      throw conflict("A value was entered for this date again since.");
    }
    await tx.insert(portfolioValues).values({
      ...valueColumns(saved),
      id: entry.entityId,
      userId,
      portfolioId,
      date,
      createdAt: new Date(saved.createdAt as number),
    });
    return valueState((await findValueInTx(tx, userId, entry.entityId))!);
  },
});

// --- contributions ---------------------------------------------------------

function contributionState(c: StoredContribution) {
  const fields = contributionFields(c.row, c.gapYears);
  return {
    id: c.row.id,
    fields,
    deleted: { ...fields, createdAt: c.row.createdAt.getTime() },
    summary: datedSummary(c.portfolioName, c.row.date),
  };
}

/** The write that gives a contribution the values of `s`. */
async function contributionSpec(
  tx: Tx,
  userId: string,
  s: Snapshot,
  existingId: string | null,
): Promise<ContributionSpec> {
  const transactionId = strOrNull(s.transactionId);
  let portfolioId = s.portfolioId as string;
  let amount = s.amount as Minor;
  if (transactionId !== null) {
    // The details of a payment: its portfolio and amount come from the payment.
    const detected = (await detectedContributionsInTx(tx, userId)).find(
      (d) => d.transactionId === transactionId,
    );
    if (!detected) {
      throw conflict("The payment is no longer seen as a 3a payment.");
    }
    portfolioId = detected.portfolioId;
    amount = detected.amount;
  }
  await requirePortfolio(tx, userId, portfolioId);
  return {
    existingId,
    transactionId,
    portfolioId,
    amount,
    date: s.date as string,
    kind: s.kind as Pillar3aContributionKind,
    gapYears: s.gapYears as number[],
    note: strOrNull(s.note),
  };
}

const contributionHandler = entityHandler<ReturnType<typeof contributionState>>(
  {
    what: "The contribution",
    async find({ tx, userId, entry }) {
      const found = await findContributionInTx(tx, userId, {
        id: entry.entityId,
      });
      return found && contributionState(found);
    },
    async remove({ tx, userId }, current) {
      await deleteContributionInTx(
        tx,
        userId,
        { id: current.id },
        localToday(),
      );
    },
    async update({ tx, userId }, current, values) {
      const spec = await contributionSpec(
        tx,
        userId,
        { ...current.fields, ...values },
        current.id,
      );
      const { after } = await saveContributionInTx(
        tx,
        userId,
        spec,
        localToday(),
      );
      return contributionState(after);
    },
    async restore({ tx, userId, entry }, saved) {
      const transactionId = strOrNull(saved.transactionId);
      if (
        transactionId !== null &&
        (await findContributionInTx(tx, userId, { transactionId }))
      ) {
        throw conflict("Details were entered for this payment again since.");
      }
      const spec = await contributionSpec(tx, userId, saved, null);
      const { after } = await saveContributionInTx(
        tx,
        userId,
        spec,
        localToday(),
        { id: entry.entityId, createdAt: new Date(saved.createdAt as number) },
      );
      return contributionState(after);
    },
    action(op, state) {
      return op === "create" && state.transactionId !== null
        ? "pillar3a_contribution.annotate"
        : null;
    },
  },
);

export const pillar3aHandlers: Record<string, RevertHandler> = {
  portfolio: portfolioHandler,
  portfolio_value: valueHandler,
  pillar3a_contribution: contributionHandler,
};
