import { z } from "zod";
import type { HiddenField } from "$lib/api-tokens";
import { parseAmount, type Minor } from "$lib/money";
import type { BillWithStatus } from "./status";

export const BILL_LIST_STATUSES = [
  "all",
  "open",
  "overdue",
  "paid",
  "refund",
  "cancelled",
] as const;
export type BillListStatus = (typeof BILL_LIST_STATUSES)[number];

export const BILL_LIST_PAGE_SIZE = 25;
const MAX_QUERY_LENGTH = 200;

export interface BillListQuery {
  q: string;
  status: BillListStatus;
  page: number;
}

export const billListQuerySchema = z.object({
  q: z
    .string()
    .catch("")
    .transform((s) => s.trim().slice(0, MAX_QUERY_LENGTH).trim()),
  status: z.enum(BILL_LIST_STATUSES).catch("all"),
  page: z
    .string()
    .regex(/^\d{1,6}$/)
    .transform((s) => Math.max(1, Number(s)))
    .catch(1),
});

export function parseBillListQuery(
  searchParams: URLSearchParams,
): BillListQuery {
  return billListQuerySchema.parse({
    q: searchParams.get("q") ?? undefined,
    status: searchParams.get("status") ?? undefined,
    page: searchParams.get("page") ?? undefined,
  });
}

export function matchesStatus(
  v: BillWithStatus,
  status: BillListStatus,
): boolean {
  switch (status) {
    case "all":
      return true;
    case "open":
      return (
        (v.status === "open" || v.status === "partially_paid") && !v.overdue
      );
    case "overdue":
      return v.overdue;
    case "paid":
      return v.status === "paid";
    case "refund":
      return (
        v.status === "credit_due" ||
        (v.status === "overpaid" && v.kind === "invoice")
      );
    case "cancelled":
      return v.status === "cancelled";
  }
}

const stripSpaces = (s: string) => s.replace(/\s+/g, "").toLowerCase();

// Shorter fragments such as "ch" or "rf" would match almost every IBAN or reference.
const MIN_COMPACT_MATCH = 4;

function parseQueryAmount(q: string): Minor | null {
  try {
    return parseAmount(q);
  } catch (err) {
    // Free text is not an amount; anything else is a bug.
    if (err instanceof SyntaxError || err instanceof RangeError) return null;
    throw err;
  }
}

function sortKey(v: BillWithStatus): string | null {
  return v.dueDate ?? v.issueDate;
}

function bySortKey(a: BillWithStatus, b: BillWithStatus): number {
  const ka = sortKey(a);
  const kb = sortKey(b);
  if (ka !== kb) {
    if (ka === null) return 1;
    if (kb === null) return -1;
    return ka < kb ? 1 : -1;
  }
  if (a.createdAt !== b.createdAt) return b.createdAt - a.createdAt;
  return a.id < b.id ? -1 : a.id > b.id ? 1 : 0;
}

/**
 * `returnedFieldsOnly` limits the text search to what the MCP tools return of a
 * bill (creditor, invoice number, notes, an exact amount): a search over fields
 * no tool shows (the message, the reference, the IBAN) would let a caller
 * recover them by guessing prefixes.
 */
/** Whether any text field of a bill can be searched at all with these groups hidden. */
export function billTextSearchable(
  hidden: readonly HiddenField[],
  returnedFieldsOnly: boolean,
): boolean {
  const has = (g: HiddenField) => hidden.includes(g);
  return (
    !has("amounts") ||
    !has("counterparties") ||
    !has("account_numbers") ||
    !has("notes") ||
    (!returnedFieldsOnly && !has("descriptions"))
  );
}

/**
 * `hidden` takes the groups a credential must not see out of the search: a
 * search that matched a hidden field would confirm guesses at it.
 */
export function filterBills(
  views: readonly BillWithStatus[],
  { q, status }: { q: string; status: BillListStatus },
  options: {
    returnedFieldsOnly?: boolean;
    hidden?: readonly HiddenField[];
  } = {},
): BillWithStatus[] {
  const text = q.trim().toLowerCase();
  const compact = stripSpaces(q);
  const hidden = options.hidden ?? [];
  const amount =
    text && !hidden.includes("amounts") ? parseQueryAmount(text) : null;
  const matchesText = (v: BillWithStatus): boolean => {
    if (!text) return true;
    if (amount !== null && v.amount === amount) return true;
    const fields = [
      hidden.includes("counterparties") ? null : v.creditorName,
      hidden.includes("account_numbers") ? null : v.invoiceNumber,
      options.returnedFieldsOnly || hidden.includes("descriptions")
        ? null
        : v.message,
      hidden.includes("notes") ? null : v.notes,
    ];
    for (const field of fields) {
      if (field && field.toLowerCase().includes(text)) return true;
    }
    if (
      !options.returnedFieldsOnly &&
      !hidden.includes("account_numbers") &&
      compact.length >= MIN_COMPACT_MATCH
    ) {
      for (const field of [v.reference, v.creditorIban]) {
        if (field && stripSpaces(field).includes(compact)) return true;
      }
    }
    return false;
  };
  return views
    .filter((v) => matchesStatus(v, status) && matchesText(v))
    .sort(bySortKey);
}

export interface BillPage {
  items: BillWithStatus[];
  total: number;
  page: number;
  pageSize: number;
  pageCount: number;
}

export function paginateBills(
  list: readonly BillWithStatus[],
  page: number,
  pageSize = BILL_LIST_PAGE_SIZE,
): BillPage {
  const size = Math.max(1, Math.floor(pageSize));
  const total = list.length;
  const pageCount = Math.max(1, Math.ceil(total / size));
  const current = Math.min(Math.max(1, Math.floor(page)), pageCount);
  return {
    items: list.slice((current - 1) * size, current * size),
    total,
    page: current,
    pageSize: size,
    pageCount,
  };
}
