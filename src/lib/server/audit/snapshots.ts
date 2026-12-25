/**
 * The shape an entity takes in the change log. One function per entity, used
 * both when a change is recorded and when a revert compares the current state
 * with what the entry says it left behind, so the two cannot drift apart.
 * Values only: minor units, `YYYY-MM-DD` strings, epoch milliseconds, ids.
 * Anything missing is `null`, never `undefined`.
 */
import type { EarlyRetirement } from "$lib/pension";
import type { BillView } from "$lib/server/bills/bills";
import type { Snapshot } from "./types";

/** Editable fields of a bill (no `createdAt`/`updatedAt`): what an update diffs. */
export function billFields(bill: BillView): Snapshot {
  return {
    kind: bill.kind,
    creditorName: bill.creditorName,
    creditorIban: bill.creditorIban,
    creditorStreet: bill.creditorStreet,
    creditorHouseNumber: bill.creditorHouseNumber,
    creditorPostalCode: bill.creditorPostalCode,
    creditorTown: bill.creditorTown,
    creditorCountry: bill.creditorCountry,
    amount: bill.amount,
    currency: bill.currency,
    issueDate: bill.issueDate,
    dueDate: bill.dueDate,
    reference: bill.reference,
    referenceType: bill.referenceType,
    message: bill.message,
    invoiceNumber: bill.invoiceNumber,
    cancelled: bill.cancelled,
    documentId: bill.documentId,
    expectedAccountId: bill.expectedAccountId,
    notes: bill.notes,
    taxYear: bill.taxYear,
    externalSource: bill.externalSource,
    externalRef: bill.externalRef,
    externalUrl: bill.externalUrl,
    extraction: bill.extraction,
  };
}

/** A whole bill, for a create or a delete (a revert of the delete restores `createdAt` too). */
export function billSnapshot(bill: BillView): Snapshot {
  return { ...billFields(bill), createdAt: bill.createdAt };
}

export interface AllocationData {
  billId: string;
  transactionId: string;
  amount: number;
  origin: string;
  createdAt?: number;
}

export function allocationSnapshot(a: AllocationData): Snapshot {
  const out: Snapshot = {
    billId: a.billId,
    transactionId: a.transactionId,
    amount: a.amount,
    origin: a.origin,
  };
  if (a.createdAt !== undefined) out.createdAt = a.createdAt;
  return out;
}

export function dismissalSnapshot(d: {
  billId: string;
  transactionId: string;
}): Snapshot {
  return { billId: d.billId, transactionId: d.transactionId };
}

export function categoryFields(c: {
  name: string;
  parentId: string | null;
  kind: string;
  color: string | null;
  icon: string | null;
}): Snapshot {
  return {
    name: c.name,
    parentId: c.parentId,
    kind: c.kind,
    color: c.color,
    icon: c.icon,
  };
}

export function ruleFields(r: {
  categoryId: string;
  priority: number;
  counterpartyContains: string | null;
  descriptionContains: string | null;
  counterpartyIban: string | null;
  amountSign: string | null;
}): Snapshot {
  return {
    categoryId: r.categoryId,
    priority: r.priority,
    counterpartyContains: r.counterpartyContains,
    descriptionContains: r.descriptionContains,
    counterpartyIban: r.counterpartyIban,
    amountSign: r.amountSign,
  };
}

/** Fields of a transaction that a revert can restore. */
export const REVERTIBLE_TRANSACTION_FIELDS = [
  "note",
  "categoryId",
  "taxYear",
  "deductionYear",
  "deductionExcluded",
] as const;

export type TransactionFieldName =
  (typeof REVERTIBLE_TRANSACTION_FIELDS)[number];

/**
 * Short text for the `summary` of a transaction entry: the counterparty, else
 * the booking date. Never the description (it often carries amounts or IBANs)
 * and never an amount; the details are in the snapshot.
 */
export function transactionSummary(t: {
  counterpartyName: string | null;
  bookingDate: string;
}): string {
  const name = t.counterpartyName?.trim();
  if (!name) return `Payment of ${t.bookingDate}`;
  return name.length > 80 ? `${name.slice(0, 79)}…` : name;
}

/** The named fields of a row, `undefined` as `null`: a snapshot of a simple entity. */
export function pick<T extends object, K extends keyof T & string>(
  row: T,
  keys: readonly K[],
): Snapshot {
  return Object.fromEntries(keys.map((k) => [k, row[k] ?? null]));
}

// Investments and pillar 3a: the columns a snapshot takes (see `pick`).

export const SECURITY_FIELDS = [
  "name",
  "kind",
  "isin",
  "symbol",
  "currency",
] as const;

export const TRADE_FIELDS = [
  "accountId",
  "securityId",
  "date",
  "side",
  "quantity",
  "splitNew",
  "splitOld",
  "price",
  "fees",
  "amount",
  "note",
] as const;

export const PRICE_FIELDS = ["securityId", "date", "price"] as const;

export const PORTFOLIO_FIELDS = [
  "accountId",
  "name",
  "number",
  "strategy",
  "depositReference",
  "openedOn",
  "closedOn",
  "closeReason",
  "sortOrder",
] as const;

export const PORTFOLIO_VALUE_FIELDS = [
  "portfolioId",
  "date",
  "amount",
  "gain",
  "gainBps",
  "note",
] as const;

const CONTRIBUTION_FIELDS = [
  "portfolioId",
  "transactionId",
  "date",
  "amount",
  "kind",
  "note",
] as const;

/** A deleted trade, with what restoring it needs beyond its fields. */
export function deletedTradeSnapshot(t: {
  row: Record<(typeof TRADE_FIELDS)[number], unknown> & {
    createdAt: Date;
    seq: number;
  };
  securityCurrency: string;
  accountCurrency: string;
}): Snapshot {
  return {
    ...pick(t.row, TRADE_FIELDS),
    currency: t.accountCurrency,
    securityCurrency: t.securityCurrency,
    createdAt: t.row.createdAt.getTime(),
    seq: t.row.seq,
  };
}

/** A deleted security with the manual prices that went with it. */
export function deletedSecuritySnapshot(
  security: Record<(typeof SECURITY_FIELDS)[number], unknown> & {
    createdAt: Date;
  },
  prices: ReadonlyArray<{ id: string; date: string; price: number }>,
): Snapshot {
  return {
    ...pick(security, SECURITY_FIELDS),
    createdAt: security.createdAt.getTime(),
    prices: [...prices],
  };
}

/** A contribution row with the gap years it closes, which live in a table of their own. */
export function contributionFields(
  row: Record<(typeof CONTRIBUTION_FIELDS)[number], unknown>,
  gapYears: readonly number[],
): Snapshot {
  return {
    ...pick(row, CONTRIBUTION_FIELDS),
    gapYears: [...gapYears].sort((a, b) => a - b),
  };
}

/** The summary of an entry whose entity has a date but no name of its own. */
export function datedSummary(name: string, date: string): string {
  return `${name}, ${date}`;
}

export const TRANSFER_FIELDS = [
  "outTransactionId",
  "inTransactionId",
  "fromAccountId",
  "toAccountId",
  "status",
  "method",
] as const;

export const CSV_PROFILE_FIELDS = ["accountId", "name", "profile"] as const;

export const BALANCE_FIELDS = ["accountId", "date", "amount", "note"] as const;

export const PENSION_CERTIFICATE_FIELDS = [
  "accountId",
  "asOf",
  "savings",
  "projected",
  "interestBps",
  "yearlyPension",
  "maxBuyIn",
  "homeWithdrawal",
] as const;

/** A certificate row with its early values, which live in a table of their own. */
export function certificateSnapshot(
  row: Record<(typeof PENSION_CERTIFICATE_FIELDS)[number], unknown>,
  early: readonly EarlyRetirement[],
): Snapshot {
  return {
    ...pick(row, PENSION_CERTIFICATE_FIELDS),
    early: [...early]
      .sort((a, b) => a.age - b.age)
      .map((e) => ({
        age: e.age,
        capital: e.capital,
        yearlyPension: e.yearlyPension,
      })),
  };
}

export const PENSION_PROFILE_FIELDS = [
  "birthMonth",
  "ahvSource",
  "ahvMonthly",
  "ahvIncome",
  "ahvMissingYears",
  "monthlySpending",
] as const;

/** `currency` is the account's: it says what `target` is in. */
export function savingsGoalState(
  goal: {
    accountId: string;
    name: string;
    target: number;
    targetDate: string | null;
  },
  currency: string,
): Snapshot {
  return {
    accountId: goal.accountId,
    name: goal.name,
    currency,
    target: goal.target,
    targetDate: goal.targetDate,
  };
}

export function paymentFileSnapshot(
  file: {
    accountId: string;
    messageId: string;
    executionDate: string | null;
    debtorName: string;
    count: number;
    createdAt: Date;
  },
  items: readonly {
    id: string;
    billId: string;
    amount: number;
    currency: string;
    executionDate: string;
    endToEndId: string;
  }[],
): Snapshot {
  return {
    accountId: file.accountId,
    messageId: file.messageId,
    executionDate: file.executionDate,
    debtorName: file.debtorName,
    count: file.count,
    createdAt: file.createdAt.getTime(),
    items: [...items]
      .sort((a, b) => (a.id < b.id ? -1 : 1))
      .map((i) => ({
        id: i.id,
        billId: i.billId,
        amount: i.amount,
        currency: i.currency,
        executionDate: i.executionDate,
        endToEndId: i.endToEndId,
      })),
  };
}
