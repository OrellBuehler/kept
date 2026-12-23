import { and, eq, gte, inArray, isNotNull, lte, or } from "drizzle-orm";
import { normalizeIban } from "$lib/iban";
import { isSpendingAccount } from "$lib/ledger-types";
import { minor, type Minor } from "$lib/money";
import { addDays, daysBetween } from "$lib/server/dashboard/dates";
import {
  accounts as accountsTable,
  getDB,
  portfolios,
  transactions,
  transfers,
} from "$lib/server/db";
import { matchReference } from "$lib/server/pillar3a/reference-match";
import { isContributionPayment } from "$lib/server/pillar3a/transfers";
import {
  cadenceTolerance,
  counterpartyKey,
  occurrenceAfter,
} from "$lib/server/recurring/detect";
import {
  projectRecurring,
  type ProjectedOccurrence,
} from "$lib/server/recurring/series";
import { ownIbans } from "$lib/server/transfers/link";
import { loadBills } from "./bills";
import { isExpected, listPlannedItems, plannedToItems } from "./planned";
import {
  assignAccounts,
  type ForecastAccount,
  type ProjectedItem,
} from "./projection";

export const RECURRING_SOURCE = "recurring";

/** Amounts this close are taken to be the same payment. */
const AMOUNT_TOLERANCE = 0.1;

type Occurrence = ProjectedOccurrence & {
  latest: NonNullable<ProjectedOccurrence["latest"]>;
};

/** How long after the usual payment date a bill for it may be due. */
const BILL_TERM_DAYS = 30;

/** One expected movement on one account. */
interface Side {
  occurrence: Occurrence;
  account: ForecastAccount;
  date: string;
  amount: Minor;
  /** The user's account on the other end, when the money only moves. */
  otherId: string | null;
  /** The receiving or paying end derived from the series' own side. */
  counter: boolean;
}

interface OtherEnd {
  accountId: string;
  /** Booked on that account for the last payment; null when not known. */
  amount: Minor | null;
  currency: string | null;
}

const aboutSame = (a: number, b: number) =>
  Math.sign(a) === Math.sign(b) &&
  Math.abs(a - b) <= Math.abs(a) * AMOUNT_TOLERANCE;

const near = (side: Side, date: string) =>
  Math.abs(daysBetween(side.date, date)) <=
  cadenceTolerance(side.occurrence.cadence);

/**
 * Drops the sides something else covers; one thing covers one side only. With
 * several ways to match, the first one gets its pick of all sides.
 */
function without<T>(
  sides: readonly Side[],
  covers: readonly T[],
  ...ways: ((side: Side, cover: T) => boolean)[]
): Side[] {
  const used = new Set<T>();
  let open = [...sides];
  for (const matches of ways) {
    open = open.filter((side) => {
      const cover = covers.find((c) => !used.has(c) && matches(side, c));
      if (cover === undefined) return true;
      used.add(cover);
      return false;
    });
  }
  return open;
}

/**
 * Where the money of each series' last payment went to, or came from, when that
 * is an account of the user: the linked transfer, else the other IBAN, else the
 * pillar 3a deposit reference. By series id.
 */
async function otherEnds(
  userId: string,
  series: readonly Occurrence[],
  ibans: ReadonlyMap<string, string>,
): Promise<Map<string, OtherEnd>> {
  const ids = series.map((s) => s.latest.transactionId);
  const [links, deposits] = await Promise.all([
    getDB()
      .select({
        out: transfers.outTransactionId,
        into: transfers.inTransactionId,
        status: transfers.status,
        fromAccountId: transfers.fromAccountId,
        toAccountId: transfers.toAccountId,
      })
      .from(transfers)
      .where(
        and(
          eq(transfers.userId, userId),
          or(
            inArray(transfers.outTransactionId, ids),
            inArray(transfers.inTransactionId, ids),
          ),
        ),
      ),
    getDB()
      .select({
        reference: portfolios.depositReference,
        accountId: portfolios.accountId,
      })
      .from(portfolios)
      .where(
        and(
          eq(portfolios.userId, userId),
          isNotNull(portfolios.depositReference),
        ),
      ),
  ]);
  const linkOf = new Map(
    links.flatMap((l) =>
      [l.out, l.into].flatMap((id) => (id === null ? [] : [[id, l] as const])),
    ),
  );
  const counterpartIds = links.flatMap((l) =>
    [l.out, l.into].filter((id) => id !== null),
  );
  const booked = new Map(
    (
      await getDB()
        .select({
          id: transactions.id,
          amount: transactions.amount,
          currency: transactions.currency,
        })
        .from(transactions)
        .where(
          and(
            eq(transactions.userId, userId),
            inArray(transactions.id, counterpartIds),
          ),
        )
    ).map((t) => [t.id, t]),
  );
  const references = new Map(deposits.map((d) => [d.reference!, d.accountId]));
  const referenceSet = new Set(references.keys());

  const out = new Map<string, OtherEnd>();
  for (const s of series) {
    const { transactionId, accountId, reference } = s.latest;
    const link = linkOf.get(transactionId);
    let end: OtherEnd | null = null;
    if (link) {
      if (link.status === "dismissed") continue;
      const paid = link.out === transactionId;
      const other = paid ? link.into : link.out;
      const row = other === null ? undefined : booked.get(other);
      end = {
        accountId: paid ? link.toAccountId : link.fromAccountId,
        amount: row?.amount ?? null,
        currency: row?.currency ?? null,
      };
    } else {
      const byIban = s.counterpartyIban
        ? ibans.get(normalizeIban(s.counterpartyIban))
        : undefined;
      const contribution = isContributionPayment(referenceSet, {
        amount: s.amount,
        currency: s.currency,
        reference,
      });
      const id =
        byIban ??
        (contribution ? references.get(matchReference(reference!)) : undefined);
      if (id !== undefined) {
        end = { accountId: id, amount: null, currency: null };
      }
    }
    if (end && end.accountId !== accountId) out.set(s.seriesId, end);
  }
  return out;
}

/** Accounts in use that the forecast does not project: property and long-term debts. */
async function unprojectedAccounts(
  userId: string,
  ids: readonly string[],
  projected: ReadonlyMap<string, ForecastAccount>,
): Promise<Set<string>> {
  const missing = ids.filter((id) => !projected.has(id));
  if (missing.length === 0) return new Set();
  const rows = await getDB()
    .select({ id: accountsTable.id, type: accountsTable.type })
    .from(accountsTable)
    .where(
      and(
        eq(accountsTable.userId, userId),
        eq(accountsTable.archived, false),
        inArray(accountsTable.id, missing),
      ),
    );
  return new Set(
    rows.filter((a) => !isSpendingAccount(a.type)).map((a) => a.id),
  );
}

/**
 * Both ends of every expected occurrence. A side on an account the forecast
 * does not project (archived, a loan, or of another currency) is left out.
 */
function toSides(
  occurrences: readonly Occurrence[],
  accounts: ReadonlyMap<string, ForecastAccount>,
  unprojected: ReadonlySet<string>,
  others: ReadonlyMap<string, OtherEnd>,
): Side[] {
  return occurrences.flatMap((occurrence) => {
    const ownId = occurrence.latest.accountId;
    const account = accounts.get(ownId);
    if (
      account
        ? account.currency !== occurrence.currency
        : !unprojected.has(ownId)
    ) {
      return [];
    }
    const end = others.get(occurrence.seriesId);
    const side = { occurrence, date: occurrence.date };
    const sides: Side[] = [];
    if (account) {
      sides.push({
        ...side,
        account,
        amount: occurrence.amount,
        otherId: end?.accountId ?? null,
        counter: false,
      });
    }
    const other = end && accounts.get(end.accountId);
    if (!end || !other) return sides;
    const amount =
      other.currency === occurrence.currency
        ? minor(-occurrence.amount)
        : end.currency === other.currency
          ? end.amount
          : null;
    if (amount !== null) {
      sides.push({
        ...side,
        account: other,
        amount,
        otherId: ownId,
        counter: true,
      });
    }
    return sides;
  });
}

/**
 * When both ends of a standing order are detected (money out here, money in
 * there), each series already is the other one's counterpart.
 */
function withoutDoubledEnds(sides: readonly Side[]): Side[] {
  const kept = without(
    sides.filter((s) => s.counter),
    sides.filter((s) => !s.counter),
    (side, own) =>
      own.account.id === side.account.id &&
      aboutSame(side.amount, own.amount) &&
      near(side, own.date) &&
      (own.otherId === side.otherId ||
        (own.otherId === null && own.occurrence.counterpartyIban === null)),
  );
  const counters = new Set(kept);
  return sides.filter((s) => !s.counter || counters.has(s));
}

/** Drops counter sides whose money the account already shows as booked. */
async function withoutBookedEnds(
  userId: string,
  sides: readonly Side[],
  ibans: ReadonlyMap<string, string>,
): Promise<Side[]> {
  const counters = sides.filter((s) => s.counter);
  if (counters.length === 0) return [...sides];
  const margin = Math.max(
    ...counters.map((s) => cadenceTolerance(s.occurrence.cadence)),
  );
  const dates = counters.map((s) => s.date).sort();
  const booked = await getDB()
    .select({
      accountId: transactions.accountId,
      date: transactions.bookingDate,
      amount: transactions.amount,
      counterpartyIban: transactions.counterpartyIban,
    })
    .from(transactions)
    .where(
      and(
        eq(transactions.userId, userId),
        inArray(transactions.accountId, [
          ...new Set(counters.map((s) => s.account.id)),
        ]),
        gte(transactions.bookingDate, addDays(dates[0]!, -margin)),
        lte(transactions.bookingDate, addDays(dates.at(-1)!, margin)),
      ),
    )
    .orderBy(transactions.bookingDate, transactions.id);
  const open = new Set(
    without(
      counters,
      booked,
      (side, t) =>
        t.accountId === side.account.id &&
        aboutSame(side.amount, t.amount) &&
        near(side, t.date) &&
        (t.counterpartyIban === null ||
          ibans.get(normalizeIban(t.counterpartyIban)) === side.otherId),
    ),
  );
  return sides.filter((s) => !s.counter || open.has(s));
}

async function withoutPlanned(
  userId: string,
  sides: readonly Side[],
  accounts: readonly ForecastAccount[],
  today: string,
): Promise<Side[]> {
  const planned = assignAccounts(
    plannedToItems(await listPlannedItems(userId)).filter((item) =>
      isExpected(item, accounts, today),
    ),
    accounts,
  );
  return without(
    sides,
    planned,
    (side, item) =>
      item.accountId === side.account.id &&
      aboutSame(side.amount, item.amount) &&
      near(side, item.date),
  );
}

const nameKey = (name: string | null) =>
  counterpartyKey({
    counterpartyName: name,
    counterpartyIban: null,
    description: null,
  });

/** Drops payments an open bill of the same payee already stands for. */
async function withoutBilled(
  userId: string,
  sides: readonly Side[],
  ibans: ReadonlyMap<string, string>,
  today: string,
): Promise<Side[]> {
  const open = (await loadBills(userId, today)).filter(
    (b) =>
      b.kind === "invoice" &&
      (b.status === "open" || b.status === "partially_paid") &&
      b.dueDate !== null &&
      b.remaining !== null &&
      b.remaining > 0,
  );
  const samePayee = (side: Side, bill: (typeof open)[number]) => {
    const { occurrence, counter } = side;
    if (side.amount >= 0 || bill.currency !== side.account.currency) {
      return false;
    }
    const iban = bill.creditorIban ? normalizeIban(bill.creditorIban) : null;
    // A derived paying side pays the account the series was detected on.
    if (counter) return iban !== null && ibans.get(iban) === side.otherId;
    if (
      iban !== null &&
      occurrence.counterpartyIban !== null &&
      iban === normalizeIban(occurrence.counterpartyIban)
    ) {
      return true;
    }
    const creditor = nameKey(bill.creditorName);
    return (
      creditor !== null &&
      (creditor === nameKey(occurrence.name) ||
        creditor === nameKey(occurrence.latest.counterpartyName))
    );
  };
  return without(
    sides,
    open,
    (side, bill) => near(side, bill.dueDate!) && samePayee(side, bill),
    // Paid out of habit weeks before it is due: only for about the usual amount.
    (side, bill) => {
      const term = daysBetween(side.date, bill.dueDate!);
      return (
        term > 0 &&
        term <= BILL_TERM_DAYS &&
        aboutSame(side.amount, -bill.remaining!) &&
        samePayee(side, bill)
      );
    },
  );
}

/**
 * Items for the confirmed recurring series: the usual amount on the account of
 * the latest payment, and for transfers between own accounts on the other end
 * too. Left out is what an open bill or a planned item already covers.
 */
export async function recurringItems(
  userId: string,
  from: string,
  to: string,
  accounts: readonly ForecastAccount[],
): Promise<ProjectedItem[]> {
  const byId = new Map(accounts.map((a) => [a.id, a]));
  // Occurrences before `from` that were never booked may still be on their way.
  const occurrences = (await projectRecurring(userId, "1900-01-01", to)).filter(
    (o): o is Occurrence => {
      if (o.latest === null) return false;
      // Two payments in a row that did not happen end a series.
      const reached = byId.get(o.latest.accountId)?.transactionsUntil ?? null;
      return (
        reached === null ||
        reached <
          addDays(
            occurrenceAfter(o.lastDate, o.cadence, 2),
            cadenceTolerance(o.cadence),
          )
      );
    },
  );
  if (occurrences.length === 0) return [];

  const ibans = await ownIbans(userId);
  const series = [...new Map(occurrences.map((o) => [o.seriesId, o])).values()];
  const others = await otherEnds(userId, series, ibans);
  const unprojected = await unprojectedAccounts(
    userId,
    series.map((s) => s.latest.accountId),
    byId,
  );
  let sides = withoutDoubledEnds(
    toSides(occurrences, byId, unprojected, others),
  );
  // A passed date stays expected only while the account's data is not past it,
  // and on the other end only while it can still be booked on the series' own.
  sides = sides.filter((s) => {
    if (s.date >= from) return true;
    const passed = addDays(s.date, cadenceTolerance(s.occurrence.cadence));
    const open = (until: string | null | undefined) =>
      until === null || until === undefined || until < passed;
    return (
      open(s.account.dataUntil) &&
      (!s.counter ||
        open(byId.get(s.occurrence.latest.accountId)?.transactionsUntil))
    );
  });
  sides = await withoutBookedEnds(userId, sides, ibans);
  sides = await withoutPlanned(userId, sides, accounts, from);
  sides = await withoutBilled(userId, sides, ibans, from);

  return sides.map((s) => ({
    date: s.date,
    amount: s.amount,
    currency: s.account.currency,
    accountId: s.account.id,
    source: RECURRING_SOURCE,
    // The series is named after the other end, which here is this very account.
    label: !s.counter
      ? s.occurrence.name
      : s.amount > 0
        ? "From your own account"
        : "To your own account",
    ref: s.occurrence.seriesId,
  }));
}
