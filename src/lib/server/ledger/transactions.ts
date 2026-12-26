import { ledgerLock } from "$lib/server/ledger/lock";
import {
  and,
  asc,
  count,
  desc,
  eq,
  gte,
  inArray,
  lte,
  or,
  sql,
  type SQL,
} from "drizzle-orm";
import type { RowSource } from "$lib/ledger-types";
import { recordChange, recordUpdate } from "$lib/server/audit/record";
import { categorize, loadRules } from "$lib/server/categories/rules";
import { matchManual } from "$lib/server/imports/manual-match";
import { transactionSummary } from "$lib/server/audit/snapshots";
import type { Snapshot } from "$lib/server/audit/types";
import { minor, type Minor } from "$lib/money";
import {
  accounts,
  billAllocations,
  categories,
  first,
  getDB,
  likeContains,
  transactions,
  type DB,
  transaction,
} from "$lib/server/db";
import {
  mirrorRefs,
  transferRefs,
  type MirrorRef,
  type TransferRef,
} from "$lib/server/transfers/view";
import { linkAfterWrite } from "$lib/server/transfers/link";
import { unlink } from "$lib/server/transfers/manual";
import {
  findReplacementsInTx,
  takeOverMirror,
} from "$lib/server/transfers/replace";
import { LINK_WINDOW_DAYS, shiftDate } from "$lib/server/transfers/plan";
import { resyncSource } from "$lib/server/transfers/sync";
import { announceBills, billsAllocatedIn } from "./allocated-bills";
import { LedgerError, notFound } from "./errors";
import { partsFit, splitStatesInTx } from "./set-splits";
import { splitsOf, type SplitView } from "./splits";
import type {
  TransactionFilters,
  TransactionInput,
  TransactionNoteInput,
} from "./schemas";

export interface TransactionView {
  id: string;
  accountId: string;
  importId: string | null;
  source: RowSource;
  externalId: string;
  bookingDate: string;
  valueDate: string | null;
  amount: Minor;
  currency: string;
  originalAmount: Minor | null;
  originalCurrency: string | null;
  counterpartyName: string | null;
  counterpartyIban: string | null;
  description: string | null;
  reference: string | null;
  referenceType: "QRR" | "SCOR" | null;
  reversal: boolean;
  note: string | null;
  categoryId: string | null;
  taxYear: number | null;
  deductionYear: number | null;
  createdAt: number;
  /** Parts filed under other categories; `categoryId` covers the rest. Empty when not split. */
  splits: SplitView[];
  /** Mirrors only: the transaction on another account this row was created from. */
  mirrorOf: MirrorRef | null;
  /** The transfer between two of the user's accounts this row belongs to (not when dismissed). */
  transfer: TransferRef | null;
}

export interface TransactionPage {
  items: TransactionView[];
  total: number;
  page: number;
  pageSize: number;
  pageCount: number;
}

export const transactionColumns = {
  id: transactions.id,
  accountId: transactions.accountId,
  importId: transactions.importId,
  source: transactions.source,
  externalId: transactions.externalId,
  bookingDate: transactions.bookingDate,
  valueDate: transactions.valueDate,
  amount: transactions.amount,
  currency: transactions.currency,
  originalAmount: transactions.originalAmount,
  originalCurrency: transactions.originalCurrency,
  counterpartyName: transactions.counterpartyName,
  counterpartyIban: transactions.counterpartyIban,
  description: transactions.description,
  reference: transactions.reference,
  referenceType: transactions.referenceType,
  reversal: transactions.reversal,
  note: transactions.note,
  categoryId: transactions.categoryId,
  taxYear: transactions.taxYear,
  deductionYear: transactions.deductionYear,
  createdAt: transactions.createdAt,
  mirrorOfId: transactions.mirrorOfId,
};

type Row = Omit<TransactionView, "mirrorOf" | "transfer" | "splits"> & {
  mirrorOfId: string | null;
};

/** What `transactionColumns` selects: the creation time is a Date on every database. */
type SelectedRow = Omit<Row, "createdAt"> & { createdAt: Date };

/** Extra selected columns (a joined account name) pass through. */
export function toRow<S extends SelectedRow>(
  selected: S,
): Omit<S, "createdAt"> & { createdAt: number } {
  const { createdAt, ...rest } = selected;
  return { ...rest, createdAt: createdAt.getTime() };
}

/** Adds the transfer and mirror references; extra fields of a row pass through. */
export async function decorate<R extends Row>(
  userId: string,
  rows: readonly R[],
): Promise<
  (Omit<R, "mirrorOfId"> &
    Pick<TransactionView, "mirrorOf" | "transfer" | "splits">)[]
> {
  const splits = await splitsOf(
    userId,
    rows.map((r) => r.id),
  );
  const transfer = await transferRefs(
    userId,
    rows.map((r) => r.id),
  );
  const mirrors = await mirrorRefs(
    userId,
    rows.filter((r) => r.source === "mirror"),
  );
  return rows.map(({ mirrorOfId: _mirrorOfId, ...r }) => ({
    ...r,
    mirrorOf: mirrors.get(r.id) ?? null,
    transfer: transfer.get(r.id) ?? null,
    splits: splits.get(r.id) ?? [],
  }));
}

function ownedAccountQuery(
  conn: Pick<DB, "select">,
  userId: string,
  accountId: string,
) {
  return conn
    .select({ currency: accounts.currency, openingDate: accounts.openingDate })
    .from(accounts)
    .where(and(eq(accounts.userId, userId), eq(accounts.id, accountId)))
    .limit(1);
}

async function ownedAccount(userId: string, accountId: string) {
  const account = await first(ownedAccountQuery(getDB(), userId, accountId));
  if (!account) throw notFound("Account");
  return account;
}

/** `ownedAccount` on a transaction you already hold. */
async function ownedAccountInTx(
  tx: Pick<DB, "select">,
  userId: string,
  accountId: string,
) {
  const account = await first(ownedAccountQuery(tx, userId, accountId));
  if (!account) throw notFound("Account");
  return account;
}

/** The fields of a transaction the change log shows for a manual edit. */
const EDITABLE_FIELDS = [
  "bookingDate",
  "valueDate",
  "amount",
  "counterpartyName",
  "counterpartyIban",
  "description",
  "reference",
  "note",
] as const;

function editableFields(
  row: Pick<Row, (typeof EDITABLE_FIELDS)[number]>,
): Snapshot {
  return Object.fromEntries(EDITABLE_FIELDS.map((f) => [f, row[f]]));
}

/** A whole row for the change log of a create or delete. */
function rowSnapshot(row: Row): Snapshot {
  return {
    accountId: row.accountId,
    source: row.source,
    currency: row.currency,
    ...editableFields(row),
    categoryId: row.categoryId,
    taxYear: row.taxYear,
    deductionYear: row.deductionYear,
    createdAt: row.createdAt,
  };
}

async function assertOwnCategoryInTx(
  tx: Pick<DB, "select">,
  userId: string,
  categoryId: string,
): Promise<void> {
  const found = await first(
    tx
      .select({ id: categories.id })
      .from(categories)
      .where(and(eq(categories.userId, userId), eq(categories.id, categoryId)))
      .limit(1),
  );
  if (!found) {
    throw new LedgerError("invalid", "Choose a category.", "categoryId");
  }
}

function assertNotBeforeOpening(
  account: { openingDate: string | null },
  bookingDate: string,
) {
  if (account.openingDate !== null && bookingDate < account.openingDate) {
    throw new LedgerError(
      "invalid",
      `The booking date cannot be before the account's opening date (${account.openingDate}).`,
      "bookingDate",
    );
  }
}

/** Shorter fragments such as "ch" or "000" would match almost every IBAN or reference. */
export const MIN_IDENTIFIER_SEARCH = 4;

/**
 * Free-text search over a payment. References and IBANs are stored compact but
 * often typed in groups, so they are matched with the spaces removed too. The
 * token surfaces have their own search, which never covers these two: no token
 * is shown them.
 */
export function textCondition(q: string): SQL | undefined {
  const compact = q.replace(/\s+/g, "");
  const identifiers =
    compact.length >= MIN_IDENTIFIER_SEARCH ? [...new Set([q, compact])] : [];
  return or(
    likeContains(transactions.description, q),
    likeContains(transactions.counterpartyName, q),
    likeContains(transactions.note, q),
    ...identifiers.flatMap((term) => [
      likeContains(transactions.reference, term),
      likeContains(transactions.counterpartyIban, term),
    ]),
  );
}

/** The size of a payment, money in or out. */
export function absoluteAmountConditions(
  atLeast: Minor | undefined,
  atMost: Minor | undefined,
): (SQL | undefined)[] {
  return [
    atLeast !== undefined
      ? or(
          gte(transactions.amount, atLeast),
          lte(transactions.amount, minor(0 - atLeast)),
        )
      : undefined,
    atMost !== undefined
      ? and(
          gte(transactions.amount, minor(0 - atMost)),
          lte(transactions.amount, atMost),
        )
      : undefined,
  ];
}

/** The conditions the date, amount and text filters share (the per-account and the all-accounts list). */
export function filterConditions(f: TransactionFilters): (SQL | undefined)[] {
  return [
    f.from ? gte(transactions.bookingDate, f.from) : undefined,
    f.to ? lte(transactions.bookingDate, f.to) : undefined,
    f.minAmount !== undefined
      ? gte(transactions.amount, f.minAmount)
      : undefined,
    f.maxAmount !== undefined
      ? lte(transactions.amount, f.maxAmount)
      : undefined,
    ...absoluteAmountConditions(f.atLeast, f.atMost),
    f.q ? textCondition(f.q) : undefined,
  ];
}

/** Newest first. Text search is case-insensitive (ASCII only on SQLite, Unicode on PostgreSQL), see `textCondition`. */
export async function listTransactions(
  userId: string,
  accountId: string,
  opts: { filters?: TransactionFilters; page?: number; pageSize?: number } = {},
): Promise<TransactionPage> {
  await ownedAccount(userId, accountId);
  const f = opts.filters ?? {};
  const pageSize = Math.max(1, Math.floor(opts.pageSize ?? 50));
  const requested = Math.max(1, Math.floor(opts.page ?? 1));

  const where = and(
    eq(transactions.userId, userId),
    eq(transactions.accountId, accountId),
    ...filterConditions(f),
  );

  const db = getDB();
  const total = (await first(
    db.select({ n: count() }).from(transactions).where(where).limit(1),
  ))!.n;
  const pageCount = Math.max(1, Math.ceil(total / pageSize));
  const page = Math.min(requested, pageCount);
  const items = await decorate(
    userId,
    (
      await db
        .select(transactionColumns)
        .from(transactions)
        .where(where)
        .orderBy(
          desc(transactions.bookingDate),
          desc(transactions.seq),
          desc(transactions.id),
        )
        .limit(pageSize)
        .offset((page - 1) * pageSize)
    ).map(toRow),
  );
  return { items, total, page, pageSize, pageCount };
}

function ownedTransactionQuery(
  conn: Pick<DB, "select">,
  userId: string,
  id: string,
) {
  return conn
    .select(transactionColumns)
    .from(transactions)
    .where(and(eq(transactions.userId, userId), eq(transactions.id, id)))
    .limit(1);
}

export async function getTransaction(
  userId: string,
  id: string,
): Promise<TransactionView> {
  const row = await first(ownedTransactionQuery(getDB(), userId, id));
  if (!row) throw notFound("Transaction");
  return (await decorate(userId, [toRow(row)]))[0]!;
}

/**
 * `getTransaction` on a transaction you already hold. It returns the
 * plain row, without the transfer and mirror references `getTransaction` adds.
 */
export async function getTransactionRowInTx(
  tx: Pick<DB, "select">,
  userId: string,
  id: string,
): Promise<Row> {
  const row = await first(ownedTransactionQuery(tx, userId, id));
  if (!row) throw notFound("Transaction");
  return toRow(row);
}

/**
 * Takes the row's write lock without changing it. Bill allocations (which run
 * under the bills lock) and edits of a manual payment (ledger lock) both start
 * here, so on PostgreSQL they queue on the row and each then reads the other's
 * committed result; a transaction may only take one advisory key. SQLite
 * writers already run one at a time.
 */
export async function lockTransactionRowInTx(
  tx: Pick<DB, "update">,
  userId: string,
  id: string,
): Promise<void> {
  await tx
    .update(transactions)
    .set({ updatedAt: sql`${transactions.updatedAt}` })
    .where(and(eq(transactions.userId, userId), eq(transactions.id, id)));
}

/**
 * `lockTransactionRowInTx` for many rows in one statement, ids sorted, so a
 * caller that must touch several rows never takes row locks incrementally.
 */
export async function lockTransactionRowsInTx(
  tx: Pick<DB, "update">,
  userId: string,
  ids: Iterable<string>,
): Promise<void> {
  const sorted = [...new Set(ids)].sort();
  for (let i = 0; i < sorted.length; i += 500) {
    await tx
      .update(transactions)
      .set({ updatedAt: sql`${transactions.updatedAt}` })
      .where(
        and(
          eq(transactions.userId, userId),
          inArray(transactions.id, sorted.slice(i, i + 500)),
        ),
      );
  }
}

/** A payment cannot shrink below, or change direction under, what bills have claimed of it. */
async function assertCoversAllocationsInTx(
  tx: Pick<DB, "select">,
  userId: string,
  previous: Row,
  amount: Minor,
): Promise<void> {
  const rows = await tx
    .select({ amount: billAllocations.amount })
    .from(billAllocations)
    .where(
      and(
        eq(billAllocations.userId, userId),
        eq(billAllocations.transactionId, previous.id),
      ),
    );
  if (rows.length === 0) return;
  const allocated = rows.reduce((sum, r) => sum + Math.abs(r.amount), 0);
  const flips = Math.sign(amount) !== Math.sign(previous.amount);
  if (flips || allocated > Math.abs(amount)) {
    throw new LedgerError(
      "conflict",
      "This payment is linked to bills. Remove or reduce the links before changing its amount.",
      "amount",
    );
  }
}

/** An import may have taken the payment over between the caller's check and the lock. */
function assertStillManual(row: Row): void {
  if (row.source !== "manual") {
    throw new LedgerError(
      "conflict",
      "A statement that contains this payment was imported meanwhile. Reload the page.",
    );
  }
}

/** A split payment must keep something for its own category, and its parts its direction. */
async function assertCoversParts(
  userId: string,
  transactionId: string,
  amount: Minor,
): Promise<void> {
  const parts = await splitStatesInTx(userId, transactionId);
  if (!partsFit(amount, parts)) {
    throw new LedgerError(
      "conflict",
      "The parts add up to more than that. Change the parts first.",
      "amount",
    );
  }
}

/**
 * For a payment a phone sends late or a second time: the row that already
 * stands for it. That is what an earlier call saved under `externalId` (an
 * import that has taken it over keeps that id in `manualOriginal`), or a row of
 * a statement imported before the phone got through.
 */
async function alreadySaved(
  tx: Pick<DB, "select">,
  userId: string,
  accountId: string,
  externalId: string,
  input: TransactionInput,
): Promise<string | undefined> {
  const rows = await tx
    .select({
      id: transactions.id,
      externalId: transactions.externalId,
      manualOriginal: transactions.manualOriginal,
      source: transactions.source,
      bookingDate: transactions.bookingDate,
      valueDate: transactions.valueDate,
      amount: transactions.amount,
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
        or(
          eq(transactions.externalId, externalId),
          gte(
            transactions.bookingDate,
            shiftDate(input.bookingDate, -LINK_WINDOW_DAYS),
          ),
        ),
      ),
    );
  const same = rows.find(
    (r) => (r.manualOriginal?.externalId ?? r.externalId) === externalId,
  );
  if (same) return same.id;
  // A bank does not book a card payment before the day it was made.
  const booked = rows.filter(
    (r) =>
      r.source === "import" &&
      r.manualOriginal === null &&
      r.bookingDate >= input.bookingDate,
  );
  const [match] = matchManual(
    booked.map((r) => ({ ...r, key: r.id })),
    [{ ...input, id: externalId }],
  ).keys();
  return match;
}

/**
 * Without `chosenCategoryId` the user's rules pick the category, as they do for imports.
 * With a `requestId` a payment that is there already is not saved again (`alreadySaved`).
 */
export async function createManualTransaction(
  userId: string,
  accountId: string,
  input: TransactionInput,
  chosenCategoryId: string | null = null,
  requestId?: string,
): Promise<TransactionView> {
  const externalId = `manual:${requestId ?? crypto.randomUUID()}`;
  const id = await transaction(
    async (tx) => {
      const { currency, openingDate } = await ownedAccountInTx(
        tx,
        userId,
        accountId,
      );
      if (requestId !== undefined) {
        const saved = await alreadySaved(
          tx,
          userId,
          accountId,
          externalId,
          input,
        );
        if (saved !== undefined) return saved;
      }
      assertNotBeforeOpening({ openingDate }, input.bookingDate);
      if (chosenCategoryId !== null) {
        await assertOwnCategoryInTx(tx, userId, chosenCategoryId);
      }
      const categoryId =
        chosenCategoryId ?? categorize(await loadRules(userId), input);
      const created = (await first(
        tx
          .insert(transactions)
          .values({
            ...input,
            categoryId,
            userId,
            accountId,
            currency,
            source: "manual",
            externalId,
            reversal: false,
          })
          .returning({ id: transactions.id }),
      ))!;
      // Like an imported row, a manual one takes over the mirror it stands for.
      const mirrorId = (
        await findReplacementsInTx(tx, userId, accountId, [
          {
            key: created.id,
            bookingDate: input.bookingDate,
            amount: input.amount,
            counterpartyIban: input.counterpartyIban,
            reference: input.reference,
            description: input.description,
          },
        ])
      ).get(created.id);
      if (mirrorId !== undefined) {
        await takeOverMirror(tx, userId, mirrorId, created.id);
        // The mirror's category moves along; one chosen just now wins over it.
        if (chosenCategoryId !== null) {
          await tx
            .update(transactions)
            .set({ categoryId: chosenCategoryId })
            .where(
              and(
                eq(transactions.userId, userId),
                eq(transactions.id, created.id),
              ),
            );
        }
      }
      await recordChange({
        userId,
        action: "transaction.create",
        entityId: created.id,
        summary: transactionSummary(input),
        after: {
          accountId,
          source: "manual",
          currency,
          ...editableFields(input),
          ...(categoryId === null ? {} : { categoryId }),
        },
      });
      await linkAfterWrite(
        tx,
        userId,
        accountId,
        [created.id],
        [input.bookingDate],
      );
      return created.id;
    },
    { lock: ledgerLock(userId) },
  );
  return await getTransaction(userId, id);
}

/** Manual rows take all fields; imported rows and mirrors only accept a note. */
export async function updateTransaction(
  userId: string,
  id: string,
  input: TransactionInput | TransactionNoteInput,
): Promise<TransactionView> {
  const current = await getTransaction(userId, id);
  const where = and(eq(transactions.userId, userId), eq(transactions.id, id));
  if (current.source !== "manual") {
    await transaction(async (tx) => {
      // The row's write lock first, so the note recorded as "before" is the committed one.
      await lockTransactionRowInTx(tx, userId, id);
      const previous = await getTransactionRowInTx(tx, userId, id);
      await tx.update(transactions).set({ note: input.note }).where(where);
      await recordUpdate(
        {
          userId,
          action: "transaction.update",
          entityId: id,
          summary: transactionSummary(previous),
        },
        { note: previous.note },
        { note: input.note },
      );
    });
  } else {
    if (!("bookingDate" in input)) {
      throw new LedgerError("invalid", "Missing payment fields.");
    }
    await transaction(
      async (tx) => {
        await lockTransactionRowInTx(tx, userId, id);
        // Read again inside the transaction: the previous IBAN decides which links survive.
        const previous = await getTransactionRowInTx(tx, userId, id);
        assertStillManual(previous);
        // Only a changed amount can break an allocation; legacy over-allocated rows stay editable otherwise.
        if (input.amount !== previous.amount) {
          await assertCoversAllocationsInTx(tx, userId, previous, input.amount);
          await assertCoversParts(userId, id, input.amount);
        }
        assertNotBeforeOpening(
          await ownedAccountInTx(tx, userId, previous.accountId),
          input.bookingDate,
        );
        await tx.update(transactions).set(input).where(where);
        await recordUpdate(
          {
            userId,
            action: "transaction.update",
            entityId: id,
            summary: transactionSummary(input),
          },
          editableFields(previous),
          editableFields(input),
        );
        // A mirror follows its source's amount, dates and text.
        await resyncSource(tx, userId, id, previous.counterpartyIban);
      },
      { lock: ledgerLock(userId) },
    );
  }
  return await getTransaction(userId, id);
}

/** Sets or clears the note of any payment (imported, manual or mirror); nothing else about it changes. */
export async function setTransactionNote(
  userId: string,
  id: string,
  note: string | null,
): Promise<void> {
  await transaction(async (tx) => {
    const previous = await getTransactionRowInTx(tx, userId, id);
    await tx
      .update(transactions)
      .set({ note })
      .where(and(eq(transactions.userId, userId), eq(transactions.id, id)));
    await recordUpdate(
      {
        userId,
        action: "transaction.update",
        entityId: id,
        summary: transactionSummary(previous),
      },
      { note: previous.note },
      { note },
    );
  });
}

export async function deleteTransaction(
  userId: string,
  id: string,
): Promise<void> {
  const current = await getTransaction(userId, id);
  if (current.source === "mirror") {
    // Deleting a mirror means "this is not a transfer": the unlink remembers it.
    // One that lost its transfer has nothing to remember and just goes.
    if (current.transfer) {
      await unlink(userId, current.transfer.id);
    } else {
      await removeRow(userId, id, current.source);
    }
    return;
  }
  if (current.source !== "manual") {
    throw new LedgerError(
      "conflict",
      "Imported payments cannot be deleted. Delete the import instead.",
    );
  }
  await removeRow(userId, id, current.source);
}

/** Under the ledger lock: linking plans from rows it must still find, and a link needs both of its rows. */
async function removeRow(
  userId: string,
  id: string,
  source: RowSource,
): Promise<void> {
  await transaction(
    async (tx) => {
      const before = await getTransactionRowInTx(tx, userId, id);
      if (source === "manual") assertStillManual(before);
      // The delete takes the payment's allocations along.
      const allocations = await tx
        .select({
          billId: billAllocations.billId,
          amount: billAllocations.amount,
          origin: billAllocations.origin,
        })
        .from(billAllocations)
        .where(
          and(
            eq(billAllocations.userId, userId),
            eq(billAllocations.transactionId, id),
          ),
        )
        .orderBy(asc(billAllocations.billId));
      const parts = await splitStatesInTx(userId, id);
      const billIds = await billsAllocatedIn(
        tx,
        userId,
        and(eq(transactions.userId, userId), eq(transactions.id, id)),
      );
      await tx
        .delete(transactions)
        .where(and(eq(transactions.userId, userId), eq(transactions.id, id)));
      await recordChange({
        userId,
        action: "transaction.delete",
        entityId: id,
        summary: transactionSummary(before),
        before: {
          ...rowSnapshot(before),
          allocations,
          ...(parts.length > 0 ? { parts } : {}),
        },
      });
      announceBills(userId, billIds);
    },
    { lock: ledgerLock(userId) },
  );
}
