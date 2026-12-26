import { and, asc, eq, gte, isNotNull, lte } from "drizzle-orm";
import type { ManualOriginal } from "$lib/ledger-types";
import { categorize, type loadRules } from "$lib/server/categories/rules";
import { transactions, type DB } from "$lib/server/db";
import type { NormalizedTransaction } from "$lib/server/importers/types";
import { lockTransactionRowsInTx } from "$lib/server/ledger/transactions";
import type { Tx } from "$lib/server/transfers/link";
import { LINK_WINDOW_DAYS, shiftDate } from "$lib/server/transfers/plan";
import type { MovedPayment } from "$lib/server/transfers/sync";
import {
  matchManual,
  nameWords,
  sharedWords,
  type StatementRow,
} from "./manual-match";

/** What the preview shows of a payment added by hand. */
export interface ManualPayment {
  id: string;
  bookingDate: string;
  amount: NormalizedTransaction["amount"];
  currency: string;
  counterpartyName: string | null;
  description: string | null;
}

const NOTE_MAX = 1000;

/**
 * Which rows of an incoming statement for `accountId` the user already added
 * by hand: row key -> that payment (see `matchManual`).
 */
export async function findManualMatches(
  conn: Pick<DB, "select">,
  userId: string,
  accountId: string,
  rows: readonly StatementRow[],
): Promise<Map<string, ManualPayment>> {
  if (rows.length === 0) return new Map();
  const dates = rows
    .flatMap((r) => [r.bookingDate, r.valueDate ?? r.bookingDate])
    .sort();
  const candidates = await conn
    .select({
      id: transactions.id,
      bookingDate: transactions.bookingDate,
      amount: transactions.amount,
      currency: transactions.currency,
      counterpartyName: transactions.counterpartyName,
      counterpartyIban: transactions.counterpartyIban,
      description: transactions.description,
      reference: transactions.reference,
    })
    .from(transactions)
    .where(
      and(
        eq(transactions.userId, userId),
        eq(transactions.accountId, accountId),
        eq(transactions.source, "manual"),
        gte(transactions.bookingDate, shiftDate(dates[0]!, -LINK_WINDOW_DAYS)),
        lte(
          transactions.bookingDate,
          shiftDate(dates[dates.length - 1]!, LINK_WINDOW_DAYS),
        ),
      ),
    );
  const byId = new Map(
    candidates.map(({ counterpartyIban: _iban, reference: _ref, ...c }) => [
      c.id,
      c,
    ]),
  );
  return new Map(
    [...matchManual(rows, candidates)].map(([key, id]) => [key, byId.get(id)!]),
  );
}

/**
 * The note of a payment whose typed text gives way to the bank's: the typed
 * note, else what the bank's text does not say (who it really was, what for).
 */
function mergedNote(
  typed: Pick<ManualOriginal, "note" | "counterpartyName" | "description">,
  bank: Pick<NormalizedTransaction, "counterpartyName" | "description">,
): string | null {
  if (typed.note !== null) return typed.note;
  const printed = nameWords(bank.counterpartyName, bank.description);
  const kept: string[] = [];
  if (typed.counterpartyName !== null && bank.counterpartyName !== null) {
    const words = nameWords(typed.counterpartyName);
    if (words.size > 0 && sharedWords(words, printed) === 0) {
      kept.push(typed.counterpartyName);
    }
  }
  if (typed.description !== null && bank.description !== null) {
    const words = nameWords(typed.description);
    if (sharedWords(words, printed) < words.size) kept.push(typed.description);
  }
  return kept.join(" · ").slice(0, NOTE_MAX) || null;
}

/**
 * A statement row takes the place of a payment added by hand. The payment
 * keeps its id, and with it its bill links, transfer, tax years and category;
 * date and text become the bank's, and what the file leaves empty stays as
 * typed. What was typed is stored on the row for `restoreManual`. Null when the
 * payment is gone.
 */
export async function takeOverManual(
  tx: Tx,
  userId: string,
  manualId: string,
  importId: string,
  bank: NormalizedTransaction,
  rules: Awaited<ReturnType<typeof loadRules>>,
): Promise<MovedPayment | null> {
  const own = and(
    eq(transactions.userId, userId),
    eq(transactions.id, manualId),
    eq(transactions.source, "manual"),
  );
  const [typed] = await tx.select().from(transactions).where(own).limit(1);
  if (!typed) return null;
  const note = mergedNote(typed, bank);
  const manualOriginal: ManualOriginal = {
    externalId: typed.externalId,
    bookingDate: typed.bookingDate,
    valueDate: typed.valueDate,
    counterpartyName: typed.counterpartyName,
    counterpartyIban: typed.counterpartyIban,
    description: typed.description,
    reference: typed.reference,
    referenceType: typed.referenceType,
    note: typed.note,
    mergedNote: note,
  };
  const reference = bank.reference === null ? typed : bank;
  await tx
    .update(transactions)
    .set({
      source: "import",
      importId,
      externalId: bank.externalId,
      manualOriginal,
      bookingDate: bank.bookingDate,
      valueDate: bank.valueDate,
      originalAmount: bank.originalAmount,
      originalCurrency: bank.originalCurrency,
      counterpartyName: bank.counterpartyName ?? typed.counterpartyName,
      counterpartyIban: bank.counterpartyIban ?? typed.counterpartyIban,
      description: bank.description ?? typed.description,
      reference: reference.reference,
      referenceType: reference.referenceType,
      reversal: bank.reversal,
      note,
      categoryId: typed.categoryId ?? categorize(rules, bank),
    })
    .where(own);
  return {
    id: manualId,
    previousIban: typed.counterpartyIban,
    previousDate: typed.bookingDate,
  };
}

/**
 * Before an import is deleted: the payments it had taken over from the user
 * are added by hand again, with the date and text they had. What the user
 * changed since (category, note, tax years, links) stays.
 */
export async function restoreManual(
  tx: Tx,
  userId: string,
  importId: string,
): Promise<MovedPayment[]> {
  const where = and(
    eq(transactions.userId, userId),
    eq(transactions.importId, importId),
    isNotNull(transactions.manualOriginal),
  );
  const ids = await tx
    .select({ id: transactions.id })
    .from(transactions)
    .where(where);
  await lockTransactionRowsInTx(
    tx,
    userId,
    ids.map((r) => r.id),
  );
  const rows = await tx
    .select({
      id: transactions.id,
      note: transactions.note,
      bookingDate: transactions.bookingDate,
      counterpartyIban: transactions.counterpartyIban,
      manualOriginal: transactions.manualOriginal,
    })
    .from(transactions)
    .where(where)
    .orderBy(asc(transactions.id));
  for (const row of rows) {
    const { mergedNote, note, ...typed } = row.manualOriginal!;
    await tx
      .update(transactions)
      .set({
        ...typed,
        source: "manual",
        importId: null,
        manualOriginal: null,
        originalAmount: null,
        originalCurrency: null,
        reversal: false,
        note: row.note === mergedNote ? note : row.note,
      })
      .where(and(eq(transactions.userId, userId), eq(transactions.id, row.id)));
  }
  return rows.map((r) => ({
    id: r.id,
    previousIban: r.counterpartyIban,
    previousDate: r.bookingDate,
  }));
}
