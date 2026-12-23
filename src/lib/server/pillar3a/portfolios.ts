import { and, asc, eq, inArray, lte, sql } from "drizzle-orm";
import { isQrIban } from "$lib/iban";
import type { Minor } from "$lib/money";
import { returnBps } from "$lib/pillar-3a";
import type { PortfolioCloseReason } from "$lib/pillar-3a-types";
import { isValidQrr } from "$lib/references";
import { recordChange, recordUpdate } from "$lib/server/audit/record";
import { pick, PORTFOLIO_FIELDS } from "$lib/server/audit/snapshots";
import {
  accounts,
  first,
  getDB,
  isUniqueViolation,
  pillar3aContributions,
  portfolios,
  portfolioValues,
  type DB,
  transaction,
} from "$lib/server/db";
import { localToday } from "$lib/server/ledger/balances";
import { LedgerError, notFound } from "$lib/server/ledger/errors";
import { ledgerLock } from "$lib/server/ledger/lock";
import type { PortfolioCloseInput, PortfolioInput } from "./schemas";

export interface PortfolioView {
  id: string;
  accountId: string;
  name: string;
  number: string | null;
  strategy: string | null;
  /** Normalized QRR or SCOR that payments into the portfolio carry. */
  depositReference: string | null;
  openedOn: string | null;
  closedOn: string | null;
  closeReason: PortfolioCloseReason | null;
  sortOrder: number;
  /** Newest manually entered value dated on or before today, whether the portfolio is open or not. */
  latestValue: Minor | null;
  latestValueDate: string | null;
  /** Total gain the provider reported with that value. */
  latestGain: Minor | null;
  /** Total return of that value in hundredths of a percent: as reported, or derived from the gain. */
  latestGainBps: number | null;
}

const columns = {
  id: portfolios.id,
  accountId: portfolios.accountId,
  name: portfolios.name,
  number: portfolios.number,
  strategy: portfolios.strategy,
  depositReference: portfolios.depositReference,
  openedOn: portfolios.openedOn,
  closedOn: portfolios.closedOn,
  closeReason: portfolios.closeReason,
  sortOrder: portfolios.sortOrder,
};

type Reader = Pick<DB, "select">;

/** The account must be the user's own and a pillar 3a account. Runs in the portfolio write transactions. */
export async function assertPillar3aAccount(
  tx: Reader,
  userId: string,
  accountId: string,
) {
  const account = await first(
    tx
      .select({
        id: accounts.id,
        type: accounts.type,
        depositIban: accounts.depositIban,
      })
      .from(accounts)
      .where(and(eq(accounts.userId, userId), eq(accounts.id, accountId)))
      .limit(1),
  );
  if (!account) throw notFound("Account");
  if (account.type !== "pillar_3a") {
    throw new LedgerError(
      "invalid",
      "Portfolios can only be added to a pillar 3a account.",
    );
  }
  return account;
}

async function withLatest(
  userId: string,
  rows: Omit<
    PortfolioView,
    "latestValue" | "latestValueDate" | "latestGain" | "latestGainBps"
  >[],
): Promise<PortfolioView[]> {
  if (rows.length === 0) return [];
  const latest = new Map<
    string,
    { date: string; amount: Minor; gain: Minor | null; gainBps: number | null }
  >();
  for (const v of await getDB()
    .select({
      portfolioId: portfolioValues.portfolioId,
      date: portfolioValues.date,
      amount: portfolioValues.amount,
      gain: portfolioValues.gain,
      gainBps: portfolioValues.gainBps,
    })
    .from(portfolioValues)
    .where(
      and(
        eq(portfolioValues.userId, userId),
        lte(portfolioValues.date, localToday()),
        inArray(
          portfolioValues.portfolioId,
          rows.map((r) => r.id),
        ),
      ),
    )) {
    const current = latest.get(v.portfolioId);
    if (!current || v.date > current.date) {
      latest.set(v.portfolioId, v);
    }
  }
  return rows.map((r) => {
    const v = latest.get(r.id);
    return {
      ...r,
      latestValue: v?.amount ?? null,
      latestValueDate: v?.date ?? null,
      latestGain: v?.gain ?? null,
      latestGainBps: v ? returnBps(v) : null,
    };
  });
}

/** The user's portfolios (of one account when given), open ones first. */
export async function listPortfolios(
  userId: string,
  accountId?: string,
): Promise<PortfolioView[]> {
  if (accountId !== undefined)
    await assertPillar3aAccountOwned(userId, accountId);
  const rows = await getDB()
    .select(columns)
    .from(portfolios)
    .where(
      and(
        eq(portfolios.userId, userId),
        accountId ? eq(portfolios.accountId, accountId) : undefined,
      ),
    )
    .orderBy(
      sql`${portfolios.closedOn} is not null`,
      asc(portfolios.sortOrder),
      asc(portfolios.name),
      asc(portfolios.id),
    );
  return await withLatest(userId, rows);
}

async function assertPillar3aAccountOwned(userId: string, accountId: string) {
  const found = await first(
    getDB()
      .select({ id: accounts.id })
      .from(accounts)
      .where(and(eq(accounts.userId, userId), eq(accounts.id, accountId)))
      .limit(1),
  );
  if (!found) throw notFound("Account");
}

export async function getPortfolio(
  userId: string,
  id: string,
): Promise<PortfolioView> {
  const row = await first(
    getDB()
      .select(columns)
      .from(portfolios)
      .where(and(eq(portfolios.userId, userId), eq(portfolios.id, id)))
      .limit(1),
  );
  if (!row) throw notFound("Portfolio");
  return (await withLatest(userId, [row]))[0]!;
}

/** A QR-IBAN takes only QR references, any other IBAN anything but. */
export function assertReferenceFits(
  depositIban: string | null,
  reference: string | null,
) {
  if (reference === null || depositIban === null) return;
  const qrIban = isQrIban(depositIban);
  const qrr = isValidQrr(reference);
  if (qrIban && !qrr) {
    throw new LedgerError(
      "invalid",
      "A QR-IBAN requires a QR reference (27 digits with a check digit).",
      "depositReference",
    );
  }
  if (!qrIban && qrr) {
    throw new LedgerError(
      "invalid",
      "A QR reference requires a QR-IBAN as the account's deposit IBAN.",
      "depositReference",
    );
  }
}

const referenceTaken = () =>
  new LedgerError(
    "conflict",
    "Another portfolio already uses this reference.",
    "depositReference",
  );

/** Runs inside the transaction of createPortfolio / updatePortfolio. */
export async function assertReference(
  tx: Reader,
  userId: string,
  depositIban: string | null,
  reference: string | null,
  exceptId?: string,
) {
  if (reference === null) return;
  assertReferenceFits(depositIban, reference);
  const clash = (
    await tx
      .select({ id: portfolios.id })
      .from(portfolios)
      .where(
        and(
          eq(portfolios.userId, userId),
          eq(portfolios.depositReference, reference),
        ),
      )
  ).find((r) => r.id !== exceptId);
  if (clash) throw referenceTaken();
}

/**
 * The in-transaction reference check is the friendly path; the unique index on
 * (user, reference) is the backstop when two writes race, and maps to the same error.
 */
function mapReferenceViolation(err: unknown, reference: string | null): never {
  if (reference !== null && isUniqueViolation(err)) throw referenceTaken();
  throw err;
}

export function assertDates(openedOn: string | null, closedOn: string | null) {
  if (openedOn !== null && closedOn !== null && closedOn < openedOn) {
    throw new LedgerError(
      "invalid",
      "A portfolio cannot be closed before it was opened.",
      "closedOn",
    );
  }
}

export async function createPortfolio(
  userId: string,
  accountId: string,
  input: PortfolioInput,
): Promise<PortfolioView> {
  let id: string;
  try {
    id = await transaction(
      async (tx) => {
        const account = await assertPillar3aAccount(tx, userId, accountId);
        await assertReference(
          tx,
          userId,
          account.depositIban,
          input.depositReference,
        );
        const sortOrder =
          input.sortOrder ??
          ((
            await first(
              tx
                .select({
                  m: sql<number | null>`max(${portfolios.sortOrder})`.mapWith(
                    Number,
                  ),
                })
                .from(portfolios)
                .where(
                  and(
                    eq(portfolios.userId, userId),
                    eq(portfolios.accountId, accountId),
                  ),
                )
                .limit(1),
            )
          )?.m ?? -1) + 1;
        const created = (await first(
          tx
            .insert(portfolios)
            .values({ ...input, sortOrder, userId, accountId })
            .returning(columns),
        ))!;
        await recordChange({
          userId,
          action: "portfolio.create",
          entityId: created.id,
          summary: created.name,
          after: pick(created, PORTFOLIO_FIELDS),
        });
        return created.id;
      },
      { lock: ledgerLock(userId) },
    );
  } catch (err) {
    mapReferenceViolation(err, input.depositReference);
  }
  return await getPortfolio(userId, id);
}

export async function updatePortfolio(
  userId: string,
  id: string,
  input: PortfolioInput,
): Promise<PortfolioView> {
  try {
    await transaction(
      async (tx) => {
        const current = await first(
          tx
            .select(columns)
            .from(portfolios)
            .where(and(eq(portfolios.userId, userId), eq(portfolios.id, id)))
            .limit(1),
        );
        if (!current) throw notFound("Portfolio");
        const account = await assertPillar3aAccount(
          tx,
          userId,
          current.accountId,
        );
        await assertReference(
          tx,
          userId,
          account.depositIban,
          input.depositReference,
          id,
        );
        assertDates(input.openedOn, current.closedOn);
        const { sortOrder, ...rest } = input;
        const updated = (await first(
          tx
            .update(portfolios)
            .set({ ...rest, sortOrder: sortOrder ?? current.sortOrder })
            .where(and(eq(portfolios.userId, userId), eq(portfolios.id, id)))
            .returning(columns),
        ))!;
        await recordUpdate(
          {
            userId,
            action: "portfolio.update",
            entityId: id,
            summary: updated.name,
          },
          pick(current, PORTFOLIO_FIELDS),
          pick(updated, PORTFOLIO_FIELDS),
        );
      },
      { lock: ledgerLock(userId) },
    );
  } catch (err) {
    mapReferenceViolation(err, input.depositReference);
  }
  return await getPortfolio(userId, id);
}

/** Ends the pension relationship: from `closedOn` on the portfolio no longer counts. */
export async function closePortfolio(
  userId: string,
  id: string,
  input: PortfolioCloseInput,
): Promise<PortfolioView> {
  await transaction(
    async (tx) => {
      const current = await first(
        tx
          .select(columns)
          .from(portfolios)
          .where(and(eq(portfolios.userId, userId), eq(portfolios.id, id)))
          .limit(1),
      );
      if (!current) throw notFound("Portfolio");
      assertDates(current.openedOn, input.closedOn);
      const closed = (await first(
        tx
          .update(portfolios)
          .set({ closedOn: input.closedOn, closeReason: input.closeReason })
          .where(and(eq(portfolios.userId, userId), eq(portfolios.id, id)))
          .returning(columns),
      ))!;
      await recordUpdate(
        {
          userId,
          action: "portfolio.close",
          entityId: id,
          summary: closed.name,
        },
        pick(current, PORTFOLIO_FIELDS),
        pick(closed, PORTFOLIO_FIELDS),
      );
    },
    { lock: ledgerLock(userId) },
  );
  return await getPortfolio(userId, id);
}

export async function reopenPortfolio(
  userId: string,
  id: string,
): Promise<PortfolioView> {
  await transaction(
    async (tx) => {
      const current = await first(
        tx
          .select(columns)
          .from(portfolios)
          .where(and(eq(portfolios.userId, userId), eq(portfolios.id, id)))
          .limit(1),
      );
      if (!current) throw notFound("Portfolio");
      const reopened = (await first(
        tx
          .update(portfolios)
          .set({ closedOn: null, closeReason: null })
          .where(and(eq(portfolios.userId, userId), eq(portfolios.id, id)))
          .returning(columns),
      ))!;
      await recordUpdate(
        {
          userId,
          action: "portfolio.reopen",
          entityId: id,
          summary: reopened.name,
        },
        pick(current, PORTFOLIO_FIELDS),
        pick(reopened, PORTFOLIO_FIELDS),
      );
    },
    { lock: ledgerLock(userId) },
  );
  return await getPortfolio(userId, id);
}

/** The checks and the delete of `deletePortfolio`; records nothing. */
export async function deletePortfolioInTx(
  tx: Pick<DB, "select" | "delete">,
  userId: string,
  id: string,
) {
  const found = await first(
    tx
      .select()
      .from(portfolios)
      .where(and(eq(portfolios.userId, userId), eq(portfolios.id, id)))
      .limit(1),
  );
  if (!found) throw notFound("Portfolio");
  const used =
    (await first(
      tx
        .select({ id: portfolioValues.id })
        .from(portfolioValues)
        .where(eq(portfolioValues.portfolioId, id))
        .limit(1),
    )) ??
    (await first(
      tx
        .select({ id: pillar3aContributions.id })
        .from(pillar3aContributions)
        .where(eq(pillar3aContributions.portfolioId, id))
        .limit(1),
    ));
  if (used) {
    throw new LedgerError(
      "conflict",
      "This portfolio has values or contributions. Close it instead of deleting it.",
    );
  }
  await tx
    .delete(portfolios)
    .where(and(eq(portfolios.userId, userId), eq(portfolios.id, id)));
  return found;
}

/** Only possible while the portfolio has no values and no contributions; closing is the normal end. */
export async function deletePortfolio(
  userId: string,
  id: string,
): Promise<void> {
  await transaction(
    async (tx) => {
      const deleted = await deletePortfolioInTx(tx, userId, id);
      await recordChange({
        userId,
        action: "portfolio.delete",
        entityId: id,
        summary: deleted.name,
        before: {
          ...pick(deleted, PORTFOLIO_FIELDS),
          createdAt: deleted.createdAt.getTime(),
        },
      });
    },
    { lock: ledgerLock(userId) },
  );
}
