/** How changes to securities, trades and hand-entered prices are undone. */
import { and, eq } from "drizzle-orm";
import type { SecurityKind, TradeSide } from "$lib/investment-types";
import type { Minor } from "$lib/money";
import type { Fixed8 } from "$lib/quantity";
import { accounts, first, securities, securityPrices } from "$lib/server/db";
import {
  deleteSecurityInTx,
  manualPricesInTx,
  updateSecurityInTx,
} from "$lib/server/investments/securities";
import { findManualPriceInTx } from "$lib/server/investments/prices";
import type {
  SecurityInput,
  TradeInput,
} from "$lib/server/investments/schemas";
import {
  createTradeInTx,
  deleteTradeInTx,
  findTradeInTx,
  updateTradeInTx,
  type TradeRecord,
} from "$lib/server/investments/trades";
import {
  conflict,
  entityHandler,
  type Current,
  type RevertHandler,
  type Tx,
} from "./handler";
import {
  datedSummary,
  deletedSecuritySnapshot,
  deletedTradeSnapshot,
  pick,
  PRICE_FIELDS,
  SECURITY_FIELDS,
  TRADE_FIELDS,
} from "./snapshots";
import type { Snapshot } from "./types";

// --- trades ----------------------------------------------------------------

const toTradeInput = (s: Snapshot): TradeInput => ({
  securityId: s.securityId as string,
  date: s.date as string,
  side: s.side as TradeSide,
  quantity: s.quantity as Fixed8,
  splitNew: (s.splitNew ?? null) as number | null,
  splitOld: (s.splitOld ?? null) as number | null,
  price: s.price as Fixed8,
  fees: s.fees as Minor,
  amount: s.amount as Minor,
  note: (s.note ?? null) as string | null,
});

const tradeState = (t: TradeRecord) => ({
  id: t.row.id,
  fields: {
    ...pick(t.row, TRADE_FIELDS),
    securityCurrency: t.securityCurrency,
  },
  deleted: deletedTradeSnapshot(t),
  summary: datedSummary(t.securityName, t.row.date),
});

const tradeHandler = entityHandler<ReturnType<typeof tradeState>>({
  what: "The trade",
  async find({ tx, userId, entry }) {
    const found = await findTradeInTx(tx, userId, entry.entityId);
    return found && tradeState(found);
  },
  async remove({ tx, userId }, current) {
    await deleteTradeInTx(tx, userId, current.id);
  },
  async update({ tx, userId }, current, values) {
    // Recorded by an edit that moved the trade to another security.
    if (values.securityCurrency !== undefined) {
      const security = await findSecurity(
        tx,
        userId,
        values.securityId as string,
      );
      if (security && security.currency !== values.securityCurrency) {
        throw conflict("The currency of the security changed since.");
      }
    }
    const { after } = await updateTradeInTx(
      tx,
      userId,
      current.id,
      toTradeInput({ ...current.fields, ...values }),
    );
    return tradeState(after);
  },
  async restore({ tx, userId, entry }, saved) {
    const security = await findSecurity(tx, userId, saved.securityId as string);
    if (!security) {
      throw conflict("The security no longer exists. Undo its deletion first.");
    }
    const account = await first(
      tx
        .select({ currency: accounts.currency })
        .from(accounts)
        .where(
          and(
            eq(accounts.userId, userId),
            eq(accounts.id, saved.accountId as string),
          ),
        )
        .limit(1),
    );
    if (!account) throw conflict("The account no longer exists.");
    if (
      account.currency !== saved.currency ||
      security.currency !== saved.securityCurrency
    ) {
      throw conflict(
        "The currency of the account or the security changed since.",
      );
    }
    return tradeState(
      await createTradeInTx(
        tx,
        userId,
        saved.accountId as string,
        toTradeInput(saved),
        {
          id: entry.entityId,
          createdAt: new Date(saved.createdAt as number),
          seq: saved.seq as number,
        },
      ),
    );
  },
});

// --- securities ------------------------------------------------------------

async function findSecurity(tx: Tx, userId: string, id: string) {
  return await first(
    tx
      .select()
      .from(securities)
      .where(and(eq(securities.userId, userId), eq(securities.id, id)))
      .limit(1),
  );
}

const securityState = (row: typeof securities.$inferSelect) => ({
  id: row.id,
  fields: pick(row, SECURITY_FIELDS),
  deleted: deletedSecuritySnapshot(row, []),
  summary: row.name,
});

const toSecurityInput = (s: Snapshot): SecurityInput => ({
  name: s.name as string,
  kind: s.kind as SecurityKind,
  isin: (s.isin ?? null) as string | null,
  symbol: (s.symbol ?? null) as string | null,
  currency: s.currency as string,
});

const securityHandler = entityHandler<ReturnType<typeof securityState>>({
  what: "The security",
  async find({ tx, userId, entry }) {
    const found = await findSecurity(tx, userId, entry.entityId);
    return found && securityState(found);
  },
  async remove({ tx, userId }, current) {
    if ((await manualPricesInTx(tx, userId, current.id)).length > 0) {
      throw conflict(
        "Prices were entered for this security after it was created. Undo those first.",
      );
    }
    await deleteSecurityInTx(tx, userId, current.id);
  },
  async update({ tx, userId }, current, values) {
    await updateSecurityInTx(
      tx,
      userId,
      current.id,
      toSecurityInput({ ...current.fields, ...values }),
    );
    return securityState((await findSecurity(tx, userId, current.id))!);
  },
  async restore({ tx, userId, entry }, saved) {
    await tx.insert(securities).values({
      ...toSecurityInput(saved),
      id: entry.entityId,
      userId,
      createdAt: new Date(saved.createdAt as number),
    });
    const prices = saved.prices as Array<{
      id: string;
      date: string;
      price: Fixed8;
    }>;
    for (const p of prices) {
      await tx.insert(securityPrices).values({
        ...p,
        userId,
        securityId: entry.entityId,
        source: "manual",
      });
    }
    return securityState((await findSecurity(tx, userId, entry.entityId))!);
  },
});

// --- prices entered by hand -------------------------------------------------

type ManualPrice = NonNullable<Awaited<ReturnType<typeof findManualPriceInTx>>>;

function priceState(p: ManualPrice): Current & { id: string } {
  const fields = { ...pick(p.row, PRICE_FIELDS), currency: p.currency };
  return {
    id: p.row.id,
    fields,
    deleted: { ...fields, createdAt: p.row.createdAt.getTime() },
    summary: datedSummary(p.securityName, p.row.date),
  };
}

const priceHandler = entityHandler<ReturnType<typeof priceState>>({
  what: "The price",
  async find({ tx, userId, entry }) {
    const found = await findManualPriceInTx(tx, userId, entry.entityId);
    return found && priceState(found);
  },
  async remove({ tx, userId }, current) {
    await tx
      .delete(securityPrices)
      .where(
        and(
          eq(securityPrices.userId, userId),
          eq(securityPrices.id, current.id),
        ),
      );
  },
  async update({ tx, userId }, current, values) {
    await tx
      .update(securityPrices)
      .set({ price: values.price as Fixed8 })
      .where(
        and(
          eq(securityPrices.userId, userId),
          eq(securityPrices.id, current.id),
        ),
      );
    return priceState((await findManualPriceInTx(tx, userId, current.id))!);
  },
  async restore({ tx, userId, entry }, saved) {
    const securityId = saved.securityId as string;
    const security = await findSecurity(tx, userId, securityId);
    if (!security) {
      throw conflict("The security no longer exists. Undo its deletion first.");
    }
    if (security.currency !== saved.currency) {
      throw conflict("The security is priced in another currency now.");
    }
    const taken = await manualPricesInTx(tx, userId, securityId);
    if (taken.some((p) => p.date === saved.date)) {
      throw conflict("A price was entered for this date again since.");
    }
    await tx.insert(securityPrices).values({
      id: entry.entityId,
      userId,
      securityId,
      date: saved.date as string,
      price: saved.price as Fixed8,
      source: "manual",
      createdAt: new Date(saved.createdAt as number),
    });
    return priceState((await findManualPriceInTx(tx, userId, entry.entityId))!);
  },
});

export const investmentHandlers: Record<string, RevertHandler> = {
  trade: tradeHandler,
  security: securityHandler,
  security_price: priceHandler,
};
