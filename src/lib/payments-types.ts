/** Shared (client-safe) constants of the payments view: one list of every transaction of every account. */
export const PAYMENT_SORTS = [
  "date",
  "amount",
  "counterparty",
  "account",
] as const;
export type PaymentSort = (typeof PAYMENT_SORTS)[number];

export const SORT_ORDERS = ["asc", "desc"] as const;
export type SortOrder = (typeof SORT_ORDERS)[number];

/** `in`: money received (amount above zero), `out`: money paid (below zero). */
export const PAYMENT_DIRECTIONS = ["all", "in", "out"] as const;
export type PaymentDirection = (typeof PAYMENT_DIRECTIONS)[number];

export const DEFAULT_PAYMENT_SORT: PaymentSort = "date";
export const DEFAULT_SORT_ORDER: SortOrder = "desc";

/** How far ahead upcoming payments are listed, in days. */
export const DEFAULT_UPCOMING_DAYS = 90;
export const MAX_UPCOMING_DAYS = 365;

/** The order a sort uses when the caller names none: newest and largest first, names A to Z. */
export function defaultOrder(sort: PaymentSort): SortOrder {
  return sort === "counterparty" || sort === "account" ? "asc" : "desc";
}
